// Package htmlpdf converts HTML+CSS documents to PDF without a headless browser.
// It works similarly to dompdf in PHP — parsing HTML/CSS, computing styles,
// performing layout, and rendering directly to PDF.
package htmlpdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/zlfzx/htmlpdf/font"
	"github.com/zlfzx/htmlpdf/image"
	"github.com/zlfzx/htmlpdf/internal/resource"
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

	// --- Resource loading (images, <link> stylesheets, @import) ---
	//
	// The zero values keep the permissive behavior of earlier versions.
	// For HTML you do not fully control, start from SecureOptions().

	// DisableRemoteResources blocks http:// and https:// resources.
	DisableRemoteResources bool

	// DisableLocalFiles blocks reading resources from the filesystem.
	DisableLocalFiles bool

	// RestrictToBasePath only allows local files inside BasePath; "..",
	// absolute paths and symlinks leading outside it are rejected. With an
	// empty BasePath all local files are rejected.
	RestrictToBasePath bool

	// BlockPrivateNetwork rejects remote resources on loopback, private,
	// link-local and other non-public addresses (e.g. 127.0.0.1, 10.0.0.0/8,
	// 169.254.169.254). The resolved IP of every connection is checked,
	// including redirects. HTTP proxies from the environment are not used.
	BlockPrivateNetwork bool

	// MaxResourceBytes limits the size of a single image or stylesheet.
	// 0 means DefaultMaxResourceBytes; a negative value means unlimited.
	MaxResourceBytes int64

	// ResourceTimeout limits a single HTTP request. 0 means 30 seconds.
	// Use ConvertContext to bound the whole conversion.
	ResourceTimeout time.Duration

	// MaxPages limits the number of pages in the output; exceeding it
	// returns ErrTooManyPages. 0 means DefaultMaxPages; a negative value
	// means unlimited.
	MaxPages int
}

// Limits applied when the corresponding Options field is zero.
const (
	DefaultMaxResourceBytes int64 = 20 << 20 // 20 MiB
	DefaultMaxPages               = 10000
)

// Page geometry limits, in points. Page sizes and margins outside these
// bounds are rejected (from Options) or ignored (from CSS @page rules).
const (
	minPageDimension    = 36    // 0.5 inch
	maxPageDimension    = 14400 // 200 inches, the PDF user-space limit
	minContentDimension = 18    // 0.25 inch of usable area
)

var (
	// ErrResourceBlocked is wrapped by errors for resources rejected by the
	// loading policy.
	ErrResourceBlocked = resource.ErrBlocked
	// ErrResourceTooLarge is wrapped by errors for resources over MaxResourceBytes.
	ErrResourceTooLarge = resource.ErrTooLarge
	// ErrTooManyPages is returned when the document exceeds MaxPages.
	ErrTooManyPages = render.ErrTooManyPages
	// ErrInvalidPage is returned when the page size or margins are unusable.
	ErrInvalidPage = errors.New("htmlpdf: invalid page size or margins")
)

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

// SecureOptions returns DefaultOptions hardened for untrusted HTML:
// remote resources are disabled, local files are limited to BasePath (set
// it to allow images or stylesheets from a directory), private networks are
// blocked if remote loading is re-enabled, and resource size and page count
// are capped. Data URI images keep working.
//
// Also bound the total time with ConvertContext.
func SecureOptions() Options {
	o := DefaultOptions()
	o.DisableRemoteResources = true
	o.RestrictToBasePath = true
	o.BlockPrivateNetwork = true
	o.MaxResourceBytes = 5 << 20
	o.ResourceTimeout = 10 * time.Second
	o.MaxPages = 500
	return o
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
	return c.ConvertContext(context.Background(), r, w)
}

// ConvertContext is like Convert but stops loading resources and rendering
// once ctx is cancelled, returning ctx.Err().
func (c *Converter) ConvertContext(ctx context.Context, r io.Reader, w io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}

	// Apply orientation
	pageSize := c.opts.PageSize
	if pageSize.Width == 0 && pageSize.Height == 0 {
		pageSize = A4
	}
	if c.opts.Orientation == Landscape {
		pageSize.Width, pageSize.Height = pageSize.Height, pageSize.Width
	}
	if err := validatePage(pageSize, c.opts.Margin); err != nil {
		return err
	}

	fetcher := resource.New(ctx, c.resourcePolicy())
	defer fetcher.Close()

	// Step 1: Parse HTML into a document tree
	doc, err := parser.ParseHTML(r)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Step 2: Extract and parse stylesheets (inline styles + <style> blocks + <link> + @import)
	cssLoader := func(url string) (string, error) {
		data, _, err := fetcher.Fetch(url)
		return string(data), err
	}
	stylesheets := parser.ExtractStylesWithLoader(doc, cssLoader, c.opts.BaseURL)
	if err := ctx.Err(); err != nil {
		return err
	}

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

	imgLoader := image.NewLoaderWithFetcher(fetcher.Fetch, c.opts.DPI, c.opts.EnableImages)

	layoutTree := layout.BuildLayoutTree(styledTree, layout.Config{
		ContainerWidth:  contentWidth,
		ContainerHeight: contentHeight,
		FontManager:     c.fontManager,
		ImageLoader:     imgLoader,
	})
	if err := ctx.Err(); err != nil {
		return err
	}

	maxPages := c.opts.MaxPages
	if maxPages == 0 {
		maxPages = DefaultMaxPages
	}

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
		Title:         c.opts.Title,
		Author:        c.opts.Author,
		Subject:       c.opts.Subject,
		MaxPages:      maxPages,
		Context:       ctx,
	})

	return renderer.Render(layoutTree, w)
}

// resourcePolicy translates Options into a resource loading policy.
func (c *Converter) resourcePolicy() resource.Policy {
	maxBytes := c.opts.MaxResourceBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxResourceBytes
	}
	return resource.Policy{
		AllowRemote:         !c.opts.DisableRemoteResources,
		AllowLocal:          !c.opts.DisableLocalFiles,
		BasePath:            c.opts.BasePath,
		RestrictToBasePath:  c.opts.RestrictToBasePath,
		BlockPrivateNetwork: c.opts.BlockPrivateNetwork,
		MaxBytes:            maxBytes,
		Timeout:             c.opts.ResourceTimeout,
	}
}

// validatePage checks that a page size and margins leave a usable area.
func validatePage(size PageSize, m Margin) error {
	vals := []float64{size.Width, size.Height, m.Top, m.Right, m.Bottom, m.Left}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%w: non-finite value", ErrInvalidPage)
		}
	}
	if size.Width < minPageDimension || size.Height < minPageDimension ||
		size.Width > maxPageDimension || size.Height > maxPageDimension {
		return fmt.Errorf("%w: page %.2fx%.2fpt must be between %d and %d points per side",
			ErrInvalidPage, size.Width, size.Height, minPageDimension, maxPageDimension)
	}
	if m.Top < 0 || m.Right < 0 || m.Bottom < 0 || m.Left < 0 {
		return fmt.Errorf("%w: negative margin", ErrInvalidPage)
	}
	if size.Width-m.Left-m.Right < minContentDimension || size.Height-m.Top-m.Bottom < minContentDimension {
		return fmt.Errorf("%w: margins leave less than %dpt of content area", ErrInvalidPage, minContentDimension)
	}
	return nil
}

// applyPageRules applies @page CSS rules to override page size and margins.
// If the resulting page is unusable (see validatePage), the @page rules are
// ignored and the configured page size and margins are kept.
func (c *Converter) applyPageRules(sheets []parser.Stylesheet, pageSize PageSize) (PageSize, Margin) {
	origSize, origMargin := pageSize, c.opts.Margin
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

	if validatePage(pageSize, margin) != nil {
		return origSize, origMargin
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
