// Package image handles image loading from various sources for PDF embedding.
package image

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zlfzx/htmlpdf/internal/resource"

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

// MaxPixels is the largest image (width × height) that will be embedded.
// Decoding an image needs memory proportional to its pixel count, so this
// guards against decompression bombs (a tiny file declaring huge dimensions).
const MaxPixels = 50_000_000

// Fetcher loads the raw bytes of a non-data-URI image source (URL or path).
// contentType may be empty when unknown.
type Fetcher func(src string) (data []byte, contentType string, err error)

// Loader handles loading images from different sources.
type Loader struct {
	mu      sync.RWMutex
	cache   map[string]cacheEntry
	enabled bool
	dpi     float64
	fetch   Fetcher
}

// cacheEntry caches both successes and failures, so a source that is slow
// or blocked is attempted only once per conversion.
type cacheEntry struct {
	data *ImageData
	err  error
}

// NewLoader creates a new image loader that reads local files (relative to
// basePath) and http(s) URLs without restrictions. baseURL is unused and kept
// for API compatibility.
func NewLoader(baseURL, basePath string, dpi float64, enabled bool) *Loader {
	f := resource.New(context.Background(), resource.Policy{
		AllowRemote: true,
		AllowLocal:  true,
		BasePath:    basePath,
	})
	return NewLoaderWithFetcher(f.Fetch, dpi, enabled)
}

// NewLoaderWithFetcher creates an image loader that uses fetch for every
// source except data URIs.
func NewLoaderWithFetcher(fetch Fetcher, dpi float64, enabled bool) *Loader {
	return &Loader{
		cache:   make(map[string]cacheEntry),
		enabled: enabled,
		dpi:     dpi,
		fetch:   fetch,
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
		return cached.data, cached.err
	}
	l.mu.RUnlock()

	var data *ImageData
	var err error

	if strings.HasPrefix(src, "data:") {
		data, err = l.loadBase64(src)
	} else {
		data, err = l.loadFetched(src)
	}

	l.mu.Lock()
	l.cache[src] = cacheEntry{data: data, err: err}
	l.mu.Unlock()

	return data, err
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

// loadFetched loads an image from a URL or file path via the fetcher.
func (l *Loader) loadFetched(src string) (*ImageData, error) {
	if l.fetch == nil {
		return nil, fmt.Errorf("no image fetcher configured")
	}
	data, contentType, err := l.fetch(src)
	if err != nil {
		return nil, fmt.Errorf("failed to load image %s: %w", src, err)
	}
	return l.processImageBytes(data, detectFormat(contentType, src))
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

	if int64(config.Width)*int64(config.Height) > MaxPixels {
		return nil, fmt.Errorf("image is %dx%d pixels, limit is %d pixels", config.Width, config.Height, MaxPixels)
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
