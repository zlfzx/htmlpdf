// Package htmlpdf converts HTML+CSS documents to PDF without a headless browser.
// It works similarly to dompdf in PHP — parsing HTML/CSS, computing styles,
// performing layout, and rendering directly to PDF.
package htmlpdf

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zlfzx/htmlpdf/font"
	"github.com/zlfzx/htmlpdf/image"
	"github.com/zlfzx/htmlpdf/layout"
	"github.com/zlfzx/htmlpdf/parser"
	"github.com/zlfzx/htmlpdf/render"
	"github.com/zlfzx/htmlpdf/style"
)

// PageSize represents the dimensions of a PDF page in points (1 point = 1/72 inch).
type PageSize struct {
	Width  float64
	Height float64
}

// Orientation represents the page orientation.
type Orientation string

const (
	Portrait  Orientation = "portrait"
	Landscape Orientation = "landscape"
)

// Predefined page sizes (portrait orientation).
var (
	A4     = PageSize{Width: 595.28, Height: 841.89}
	Letter = PageSize{Width: 612, Height: 792}
	Legal  = PageSize{Width: 612, Height: 1008}
	A3     = PageSize{Width: 841.89, Height: 1190.55}
	A5     = PageSize{Width: 419.53, Height: 595.28}
	B4     = PageSize{Width: 708.66, Height: 1000.63}
	B5     = PageSize{Width: 498.90, Height: 708.66}
)

// Margin represents page margins in points.
type Margin struct {
	Top    float64
	Right  float64
	Bottom float64
	Left   float64
}

// Options configures the PDF generation.
type Options struct {
	// Page size (default: A4)
	PageSize PageSize

	// Page orientation (default: portrait)
	Orientation Orientation

	// Page margins (default: 72pt / 1 inch on all sides)
	Margin Margin

	// Base URL for resolving relative URLs (images, stylesheets)
	BaseURL string

	// Base path for resolving relative file paths
	BasePath string

	// Default font family when none is specified in CSS
	DefaultFontFamily string

	// Default font size in points (default: 12)
	DefaultFontSize float64

	// Enable/disable image loading (default: true)
	EnableImages bool

	// DPI for image rendering (default: 96)
	DPI float64

	// Title metadata for the PDF document
	Title string

	// Author metadata for the PDF document
	Author string

	// Subject metadata for the PDF document
	Subject string
}

// DefaultOptions returns a set of reasonable default options.
func DefaultOptions() Options {
	return Options{
		PageSize:    A4,
		Orientation: Portrait,
		Margin: Margin{
			Top:    72,
			Right:  72,
			Bottom: 72,
			Left:   72,
		},
		DefaultFontFamily: "Helvetica",
		DefaultFontSize:   12,
		EnableImages:      true,
		DPI:               96,
	}
}

// Converter is the main entry point for HTML-to-PDF conversion.
type Converter struct {
	opts        Options
	fontManager *font.Manager
}

// New creates a new Converter with the given options.
func New(opts Options) *Converter {
	fm := font.NewManager(opts.DefaultFontFamily)
	return &Converter{
		opts:        opts,
		fontManager: fm,
	}
}

// NewDefault creates a new Converter with default options.
func NewDefault() *Converter {
	return New(DefaultOptions())
}

// RegisterFont registers a custom TTF font for use in CSS font-family.
//
// family: the CSS font-family name to use in HTML/CSS (e.g., "CustomFont")
// style: "normal", "bold", "italic", or "bolditalic"
// ttfPath: filesystem path to the .ttf file
func (c *Converter) RegisterFont(family, fontStyle, ttfPath string) {
	c.fontManager.RegisterFont(family, fontStyle, ttfPath)
}

// RegisterFontFamily registers a complete font family (normal, bold, italic, bolditalic).
// Pass empty string for styles you don't have.
func (c *Converter) RegisterFontFamily(family, normalPath, boldPath, italicPath, boldItalicPath string) {
	c.fontManager.RegisterFontFamily(family, normalPath, boldPath, italicPath, boldItalicPath)
}

// ConvertString converts an HTML string to PDF, writing the result to w.
func (c *Converter) ConvertString(html string, w io.Writer) error {
	return c.Convert(strings.NewReader(html), w)
}

// Convert reads HTML from r and writes the resulting PDF to w.
func (c *Converter) Convert(r io.Reader, w io.Writer) error {
	// Apply orientation
	pageSize := c.opts.PageSize
	if c.opts.Orientation == Landscape {
		pageSize.Width, pageSize.Height = pageSize.Height, pageSize.Width
	}

	// Step 1: Parse HTML into a document tree
	doc, err := parser.ParseHTML(r)
	if err != nil {
		return err
	}

	// Step 2: Extract and parse stylesheets (inline styles + <style> blocks + <link> + @import)
	cssLoader := newCSSLoader(c.opts.BaseURL, c.opts.BasePath)
	stylesheets := parser.ExtractStylesWithLoader(doc, cssLoader, c.opts.BaseURL)

	// Step 2.5: Apply @page rules to override page options
	pageSize, margin := c.applyPageRules(stylesheets, pageSize)

	// Step 3: Compute styles for all elements (cascade + inheritance)
	styledTree := style.ComputeStyles(doc, stylesheets, style.Config{
		DefaultFontFamily: c.opts.DefaultFontFamily,
		DefaultFontSize:   c.opts.DefaultFontSize,
	})

	// Step 4: Build layout tree and perform layout
	contentWidth := pageSize.Width - margin.Left - margin.Right
	contentHeight := pageSize.Height - margin.Top - margin.Bottom

	// Create image loader
	imgLoader := image.NewLoader(c.opts.BaseURL, c.opts.BasePath, c.opts.DPI, c.opts.EnableImages)

	layoutTree := layout.BuildLayoutTree(styledTree, layout.Config{
		ContainerWidth:  contentWidth,
		ContainerHeight: contentHeight,
		FontManager:     c.fontManager,
		ImageLoader:     imgLoader,
	})

	// Step 5: Render to PDF
	renderer := render.NewPDFRenderer(render.Config{
		PageWidth:     pageSize.Width,
		PageHeight:    pageSize.Height,
		MarginTop:     margin.Top,
		MarginLeft:    margin.Left,
		MarginRight:   margin.Right,
		MarginBottom:  margin.Bottom,
		ContentWidth:  contentWidth,
		ContentHeight: contentHeight,
		DPI:           c.opts.DPI,
		FontManager:   c.fontManager,
	})

	return renderer.Render(layoutTree, w)
}

// applyPageRules applies @page CSS rules to override page size and margins.
func (c *Converter) applyPageRules(sheets []parser.Stylesheet, pageSize PageSize) (PageSize, Margin) {
	margin := c.opts.Margin

	for _, sheet := range sheets {
		for _, pr := range sheet.PageRules {
			for _, decl := range pr.Declarations {
				switch decl.Property {
				case "margin":
					v := parsePageMargin(decl.Value)
					margin = v
				case "margin-top":
					margin.Top = parsePtValue(decl.Value)
				case "margin-right":
					margin.Right = parsePtValue(decl.Value)
				case "margin-bottom":
					margin.Bottom = parsePtValue(decl.Value)
				case "margin-left":
					margin.Left = parsePtValue(decl.Value)
				case "size":
					pageSize = parsePageSize(decl.Value, pageSize)
				}
			}
		}
	}

	return pageSize, margin
}

// parsePageMargin parses a shorthand margin value for @page.
func parsePageMargin(val string) Margin {
	parts := strings.Fields(val)
	switch len(parts) {
	case 1:
		v := parsePtValue(parts[0])
		return Margin{Top: v, Right: v, Bottom: v, Left: v}
	case 2:
		tb := parsePtValue(parts[0])
		lr := parsePtValue(parts[1])
		return Margin{Top: tb, Right: lr, Bottom: tb, Left: lr}
	case 3:
		t := parsePtValue(parts[0])
		lr := parsePtValue(parts[1])
		b := parsePtValue(parts[2])
		return Margin{Top: t, Right: lr, Bottom: b, Left: lr}
	case 4:
		return Margin{
			Top:    parsePtValue(parts[0]),
			Right:  parsePtValue(parts[1]),
			Bottom: parsePtValue(parts[2]),
			Left:   parsePtValue(parts[3]),
		}
	}
	return Margin{Top: 72, Right: 72, Bottom: 72, Left: 72}
}

// parsePtValue converts a CSS length to points.
func parsePtValue(s string) float64 {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "cm") {
		v := parseFloat(strings.TrimSuffix(s, "cm"))
		return v * 28.3465
	}
	if strings.HasSuffix(s, "mm") {
		v := parseFloat(strings.TrimSuffix(s, "mm"))
		return v * 2.83465
	}
	if strings.HasSuffix(s, "in") {
		v := parseFloat(strings.TrimSuffix(s, "in"))
		return v * 72
	}
	if strings.HasSuffix(s, "pt") {
		return parseFloat(strings.TrimSuffix(s, "pt"))
	}
	if strings.HasSuffix(s, "px") {
		v := parseFloat(strings.TrimSuffix(s, "px"))
		return v * 0.75
	}
	// Default: assume pt
	return parseFloat(s)
}

// parsePageSize parses a @page size declaration.
func parsePageSize(val string, current PageSize) PageSize {
	val = strings.TrimSpace(strings.ToLower(val))
	parts := strings.Fields(val)

	// Named sizes
	for _, part := range parts {
		switch part {
		case "a4":
			current = A4
		case "a3":
			current = A3
		case "a5":
			current = A5
		case "letter":
			current = Letter
		case "legal":
			current = Legal
		case "landscape":
			current.Width, current.Height = current.Height, current.Width
		case "portrait":
			// default, do nothing
		}
	}

	// Two-value form: width height
	if len(parts) == 2 {
		w := parsePtValue(parts[0])
		h := parsePtValue(parts[1])
		if w > 0 && h > 0 {
			current = PageSize{Width: w, Height: h}
		}
	}

	return current
}

func parseFloat(s string) float64 {
	s = strings.TrimSpace(s)
	v := 0.0
	for i, ch := range s {
		if (ch >= '0' && ch <= '9') || ch == '.' || (ch == '-' && i == 0) {
			continue
		}
		s = s[:i]
		break
	}
	fmt.Sscanf(s, "%f", &v)
	return v
}

// newCSSLoader creates a stylesheet loader that fetches CSS from URLs or files.
func newCSSLoader(baseURL, basePath string) parser.StylesheetLoader {
	return func(url string) (string, error) {
		if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
			return fetchCSS(url)
		}
		return loadCSSFile(url, basePath)
	}
}

// fetchCSS fetches a CSS file from an HTTP URL.
func fetchCSS(url string) (string, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d fetching CSS: %s", resp.StatusCode, url)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// loadCSSFile loads a CSS file from the filesystem.
func loadCSSFile(path, basePath string) (string, error) {
	if !filepath.IsAbs(path) && basePath != "" {
		path = filepath.Join(basePath, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ConvertFile reads an HTML file and writes the resulting PDF to outputPath.
func (c *Converter) ConvertFile(htmlPath, outputPath string) error {
	htmlFile, err := os.Open(htmlPath)
	if err != nil {
		return err
	}
	defer htmlFile.Close()

	pdfFile, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer pdfFile.Close()

	return c.Convert(htmlFile, pdfFile)
}

// ConvertStringToFile converts an HTML string to a PDF file.
func (c *Converter) ConvertStringToFile(html, outputPath string) error {
	pdfFile, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer pdfFile.Close()

	return c.ConvertString(html, pdfFile)
}

// ConvertToBytes converts HTML string to PDF and returns the bytes.
func (c *Converter) ConvertToBytes(html string) ([]byte, error) {
	var buf bytes.Buffer
	err := c.ConvertString(html, &buf)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
