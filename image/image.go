// Package image handles image loading from various sources for PDF embedding.
package image

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	imgpkg "image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// ImageData holds loaded image data for embedding in PDF.
type ImageData struct {
	Data     []byte
	Format   string // "png", "jpeg", "gif"
	Width    int    // pixels
	Height   int    // pixels
	WidthPt  float64
	HeightPt float64
}

// Loader handles loading images from different sources.
type Loader struct {
	mu       sync.RWMutex
	cache    map[string]*ImageData
	baseURL  string
	basePath string
	enabled  bool
	dpi      float64
	client   *http.Client
}

// NewLoader creates a new image loader.
func NewLoader(baseURL, basePath string, dpi float64, enabled bool) *Loader {
	return &Loader{
		cache:    make(map[string]*ImageData),
		baseURL:  baseURL,
		basePath: basePath,
		enabled:  enabled,
		dpi:      dpi,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Load loads an image from the given source (URL, file path, or base64 data URI).
func (l *Loader) Load(src string) (*ImageData, error) {
	if !l.enabled {
		return nil, fmt.Errorf("image loading is disabled")
	}

	// Check cache
	l.mu.RLock()
	if cached, ok := l.cache[src]; ok {
		l.mu.RUnlock()
		return cached, nil
	}
	l.mu.RUnlock()

	var data *ImageData
	var err error

	if strings.HasPrefix(src, "data:") {
		data, err = l.loadBase64(src)
	} else if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		data, err = l.loadURL(src)
	} else {
		data, err = l.loadFile(src)
	}

	if err != nil {
		return nil, err
	}

	// Cache the result
	l.mu.Lock()
	l.cache[src] = data
	l.mu.Unlock()

	return data, nil
}

// loadBase64 loads an image from a data URI (e.g., data:image/png;base64,...)
func (l *Loader) loadBase64(src string) (*ImageData, error) {
	// Parse: data:[<mediatype>][;base64],<data>
	parts := strings.SplitN(src, ",", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid data URI")
	}

	header := parts[0] // e.g., "data:image/png;base64"
	encoded := parts[1]

	// Determine format from MIME type
	format := "png" // default
	if strings.Contains(header, "image/jpeg") || strings.Contains(header, "image/jpg") {
		format = "jpeg"
	} else if strings.Contains(header, "image/gif") {
		format = "gif"
	} else if strings.Contains(header, "image/png") {
		format = "png"
	}

	// Strip whitespace and newlines from base64 data (common in HTML)
	encoded = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, encoded)

	// Decode base64 — try standard encoding first, then others
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		// Try with padding stripped (RawStdEncoding)
		decoded, err = base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			// Try URL-safe encoding
			decoded, err = base64.URLEncoding.DecodeString(encoded)
			if err != nil {
				decoded, err = base64.RawURLEncoding.DecodeString(encoded)
				if err != nil {
					return nil, fmt.Errorf("failed to decode base64: %w", err)
				}
			}
		}
	}

	return l.processImageBytes(decoded, format)
}

// loadURL loads an image from an HTTP(S) URL.
func (l *Loader) loadURL(src string) (*ImageData, error) {
	resp, err := l.client.Get(src)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch image from URL %s: %w", src, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d fetching image: %s", resp.StatusCode, src)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read image response: %w", err)
	}

	// Determine format from content-type or URL
	format := detectFormat(resp.Header.Get("Content-Type"), src)

	return l.processImageBytes(data, format)
}

// loadFile loads an image from the filesystem.
func (l *Loader) loadFile(src string) (*ImageData, error) {
	path := src
	if !filepath.IsAbs(path) {
		if l.basePath != "" {
			path = filepath.Join(l.basePath, path)
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read image file %s: %w", path, err)
	}

	format := detectFormatFromExt(path)
	return l.processImageBytes(data, format)
}

// processImageBytes decodes raw image bytes and computes dimensions.
func (l *Loader) processImageBytes(data []byte, format string) (*ImageData, error) {
	// Decode to get dimensions using bytes.NewReader (not strings.NewReader)
	reader := bytes.NewReader(data)
	config, _, err := imgpkg.DecodeConfig(reader)
	if err != nil {
		// Try to use the data anyway with default dimensions
		return &ImageData{
			Data:     data,
			Format:   format,
			Width:    100,
			Height:   100,
			WidthPt:  75,
			HeightPt: 75,
		}, nil
	}

	// Convert pixels to points (at configured DPI)
	dpi := l.dpi
	if dpi <= 0 {
		dpi = 96
	}
	widthPt := float64(config.Width) * 72 / dpi
	heightPt := float64(config.Height) * 72 / dpi

	return &ImageData{
		Data:     data,
		Format:   format,
		Width:    config.Width,
		Height:   config.Height,
		WidthPt:  widthPt,
		HeightPt: heightPt,
	}, nil
}

func detectFormat(contentType, url string) string {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "jpeg") || strings.Contains(ct, "jpg") {
		return "jpeg"
	}
	if strings.Contains(ct, "png") {
		return "png"
	}
	if strings.Contains(ct, "gif") {
		return "gif"
	}
	return detectFormatFromExt(url)
}

func detectFormatFromExt(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".gif":
		return "gif"
	default:
		return "png"
	}
}
