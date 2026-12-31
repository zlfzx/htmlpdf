// Package render handles PDF output from the layout tree.
package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"github.com/zlfzx/htmlpdf/font"
	"github.com/zlfzx/htmlpdf/image"
	"github.com/zlfzx/htmlpdf/layout"
	"github.com/zlfzx/htmlpdf/style"
	"github.com/zlfzx/htmlpdf/svg"
)

// pt2mm converts points to millimeters.
const pt2mm = 0.352778

// ErrTooManyPages is returned when a document needs more pages than
// Config.MaxPages allows.
var ErrTooManyPages = errors.New("htmlpdf: document exceeds page limit")

// hardPageCap bounds page indexes even when MaxPages is unlimited, so
// absurd coordinates cannot overflow int conversions.
const hardPageCap = 1_000_000_000

// ctxCheckInterval is how many boxes are rendered between context checks.
const ctxCheckInterval = 256

// Config holds PDF rendering configuration.
type Config struct {
	PageWidth     float64
	PageHeight    float64
	MarginTop     float64
	MarginLeft    float64
	MarginRight   float64
	MarginBottom  float64
	ContentWidth  float64
	ContentHeight float64
	DPI           float64
	FontManager   *font.Manager
	// Document metadata for the PDF Info dictionary. Empty values are omitted.
	Title   string
	Author  string
	Subject string
	// MaxPages limits the number of pages. <= 0 means unlimited.
	MaxPages int
	// Context, when set, aborts rendering once it is cancelled.
	Context context.Context
}

// PDFRenderer renders a layout tree to PDF.
type PDFRenderer struct {
	cfg        Config
	pdf        *fpdf.Fpdf
	pageNum    int
	imgCounter int
	// Page tracking for auto page break
	pageContentHeight float64 // in points
	// Page break offset: accumulated Y-offset from explicit page breaks.
	// When a page break occurs at Y, we calculate how much extra space is needed
	// to push content to the next page boundary.
	pageBreakOffsets []float64 // layout-Y positions where page breaks occur, in document order
	// breakPrefixMax[i] is max(pageBreakOffsets[:i+1]) and breakCumOffset[i]
	// the page offset accumulated after processing break i; they make
	// effectiveY a binary search instead of a scan over all breaks.
	breakPrefixMax []float64
	breakCumOffset []float64
	// Cached Unicode translator for built-in fonts (cp1252)
	unicodeTranslator func(string) string
	// err records the first fatal error (page limit, cancellation).
	err        error
	boxCounter int
	// images maps loaded image data to its registered fpdf name, so an
	// image used many times is decoded and registered once.
	images map[*image.ImageData]string
}

// NewPDFRenderer creates a new PDF renderer with the given config.
func NewPDFRenderer(cfg Config) *PDFRenderer {
	return &PDFRenderer{
		cfg:               cfg,
		pageContentHeight: cfg.ContentHeight,
	}
}

// setInfo stores one Info-dictionary entry if the value is not empty. Purely
// ASCII values are written as PDFDocEncoding literal strings so that simple
// tools can grep them; anything else is stored as UTF-16BE, as the PDF
// standard requires for characters outside PDFDocEncoding.
func setInfo(set func(string, bool), value string) {
	switch {
	case value == "":
		return
	case isASCII(value):
		set(value, false)
	default:
		set(value, true)
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7F {
			return false
		}
	}
	return true
}

// Render renders the layout tree to PDF and writes to w.
func (r *PDFRenderer) Render(root *layout.Box, w io.Writer) error {
	pageWidthMM := r.cfg.PageWidth * pt2mm
	pageHeightMM := r.cfg.PageHeight * pt2mm
	marginTopMM := r.cfg.MarginTop * pt2mm
	marginLeftMM := r.cfg.MarginLeft * pt2mm
	marginRightMM := r.cfg.MarginRight * pt2mm

	r.pdf = fpdf.NewCustom(&fpdf.InitType{
		OrientationStr: "P",
		UnitStr:        "mm",
		Size: fpdf.SizeType{
			Wd: pageWidthMM,
			Ht: pageHeightMM,
		},
	})

	r.pdf.SetMargins(marginLeftMM, marginTopMM, marginRightMM)
	r.pdf.SetAutoPageBreak(false, 0)

	// Document metadata goes into the PDF Info dictionary.
	setInfo(r.pdf.SetTitle, r.cfg.Title)
	setInfo(r.pdf.SetAuthor, r.cfg.Author)
	setInfo(r.pdf.SetSubject, r.cfg.Subject)

	// Register custom fonts. fpdf joins font paths onto its font directory
	// (default "."), which turns absolute paths into cwd-relative ones; an
	// empty directory keeps absolute paths intact and relative paths
	// relative to the working directory.
	r.pdf.SetFontLocation("")
	if r.cfg.FontManager != nil {
		for _, fontDef := range r.cfg.FontManager.AllCustomFonts() {
			r.pdf.AddUTF8Font(fontDef.Family, fontDef.Style, fontDef.Path)
			if err := r.pdf.Error(); err != nil {
				return fmt.Errorf("htmlpdf: register font %q (%s): %w", fontDef.Family, fontDef.Path, err)
			}
		}
	}

	// Pre-scan the layout tree to collect page break positions
	r.pageBreakOffsets = nil
	r.collectPageBreaks(root)
	r.prepareBreakOffsets()

	// Calculate total number of pages needed and pre-create them all.
	// This allows random-access page rendering (needed for split table cells).
	if r.pageContentHeight <= 0 || math.IsNaN(r.pageContentHeight) || math.IsInf(r.pageContentHeight, 0) {
		return fmt.Errorf("htmlpdf: invalid page content height %v", r.pageContentHeight)
	}
	totalEffectiveHeight := r.effectiveY(root.Height)
	if math.IsNaN(totalEffectiveHeight) {
		return fmt.Errorf("htmlpdf: invalid document height")
	}
	pagesNeeded := math.Floor((totalEffectiveHeight+0.5)/r.pageContentHeight) + 1
	if err := r.checkPageCount(pagesNeeded); err != nil {
		return err
	}
	totalPages := int(pagesNeeded)
	if totalPages < 1 {
		totalPages = 1
	}

	r.pdf.AddPage()
	for i := 1; i < totalPages; i++ {
		r.pdf.AddPage()
	}
	r.pageNum = totalPages

	// Cache the Unicode translator (cp1252) for built-in fonts
	r.unicodeTranslator = r.pdf.UnicodeTranslatorFromDescriptor("")

	// Render all boxes. Layout coordinates are relative to (0,0) of the content area.
	// We offset by MarginLeft and MarginTop when rendering.
	r.renderBox(root)
	if r.err != nil {
		return r.err
	}
	return r.pdf.Output(w)
}

// checkPageCount returns ErrTooManyPages if pages exceeds the limit.
func (r *PDFRenderer) checkPageCount(pages float64) error {
	limit := float64(hardPageCap)
	if r.cfg.MaxPages > 0 {
		limit = float64(r.cfg.MaxPages)
	}
	if pages > limit || math.IsInf(pages, 0) {
		return fmt.Errorf("%w: document needs %.0f pages, limit is %.0f", ErrTooManyPages, pages, limit)
	}
	return nil
}

// setPage activates the given 1-based page, creating pages as needed.
// It returns false (and records r.err) if that would exceed the page limit.
func (r *PDFRenderer) setPage(targetPage int) bool {
	if r.err != nil {
		return false
	}
	if targetPage > r.pageNum {
		if err := r.checkPageCount(float64(targetPage)); err != nil {
			r.err = err
			return false
		}
		for r.pageNum < targetPage {
			r.pdf.AddPage()
			r.pageNum++
		}
	}
	r.pdf.SetPage(targetPage)
	return true
}

// collectPageBreaks walks the layout tree and records Y positions of explicit page breaks.
func (r *PDFRenderer) collectPageBreaks(box *layout.Box) {
	if box == nil {
		return
	}
	if box.PageBreakBefore {
		y := box.Y - box.PaddingTop - box.BorderTop - box.MarginTop
		if y < 0 {
			y = 0
		}
		r.pageBreakOffsets = append(r.pageBreakOffsets, y)
	}
	for _, child := range box.Children {
		r.collectPageBreaks(child)
	}
	if box.PageBreakAfter {
		y := box.Y + box.Height + box.PaddingBottom + box.BorderBottom + box.MarginBottom
		r.pageBreakOffsets = append(r.pageBreakOffsets, y)
	}
}

// pageIndex returns the 0-based page index for a given effective Y coordinate.
// Uses a small epsilon to avoid floating point boundary issues where a Y value
// like 1483.79 with pageHeight=741.89 could give localY slightly > pageHeight.
func (r *PDFRenderer) pageIndex(effectiveY float64) int {
	const epsilon = 0.5
	f := (effectiveY + epsilon) / r.pageContentHeight
	if !(f >= 0) { // negative or NaN
		return 0
	}
	if f > hardPageCap {
		return hardPageCap
	}
	return int(f)
}

// toPageX converts a layout X coordinate to mm on the page.
func (r *PDFRenderer) toPageX(x float64) float64 {
	return (r.cfg.MarginLeft + x) * pt2mm
}

// toPageY converts a layout Y coordinate to mm on the page (handling pagination).
// It accounts for both explicit page breaks and auto page breaks.
func (r *PDFRenderer) toPageY(y float64) float64 {
	effectiveY := r.effectiveY(y)

	pageIdx := r.pageIndex(effectiveY)
	localY := effectiveY - float64(pageIdx)*r.pageContentHeight
	if localY < 0 {
		localY = 0
	}

	// Switch to the correct page (1-indexed in fpdf)
	r.setPage(pageIdx + 1)

	return (r.cfg.MarginTop + localY) * pt2mm
}

// renderBox recursively renders a box.
func (r *PDFRenderer) renderBox(box *layout.Box) {
	if box == nil || r.err != nil {
		return
	}
	r.boxCounter++
	if r.cfg.Context != nil && r.boxCounter%ctxCheckInterval == 0 {
		if err := r.cfg.Context.Err(); err != nil {
			r.err = err
			return
		}
	}

	// Page breaks are now handled by toPageY via pageBreakOffsets.
	// We no longer manually add pages here to avoid double-counting.

	switch box.Type {
	case layout.TextBox:
		r.renderText(box)
	case layout.ImageBox:
		r.renderImage(box)
	case layout.SVGBox:
		r.renderSVG(box)
	case layout.HRBox:
		r.renderHR(box)
	case layout.LineBreakBox:
		// no visual output
	case layout.ListItemBox:
		r.renderListItem(box)
	default:
		// Draw background and borders for boxes with visual styles
		if box.Style != nil && hasVisualStyle(box) {
			r.drawBoxDecoration(box)
		}
		r.renderChildren(box.Children)
	}
}

// renderChildren renders child boxes, drawing consecutive words of the same
// line and style as a single text run.
func (r *PDFRenderer) renderChildren(children []*layout.Box) {
	for i := 0; i < len(children); i++ {
		child := children[i]
		if child.Type != layout.TextBox || r.err != nil {
			r.renderBox(child)
			continue
		}
		end := r.textRunEnd(children, i)
		if end == i {
			r.renderBox(child)
			continue
		}
		words := make([]string, 0, end-i+1)
		for _, b := range children[i : end+1] {
			words = append(words, b.Text)
		}
		last := children[end]
		run := *child
		run.Text = strings.Join(words, " ")
		run.Width = last.X + last.Width - child.X
		r.renderBox(&run)
		i = end
	}
}

// textRunEnd returns the index of the last text box that can be merged with
// children[start]: same style, same line, and separated from its predecessor
// by exactly one space, so drawing them as one string with spaces puts every
// word where layout placed it.
func (r *PDFRenderer) textRunEnd(children []*layout.Box, start int) int {
	first := children[start]
	if first.Style == nil || r.cfg.FontManager == nil {
		return start
	}
	s := first.Style
	if s.WhiteSpace == "pre" || s.WhiteSpace == "pre-wrap" {
		return start
	}
	fontSize := s.FontSize.ToPoints(12, r.cfg.ContentWidth)
	if fontSize <= 0 {
		fontSize = 12
	}
	space := r.cfg.FontManager.SpaceWidth(s.FontFamily, font.FontStyle{
		Family: s.FontFamily, Bold: s.FontWeight >= 700, Italic: s.FontStyle == "italic",
	}, fontSize)

	end := start
	for j := start + 1; j < len(children); j++ {
		prev, next := children[j-1], children[j]
		if next.Type != layout.TextBox || next.Style != s || next.Y != first.Y || next.Text == "" {
			break
		}
		if math.Abs(next.X-(prev.X+prev.Width+space)) > 0.01 {
			break
		}
		end = j
	}
	return end
}

// renderText renders a text box.
func (r *PDFRenderer) renderText(box *layout.Box) {
	if box.Text == "" || box.Style == nil {
		return
	}

	s := box.Style

	fontSize := s.FontSize.ToPoints(12, r.cfg.ContentWidth)
	if fontSize <= 0 {
		fontSize = 12
	}

	// Resolve position FIRST so toPageY activates the correct page before
	// SetFont/SetTextColor write their commands to the page stream.
	x := r.toPageX(box.X)
	y := r.toPageY(box.Y)

	// Setup font (must come after toPageY so it targets the correct page)
	fontFamily, fontStyle, isCustom := r.resolveFont(s)
	if s.TextDecoration == "underline" {
		fontStyle += "U"
	}

	r.pdf.SetFont(fontFamily, fontStyle, fontSize)
	r.pdf.SetTextColor(s.Color.R, s.Color.G, s.Color.B)

	// Translate text for built-in fonts (which only support WinAnsiEncoding).
	// For custom UTF-8 fonts, use the text as-is.
	text := box.Text
	if !isCustom {
		// Use fpdf's built-in Unicode to WinAnsi (cp1252) translator.
		// This handles em dash, en dash, curly quotes, etc.
		text = r.unicodeTranslator(text)
	}

	// Text is positioned at baseline; approximate baseline offset
	baselineOffset := fontSize * pt2mm * 0.75
	r.pdf.Text(x, y+baselineOffset, text)

	// Strikethrough
	if s.TextDecoration == "line-through" {
		lineY := y + fontSize*pt2mm*0.4
		r.pdf.SetDrawColor(s.Color.R, s.Color.G, s.Color.B)
		r.pdf.SetLineWidth(fontSize * pt2mm * 0.05)
		r.pdf.Line(x, lineY, x+box.Width*pt2mm, lineY)
	}
}

// resolveFont returns the fpdf family/style for a computed style, picking the
// first available family from the CSS font-family list.
func (r *PDFRenderer) resolveFont(s *style.ComputedStyle) (family, fontStyle string, custom bool) {
	bold := s.FontWeight >= 700
	italic := s.FontStyle == "italic"
	if r.cfg.FontManager != nil {
		return r.cfg.FontManager.Resolve(s.FontFamily, bold, italic)
	}
	fontStyle = ""
	if bold {
		fontStyle += "B"
	}
	if italic {
		fontStyle += "I"
	}
	return font.MapFontFamily(s.FontFamily), fontStyle, false
}

// renderImage renders an image.
func (r *PDFRenderer) renderImage(box *layout.Box) {
	if box.ImageData == nil || len(box.ImageData.Data) == 0 {
		return
	}

	x := r.toPageX(box.X)
	y := r.toPageY(box.Y)
	w := box.Width * pt2mm
	h := box.Height * pt2mm

	if name, ok := r.images[box.ImageData]; ok {
		if name != "" {
			r.pdf.ImageOptions(name, x, y, w, h, false, fpdf.ImageOptions{ImageType: box.ImageData.Format}, 0, "")
			if r.pdf.Err() {
				r.pdf.ClearError()
			}
		}
		return
	}

	r.imgCounter++
	imgName := fmt.Sprintf("img_%d", r.imgCounter)

	// Use recover to handle any panics from malformed image data
	// (some fpdf versions panic instead of returning an error for corrupt images)
	var info *fpdf.ImageInfoType
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				info = nil
				// Reset any internal fpdf error state if possible
				if r.pdf.Err() {
					r.pdf.ClearError()
				}
			}
		}()
		reader := bytes.NewReader(box.ImageData.Data)
		info = r.pdf.RegisterImageOptionsReader(imgName, fpdf.ImageOptions{
			ImageType: box.ImageData.Format,
		}, reader)
	}()

	if r.images == nil {
		r.images = make(map[*image.ImageData]string)
	}
	if info == nil || r.pdf.Err() {
		// Image registration failed — skip this image silently
		if r.pdf.Err() {
			r.pdf.ClearError()
		}
		r.images[box.ImageData] = "" // do not retry for later uses
		return
	}
	r.images[box.ImageData] = imgName

	r.pdf.ImageOptions(imgName, x, y, w, h, false, fpdf.ImageOptions{
		ImageType: box.ImageData.Format,
	}, 0, "")

	// Clear any error from image rendering (e.g., corrupt data)
	if r.pdf.Err() {
		r.pdf.ClearError()
	}
}

// renderSVG renders an inline SVG element.
func (r *PDFRenderer) renderSVG(box *layout.Box) {
	if box.SVGContent == "" {
		return
	}

	// The SVG parser/renderer handles untrusted markup; a malformed document
	// must not take down the whole conversion.
	defer func() {
		if rec := recover(); rec != nil && r.pdf.Err() {
			r.pdf.ClearError()
		}
	}()

	svgData, err := svg.Parse(box.SVGContent)
	if err != nil {
		return
	}

	if box.Style != nil {
		svgData.Color = [3]int{box.Style.Color.R, box.Style.Color.G, box.Style.Color.B}
	}

	x := r.toPageX(box.X)
	y := r.toPageY(box.Y)
	w := box.Width * pt2mm
	h := box.Height * pt2mm

	svg.Render(r.pdf, svgData, x, y, w, h)
}

// renderHR renders a horizontal rule.
func (r *PDFRenderer) renderHR(box *layout.Box) {
	x := r.toPageX(box.X)
	y := r.toPageY(box.Y)
	w := box.Width * pt2mm

	if box.Style != nil {
		r.pdf.SetDrawColor(
			box.Style.BorderTopColor.R,
			box.Style.BorderTopColor.G,
			box.Style.BorderTopColor.B,
		)
	} else {
		r.pdf.SetDrawColor(128, 128, 128)
	}

	lineWidth := 0.3 // default
	if box.BorderTop > 0 {
		lineWidth = box.BorderTop * pt2mm
	}
	r.pdf.SetLineWidth(lineWidth)
	r.pdf.SetDashPattern([]float64{}, 0)
	r.pdf.Line(x, y, x+w, y)
}

// renderListItem renders a list item with its marker.
func (r *PDFRenderer) renderListItem(box *layout.Box) {
	// Draw visual decoration
	if box.Style != nil && hasVisualStyle(box) {
		r.drawBoxDecoration(box)
	}

	// Draw marker
	if box.ListMarker != "" && box.Style != nil {
		s := box.Style
		fontSize := s.FontSize.ToPoints(12, r.cfg.ContentWidth)
		if fontSize <= 0 {
			fontSize = 12
		}

		markerX := r.toPageX(box.X) - 12*pt2mm
		markerY := r.toPageY(box.Y) + fontSize*pt2mm*0.75

		// For bullet markers, draw a filled circle instead of using font characters
		// (because Unicode bullets aren't available in built-in PDF fonts)
		switch box.ListMarker {
		case "\u2022": // disc (filled circle)
			r.drawBullet(markerX+2*pt2mm, markerY-fontSize*pt2mm*0.25, fontSize*0.25*pt2mm, true, s)
		case "\u25e6": // circle (open)
			r.drawBullet(markerX+2*pt2mm, markerY-fontSize*pt2mm*0.25, fontSize*0.25*pt2mm, false, s)
		case "\u25aa": // square
			r.drawSquareBullet(markerX+1*pt2mm, markerY-fontSize*pt2mm*0.45, fontSize*0.3*pt2mm, s)
		default:
			// Numbered markers or other text markers — render as text
			// toPageY already activated the correct page above via markerY calculation
			fontFamily, fontStyle, _ := r.resolveFont(s)
			r.pdf.SetFont(fontFamily, fontStyle, fontSize)
			r.pdf.SetTextColor(s.Color.R, s.Color.G, s.Color.B)
			r.pdf.Text(markerX, markerY, box.ListMarker)
		}
	}

	r.renderChildren(box.Children)
}

// drawBullet draws a circular bullet marker.
func (r *PDFRenderer) drawBullet(x, y, radius float64, filled bool, s *style.ComputedStyle) {
	r.pdf.SetDrawColor(s.Color.R, s.Color.G, s.Color.B)
	r.pdf.SetFillColor(s.Color.R, s.Color.G, s.Color.B)
	if filled {
		r.pdf.Circle(x, y, radius, "F")
	} else {
		r.pdf.SetLineWidth(0.2)
		r.pdf.Circle(x, y, radius, "D")
	}
}

// drawSquareBullet draws a square bullet marker.
func (r *PDFRenderer) drawSquareBullet(x, y, size float64, s *style.ComputedStyle) {
	r.pdf.SetFillColor(s.Color.R, s.Color.G, s.Color.B)
	r.pdf.Rect(x, y, size, size, "F")
}

// drawBoxDecoration draws background and borders for a box.
// If the box crosses a page boundary, it splits the rendering across pages.
func (r *PDFRenderer) drawBoxDecoration(box *layout.Box) {
	// Border box position in layout coordinates (points)
	bbY := box.Y - box.PaddingTop - box.BorderTop
	bbH := box.BorderBoxHeight()

	// Check if this box crosses a page boundary
	startPageY := r.effectiveY(bbY)
	endPageY := r.effectiveY(bbY + bbH)

	startPage := r.pageIndex(startPageY)
	endPage := r.pageIndex(endPageY)

	if startPage == endPage || bbH <= 0 {
		// Box fits on a single page — render normally
		bx := r.toPageX(box.X - box.PaddingLeft - box.BorderLeft)
		by := r.toPageY(bbY)
		bw := box.BorderBoxWidth() * pt2mm
		bh := bbH * pt2mm

		r.drawBoxRect(box, bx, by, bw, bh)
		return
	}

	// Box crosses page boundaries — render a slice on each page
	bx := r.toPageX(box.X - box.PaddingLeft - box.BorderLeft)
	bw := box.BorderBoxWidth() * pt2mm

	for page := startPage; page <= endPage; page++ {
		// Calculate the Y range of this box that falls on this page
		pageTopY := float64(page) * r.pageContentHeight
		pageBottomY := float64(page+1) * r.pageContentHeight

		// Clamp to box bounds (in effective Y space)
		sliceTop := startPageY
		if sliceTop < pageTopY {
			sliceTop = pageTopY
		}
		sliceBottom := endPageY
		if sliceBottom > pageBottomY {
			sliceBottom = pageBottomY
		}
		sliceHeight := sliceBottom - sliceTop
		if sliceHeight <= 0 {
			continue
		}

		// Convert to page-local mm coordinates
		localY := sliceTop - pageTopY
		by := (r.cfg.MarginTop + localY) * pt2mm
		bh := sliceHeight * pt2mm

		// Switch to the correct page
		if !r.setPage(page + 1) {
			return
		}

		// Draw background
		if box.Style != nil {
			bg := box.Style.BackgroundColor
			if bg.A > 0 {
				r.pdf.SetFillColor(bg.R, bg.G, bg.B)
				r.pdf.Rect(bx, by, bw, bh, "F")
			}
		}

		// Draw borders (only draw top border on first slice, bottom on last)
		if box.Style != nil {
			s := box.Style
			r.pdf.SetDashPattern([]float64{}, 0)

			// Top border (only on first page slice)
			if page == startPage && box.BorderTop > 0 && s.BorderTopStyle != "" && s.BorderTopStyle != "none" {
				r.pdf.SetDrawColor(s.BorderTopColor.R, s.BorderTopColor.G, s.BorderTopColor.B)
				r.pdf.SetLineWidth(box.BorderTop * pt2mm)
				r.setDash(s.BorderTopStyle, box.BorderTop*pt2mm)
				r.pdf.Line(bx, by, bx+bw, by)
			}

			// Bottom border (only on last page slice)
			if page == endPage && box.BorderBottom > 0 && s.BorderBottomStyle != "" && s.BorderBottomStyle != "none" {
				r.pdf.SetDrawColor(s.BorderBottomColor.R, s.BorderBottomColor.G, s.BorderBottomColor.B)
				r.pdf.SetLineWidth(box.BorderBottom * pt2mm)
				r.setDash(s.BorderBottomStyle, box.BorderBottom*pt2mm)
				r.pdf.Line(bx, by+bh, bx+bw, by+bh)
			}

			// Left border (always)
			if box.BorderLeft > 0 && s.BorderLeftStyle != "" && s.BorderLeftStyle != "none" {
				r.pdf.SetDrawColor(s.BorderLeftColor.R, s.BorderLeftColor.G, s.BorderLeftColor.B)
				r.pdf.SetLineWidth(box.BorderLeft * pt2mm)
				r.setDash(s.BorderLeftStyle, box.BorderLeft*pt2mm)
				r.pdf.Line(bx, by, bx, by+bh)
			}

			// Right border (always)
			if box.BorderRight > 0 && s.BorderRightStyle != "" && s.BorderRightStyle != "none" {
				r.pdf.SetDrawColor(s.BorderRightColor.R, s.BorderRightColor.G, s.BorderRightColor.B)
				r.pdf.SetLineWidth(box.BorderRight * pt2mm)
				r.setDash(s.BorderRightStyle, box.BorderRight*pt2mm)
				r.pdf.Line(bx+bw, by, bx+bw, by+bh)
			}

			r.pdf.SetDashPattern([]float64{}, 0)
		}
	}
}

// drawBoxRect draws a box decoration that fits on a single page (no split needed).
func (r *PDFRenderer) drawBoxRect(box *layout.Box, bx, by, bw, bh float64) {
	// Background
	if box.Style != nil {
		bg := box.Style.BackgroundColor
		if bg.A > 0 {
			r.pdf.SetFillColor(bg.R, bg.G, bg.B)
			r.pdf.Rect(bx, by, bw, bh, "F")
		}
	}

	// Borders
	r.drawBorders(box, bx, by, bw, bh)
}

// prepareBreakOffsets precomputes the data used by effectiveY.
func (r *PDFRenderer) prepareBreakOffsets() {
	n := len(r.pageBreakOffsets)
	r.breakPrefixMax = make([]float64, n)
	r.breakCumOffset = make([]float64, n)
	cumulative, max := 0.0, math.Inf(-1)
	for i, breakY := range r.pageBreakOffsets {
		if breakY > max {
			max = breakY
		}
		r.breakPrefixMax[i] = max
		posOnPage := (breakY + cumulative) - float64(int((breakY+cumulative)/r.pageContentHeight))*r.pageContentHeight
		cumulative += r.pageContentHeight - posOnPage
		r.breakCumOffset[i] = cumulative
	}
}

// effectiveY converts a layout Y to the effective Y (accounting for page breaks)
// without side effects (doesn't add pages).
//
// Breaks are processed in document order up to the first one at or below y;
// the prefix maximum finds that break with a binary search.
func (r *PDFRenderer) effectiveY(y float64) float64 {
	// Number of leading breaks with breakY < y.
	n := sort.Search(len(r.breakPrefixMax), func(i int) bool { return r.breakPrefixMax[i] >= y })
	if n == 0 {
		return y
	}
	return y + r.breakCumOffset[n-1]
}

// drawBorders draws borders on a box.
func (r *PDFRenderer) drawBorders(box *layout.Box, x, y, w, h float64) {
	if box.Style == nil {
		return
	}
	s := box.Style

	r.pdf.SetDashPattern([]float64{}, 0) // reset

	// Top
	if box.BorderTop > 0 && s.BorderTopStyle != "" && s.BorderTopStyle != "none" {
		r.pdf.SetDrawColor(s.BorderTopColor.R, s.BorderTopColor.G, s.BorderTopColor.B)
		r.pdf.SetLineWidth(box.BorderTop * pt2mm)
		r.setDash(s.BorderTopStyle, box.BorderTop*pt2mm)
		r.pdf.Line(x, y, x+w, y)
	}

	// Bottom
	if box.BorderBottom > 0 && s.BorderBottomStyle != "" && s.BorderBottomStyle != "none" {
		r.pdf.SetDrawColor(s.BorderBottomColor.R, s.BorderBottomColor.G, s.BorderBottomColor.B)
		r.pdf.SetLineWidth(box.BorderBottom * pt2mm)
		r.setDash(s.BorderBottomStyle, box.BorderBottom*pt2mm)
		r.pdf.Line(x, y+h, x+w, y+h)
	}

	// Left
	if box.BorderLeft > 0 && s.BorderLeftStyle != "" && s.BorderLeftStyle != "none" {
		r.pdf.SetDrawColor(s.BorderLeftColor.R, s.BorderLeftColor.G, s.BorderLeftColor.B)
		r.pdf.SetLineWidth(box.BorderLeft * pt2mm)
		r.setDash(s.BorderLeftStyle, box.BorderLeft*pt2mm)
		r.pdf.Line(x, y, x, y+h)
	}

	// Right
	if box.BorderRight > 0 && s.BorderRightStyle != "" && s.BorderRightStyle != "none" {
		r.pdf.SetDrawColor(s.BorderRightColor.R, s.BorderRightColor.G, s.BorderRightColor.B)
		r.pdf.SetLineWidth(box.BorderRight * pt2mm)
		r.setDash(s.BorderRightStyle, box.BorderRight*pt2mm)
		r.pdf.Line(x+w, y, x+w, y+h)
	}

	r.pdf.SetDashPattern([]float64{}, 0) // reset after
}

func (r *PDFRenderer) setDash(borderStyle string, lineWidth float64) {
	switch borderStyle {
	case "dashed":
		d := lineWidth * 3
		if d < 1 {
			d = 1
		}
		r.pdf.SetDashPattern([]float64{d, d}, 0)
	case "dotted":
		d := lineWidth
		if d < 0.3 {
			d = 0.3
		}
		r.pdf.SetDashPattern([]float64{d, d * 2}, 0)
	default:
		r.pdf.SetDashPattern([]float64{}, 0)
	}
}

// hasVisualStyle checks if a box has visible background or borders.
func hasVisualStyle(box *layout.Box) bool {
	if box.Style == nil {
		return false
	}
	s := box.Style
	if s.BackgroundColor.A > 0 {
		return true
	}
	if box.BorderTop > 0 && s.BorderTopStyle != "" && s.BorderTopStyle != "none" {
		return true
	}
	if box.BorderBottom > 0 && s.BorderBottomStyle != "" && s.BorderBottomStyle != "none" {
		return true
	}
	if box.BorderLeft > 0 && s.BorderLeftStyle != "" && s.BorderLeftStyle != "none" {
		return true
	}
	if box.BorderRight > 0 && s.BorderRightStyle != "" && s.BorderRightStyle != "none" {
		return true
	}
	return false
}
