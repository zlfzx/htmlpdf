// Package style handles CSS cascade, inheritance, and computed style resolution.
package style

import (
	"strconv"
	"strings"
)

// ComputedStyle holds the final computed CSS properties for an element.
type ComputedStyle struct {
	// Display
	Display string // block, inline, inline-block, none, table, table-row, table-cell, flex

	// Box model
	Width             Value
	Height            Value
	MarginTop         Value
	MarginRight       Value
	MarginBottom      Value
	MarginLeft        Value
	PaddingTop        Value
	PaddingRight      Value
	PaddingBottom     Value
	PaddingLeft       Value
	BorderTopWidth    Value
	BorderRightWidth  Value
	BorderBottomWidth Value
	BorderLeftWidth   Value

	// Border style & color
	BorderTopStyle    string
	BorderRightStyle  string
	BorderBottomStyle string
	BorderLeftStyle   string
	BorderTopColor    Color
	BorderRightColor  Color
	BorderBottomColor Color
	BorderLeftColor   Color

	// Typography
	FontFamily     string
	FontSize       Value
	FontWeight     int
	FontStyle      string // normal, italic
	LineHeight     Value
	TextAlign      string // left, right, center, justify
	TextDecoration string // none, underline, overline, line-through
	VerticalAlign  string

	// Colors
	Color           Color
	BackgroundColor Color

	// Positioning
	Position string // static, relative, absolute, fixed
	Top      Value
	Right    Value
	Bottom   Value
	Left     Value
	Float    string // none, left, right
	Clear    string // none, left, right, both

	// List
	ListStyleType string

	// Table
	BorderCollapse string
	BorderSpacing  Value

	// Overflow
	Overflow string

	// Page break
	PageBreakBefore string
	PageBreakAfter  string
	PageBreakInside string

	// Opacity
	Opacity float64

	// White space handling
	WhiteSpace string
}

// Value represents a CSS value that can be a length, percentage, or keyword.
type Value struct {
	Number float64
	Unit   string // px, pt, em, rem, %, cm, mm, in, auto, none
}

// Color represents an RGBA color.
type Color struct {
	R, G, B, A int
}

// IsZero returns true if the value is zero/unset.
func (v Value) IsZero() bool {
	return v.Number == 0 && v.Unit == ""
}

// IsAuto returns true if the value is "auto".
func (v Value) IsAuto() bool {
	return v.Unit == "auto"
}

// ToPoints converts the value to points (used for PDF rendering).
// baseFontSize is the computed font size of the element (for em/rem units).
// containerSize is used for percentage values.
func (v Value) ToPoints(baseFontSize, containerSize float64) float64 {
	switch v.Unit {
	case "px":
		return v.Number * 0.75 // 1px = 0.75pt at 96dpi
	case "pt":
		return v.Number
	case "em":
		return v.Number * baseFontSize
	case "rem":
		return v.Number * 12 // assume root is 12pt
	case "%":
		return (v.Number / 100) * containerSize
	case "cm":
		return v.Number * 28.3465 // 1cm = 28.3465pt
	case "mm":
		return v.Number * 2.83465 // 1mm = 2.83465pt
	case "in":
		return v.Number * 72 // 1in = 72pt
	case "auto", "none", "":
		return 0
	default:
		return v.Number * 0.75 // default to px
	}
}

// ParseValue parses a CSS value string into a Value.
func ParseValue(s string) Value {
	s = strings.TrimSpace(s)
	if s == "" || s == "auto" {
		return Value{Unit: "auto"}
	}
	if s == "none" || s == "0" {
		return Value{Number: 0, Unit: "px"}
	}

	// Try to parse number + unit
	numStr := ""
	unitStr := ""
	i := 0

	// Handle negative numbers
	if i < len(s) && s[i] == '-' {
		numStr += "-"
		i++
	}

	// Parse digits and decimal point
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.') {
		numStr += string(s[i])
		i++
	}

	// Parse unit
	unitStr = strings.TrimSpace(s[i:])

	if numStr == "" {
		// Could be a keyword
		return Value{Unit: s}
	}

	num, _ := strconv.ParseFloat(numStr, 64)

	if unitStr == "" {
		// Pure number without unit: default to "px" for most properties.
		// For line-height, use ParseLineHeight instead.
		unitStr = "px"
	}

	return Value{Number: num, Unit: strings.ToLower(unitStr)}
}

// ParseLineHeight parses a line-height value where a unitless number means "em" (multiplier).
func ParseLineHeight(s string) Value {
	s = strings.TrimSpace(s)
	if s == "" || s == "auto" || s == "normal" {
		return Value{Number: 1.4, Unit: "em"} // default
	}

	// Check if it's a pure number (no unit) → treat as em multiplier
	numStr := ""
	i := 0
	if i < len(s) && s[i] == '-' {
		numStr += "-"
		i++
	}
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.') {
		numStr += string(s[i])
		i++
	}
	unitStr := strings.TrimSpace(s[i:])

	if numStr != "" && unitStr == "" {
		// Unitless number → multiplier (same as em)
		num, _ := strconv.ParseFloat(numStr, 64)
		return Value{Number: num, Unit: "em"}
	}

	// Otherwise parse normally
	return ParseValue(s)
}

// ParseFontWeight converts a font-weight CSS value to an integer.
func ParseFontWeight(s string) int {
	s = strings.TrimSpace(strings.ToLower(s))
	switch s {
	case "normal":
		return 400
	case "bold":
		return 700
	case "lighter":
		return 300
	case "bolder":
		return 800
	default:
		w, err := strconv.Atoi(s)
		if err != nil {
			return 400
		}
		return w
	}
}

// DefaultStyle returns the default computed style for an element.
func DefaultStyle() ComputedStyle {
	return ComputedStyle{
		Display:         "inline",
		FontFamily:      "Helvetica",
		FontSize:        Value{Number: 12, Unit: "pt"},
		FontWeight:      400,
		FontStyle:       "normal",
		LineHeight:      Value{Number: 1.2, Unit: "em"},
		TextAlign:       "left",
		TextDecoration:  "none",
		Color:           Color{R: 0, G: 0, B: 0, A: 255},
		BackgroundColor: Color{R: 255, G: 255, B: 255, A: 0}, // transparent
		Position:        "static",
		Float:           "none",
		Clear:           "none",
		Overflow:        "visible",
		Opacity:         1.0,
		WhiteSpace:      "normal",
		ListStyleType:   "disc",
		BorderCollapse:  "separate",
		PageBreakBefore: "auto",
		PageBreakAfter:  "auto",
		PageBreakInside: "auto",
		VerticalAlign:   "baseline",
	}
}

// DefaultBlockStyle returns the default style for a block element.
func DefaultBlockStyle() ComputedStyle {
	s := DefaultStyle()
	s.Display = "block"
	return s
}
