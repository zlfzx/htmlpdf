// Package layout performs CSS box model layout on a styled tree.
package layout

import (
	"github.com/zlfzx/htmlpdf/font"
	"github.com/zlfzx/htmlpdf/image"
	"github.com/zlfzx/htmlpdf/style"
)

// Config holds layout configuration.
type Config struct {
	ContainerWidth  float64       // available content width in points
	ContainerHeight float64       // available content height in points
	FontManager     *font.Manager // font manager for text measurement
	ImageLoader     *image.Loader // image loader
}

// BoxType indicates the layout type of a box.
type BoxType int

const (
	BlockBox BoxType = iota
	InlineBox
	TextBox
	TableBox
	TableRowBox
	TableCellBox
	ListItemBox
	ImageBox
	LineBreakBox
	HRBox
	SVGBox
)

// Box represents a laid-out rectangular area in the document.
// All positions (X, Y) are ABSOLUTE from the page origin (0, 0).
type Box struct {
	// Type of box
	Type BoxType

	// Absolute position of the content area origin (in points)
	X      float64
	Y      float64
	Width  float64
	Height float64

	// Box model dimensions
	MarginTop     float64
	MarginRight   float64
	MarginBottom  float64
	MarginLeft    float64
	PaddingTop    float64
	PaddingRight  float64
	PaddingBottom float64
	PaddingLeft   float64
	BorderTop     float64
	BorderRight   float64
	BorderBottom  float64
	BorderLeft    float64

	// Content
	Text       string           // for text boxes
	ImageData  *image.ImageData // for image boxes
	ListMarker string           // for list items (e.g., "•", "1.", "2.")
	SVGContent string           // raw SVG content for SVG boxes
	Children   []*Box

	// Style reference
	Style *style.ComputedStyle

	// Page break
	PageBreakBefore bool
	PageBreakAfter  bool

	// TextAlign for line boxes
	TextAlign string
}

// TotalHeight returns total height including margins, borders, and padding.
func (b *Box) TotalHeight() float64 {
	return b.MarginTop + b.BorderTop + b.PaddingTop +
		b.Height +
		b.PaddingBottom + b.BorderBottom + b.MarginBottom
}

// TotalWidth returns total width including margins, borders, and padding.
func (b *Box) TotalWidth() float64 {
	return b.MarginLeft + b.BorderLeft + b.PaddingLeft +
		b.Width +
		b.PaddingRight + b.BorderRight + b.MarginRight
}

// BorderBoxX returns the x position of the border box (absolute).
func (b *Box) BorderBoxX() float64 {
	return b.X - b.PaddingLeft - b.BorderLeft
}

// BorderBoxY returns the y position of the border box (absolute).
func (b *Box) BorderBoxY() float64 {
	return b.Y - b.PaddingTop - b.BorderTop
}

// BorderBoxWidth returns the width of the border box.
func (b *Box) BorderBoxWidth() float64 {
	return b.BorderLeft + b.PaddingLeft + b.Width + b.PaddingRight + b.BorderRight
}

// BorderBoxHeight returns the height of the border box.
func (b *Box) BorderBoxHeight() float64 {
	return b.BorderTop + b.PaddingTop + b.Height + b.PaddingBottom + b.BorderBottom
}

// MarginBoxX returns the x of the margin box.
func (b *Box) MarginBoxX() float64 {
	return b.X - b.PaddingLeft - b.BorderLeft - b.MarginLeft
}

// MarginBoxY returns the y of the margin box.
func (b *Box) MarginBoxY() float64 {
	return b.Y - b.PaddingTop - b.BorderTop - b.MarginTop
}
