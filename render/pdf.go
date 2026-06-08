// Package render handles PDF output from the layout tree.
package render

import (
	"bytes"
	"fmt"
	"io"

	"codeberg.org/go-pdf/fpdf"
	"github.com/zlfzx/htmlpdf/font"
	"github.com/zlfzx/htmlpdf/layout"
	"github.com/zlfzx/htmlpdf/style"
	"github.com/zlfzx/htmlpdf/svg"
)

// pt2mm converts points to millimeters.
const pt2mm = 0.352778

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
	pageBreakOffsets []float64 // sorted list of layout-Y positions where page breaks occur
	// Cached Unicode translator for built-in fonts (cp1252)
	unicodeTranslator func(string) string
}

// NewPDFRenderer creates a new PDF renderer with the given config.
func NewPDFRenderer(cfg Config) *PDFRenderer {
	return &PDFRenderer{
		cfg:               cfg,
		pageContentHeight: cfg.ContentHeight,
	}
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

	// Register custom fonts
	if r.cfg.FontManager != nil {
		for _, fontDef := range r.cfg.FontManager.AllCustomFonts() {
			r.pdf.AddUTF8Font(fontDef.Family, fontDef.Style, fontDef.Path)
		}
	}

	// Pre-scan the layout tree to collect page break positions
	r.pageBreakOffsets = nil
	r.collectPageBreaks(root)

	// Calculate total number of pages needed and pre-create them all.
	// This allows random-access page rendering (needed for split table cells).
	totalEffectiveHeight := r.effectiveY(root.Height)
	totalPages := r.pageIndex(totalEffectiveHeight) + 1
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
	return r.pdf.Output(w)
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
	idx := int((effectiveY + epsilon) / r.pageContentHeight)
	if idx < 0 {
		return 0
	}
	return idx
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
	targetPage := pageIdx + 1
	if targetPage > r.pageNum {
		for r.pageNum < targetPage {
			r.pdf.AddPage()
			r.pageNum++
		}
	}
	r.pdf.SetPage(targetPage)

	return (r.cfg.MarginTop + localY) * pt2mm
}

// renderBox recursively renders a box.
func (r *PDFRenderer) renderBox(box *layout.Box) {
	if box == nil {
		return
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
		// Render children
		for _, child := range box.Children {
			r.renderBox(child)
		}
	}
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
	fontFamily := font.MapFontFamily(s.FontFamily)
	fontStyle := ""
	if s.FontWeight >= 700 {
		fontStyle += "B"
	}
	if s.FontStyle == "italic" {
		fontStyle += "I"
	}
	if s.TextDecoration == "underline" {
		fontStyle += "U"
	}

	isCustom := r.cfg.FontManager != nil && r.cfg.FontManager.IsCustomFont(s.FontFamily)
	if isCustom {
		fontFamily = s.FontFamily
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

// renderImage renders an image.
func (r *PDFRenderer) renderImage(box *layout.Box) {
	if box.ImageData == nil || len(box.ImageData.Data) == 0 {
		return
	}

	x := r.toPageX(box.X)
	y := r.toPageY(box.Y)
	w := box.Width * pt2mm
	h := box.Height * pt2mm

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

	if info == nil || r.pdf.Err() {
		// Image registration failed — skip this image silently
		if r.pdf.Err() {
			r.pdf.ClearError()
		}
		return
	}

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

	svgData, err := svg.Parse(box.SVGContent)
	if err != nil {
		return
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
			fontFamily := font.MapFontFamily(s.FontFamily)
			r.pdf.SetFont(fontFamily, "", fontSize)
			r.pdf.SetTextColor(s.Color.R, s.Color.G, s.Color.B)
			r.pdf.Text(markerX, markerY, box.ListMarker)
		}
	}

	// Render children
	for _, child := range box.Children {
		r.renderBox(child)
	}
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
		targetPage := page + 1
		if targetPage > r.pageNum {
			for r.pageNum < targetPage {
				r.pdf.AddPage()
				r.pageNum++
			}
		}
		r.pdf.SetPage(targetPage)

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

// effectiveY converts a layout Y to the effective Y (accounting for page breaks)
// without side effects (doesn't add pages).
func (r *PDFRenderer) effectiveY(y float64) float64 {
	cumulativeOffset := 0.0
	for _, breakY := range r.pageBreakOffsets {
		if y <= breakY {
			break
		}
		posOnPage := (breakY + cumulativeOffset) - float64(int((breakY+cumulativeOffset)/r.pageContentHeight))*r.pageContentHeight
		padding := r.pageContentHeight - posOnPage
		cumulativeOffset += padding
	}
	return y + cumulativeOffset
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
