package style

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/zlfzx/htmlpdf/parser"
)

// Config holds configuration for style computation.
type Config struct {
	DefaultFontFamily string
	DefaultFontSize   float64 // in points
}

// StyledNode represents a node with computed styles.
type StyledNode struct {
	Element  *parser.Element
	Style    ComputedStyle
	Children []*StyledNode
	Text     string // for text nodes
	IsText   bool
}

// ComputeStyles walks the document tree and computes styles for all elements.
//
// The returned tree is rooted at <body>. The <html> element's style is
// computed too and inherited by <body>; its font size is the reference for
// rem units.
func ComputeStyles(doc *parser.Document, sheets []parser.Stylesheet, cfg Config) *StyledNode {
	c := &cascade{sheets: sheets, cfg: cfg, rootFontPt: initialFontSize(cfg)}
	body := parser.FindBody(doc)

	var parentStyle *ComputedStyle
	if root := doc.Root; root != nil && root != body && root.Tag == "html" {
		rootStyle := c.resolveStyle(root, nil)
		c.rootFontPt = rootStyle.FontSize.Number
		parentStyle = &rootStyle
	}
	return c.computeNodeStyle(body, parentStyle)
}

// cascade holds the per-document state for style computation.
type cascade struct {
	sheets     []parser.Stylesheet
	cfg        Config
	rootFontPt float64 // computed font size of <html>, for rem
}

func initialFontSize(cfg Config) float64 {
	if cfg.DefaultFontSize > 0 {
		return cfg.DefaultFontSize
	}
	return 12
}

func (c *cascade) computeNodeStyle(el *parser.Element, parentStyle *ComputedStyle) *StyledNode {
	computed := c.resolveStyle(el, parentStyle)

	node := &StyledNode{
		Element: el,
		Style:   computed,
	}

	for _, child := range el.Children {
		switch child.Type {
		case parser.ElementNode:
			childNode := c.computeNodeStyle(child.Element, &computed)
			if childNode.Style.Display != "none" {
				node.Children = append(node.Children, childNode)
			}
		case parser.TextNode:
			node.Children = append(node.Children, &StyledNode{
				Text:   child.Text,
				IsText: true,
				Style:  computed, // text inherits parent style
			})
		}
	}

	return node
}

// resolveStyle computes the final style for an element. Declarations are
// applied in CSS cascade order (CSS 2.1 §6.4.1), lowest priority first:
//
//  1. defaults, inherited properties and user-agent rules for the element
//  2. HTML presentational attributes (bgcolor, width, ...)
//  3. normal author declarations, by specificity then source order
//  4. normal declarations in the style attribute
//  5. !important author declarations, by specificity then source order
//  6. !important declarations in the style attribute
//
// Font sizes are then resolved to absolute points (em and % against the
// parent, rem against <html>), and other rem lengths are converted to points.
func (c *cascade) resolveStyle(el *parser.Element, parentStyle *ComputedStyle) ComputedStyle {
	s := DefaultStyle()
	if c.cfg.DefaultFontFamily != "" {
		s.FontFamily = c.cfg.DefaultFontFamily
	}
	parentFontPt := initialFontSize(c.cfg)
	s.FontSize = Value{Number: parentFontPt, Unit: "pt"}

	if parentStyle != nil {
		inheritProperties(&s, parentStyle)
		parentFontPt = parentStyle.FontSize.Number
	}

	applyUADefaults(&s, el)

	if pres := el.PresentationalStyle(); pres != "" {
		for _, decl := range parser.ParseInlineStyle(pres) {
			applyDeclaration(&s, decl)
		}
	}

	var normal, important []matchedDecl
	order := 0
	for _, sheet := range c.sheets {
		for _, rule := range sheet.Rules {
			for _, sel := range rule.Selectors {
				if !MatchSelector(el, sel) {
					continue
				}
				for _, decl := range rule.Declarations {
					m := matchedDecl{decl: decl, specificity: sel.Specificity, order: order}
					order++
					if decl.Important {
						important = append(important, m)
					} else {
						normal = append(normal, m)
					}
				}
			}
		}
	}
	sortDeclarations(normal)
	sortDeclarations(important)

	var inlineNormal, inlineImportant []parser.Declaration
	if attr := el.StyleAttribute(); attr != "" {
		for _, decl := range parser.ParseInlineStyle(attr) {
			if decl.Important {
				inlineImportant = append(inlineImportant, decl)
			} else {
				inlineNormal = append(inlineNormal, decl)
			}
		}
	}

	for _, m := range normal {
		applyDeclaration(&s, m.decl)
	}
	for _, decl := range inlineNormal {
		applyDeclaration(&s, decl)
	}
	for _, m := range important {
		applyDeclaration(&s, m.decl)
	}
	for _, decl := range inlineImportant {
		applyDeclaration(&s, decl)
	}

	rootPt := c.rootFontPt
	if el.Tag == "html" {
		rootPt = initialFontSize(c.cfg) // rem on the root refers to the initial value
	}
	s.FontSize = Value{Number: computeFontSize(s.FontSize, parentFontPt, rootPt), Unit: "pt"}
	resolveRem(&s, rootPt)
	return s
}

// computeFontSize resolves a font-size value to points. Relative units use
// the parent's font size; invalid or non-positive values keep the parent's.
func computeFontSize(v Value, parentPt, rootPt float64) float64 {
	var pt float64
	switch v.Unit {
	case "em":
		pt = v.Number * parentPt
	case "%":
		pt = v.Number / 100 * parentPt
	case "rem":
		pt = v.Number * rootPt
	case "ex":
		pt = v.Number * parentPt / 2
	case "larger":
		pt = parentPt * 1.2
	case "smaller":
		pt = parentPt / 1.2
	case "pt", "px", "cm", "mm", "in":
		pt = v.ToPoints(parentPt, parentPt)
	default:
		// inherit, initial, unknown keywords or units
		return parentPt
	}
	if pt <= 0 || math.IsNaN(pt) || math.IsInf(pt, 0) {
		return parentPt
	}
	return pt
}

// resolveRem converts rem lengths to points.
func resolveRem(s *ComputedStyle, rootPt float64) {
	for _, v := range []*Value{
		&s.Width, &s.Height,
		&s.MarginTop, &s.MarginRight, &s.MarginBottom, &s.MarginLeft,
		&s.PaddingTop, &s.PaddingRight, &s.PaddingBottom, &s.PaddingLeft,
		&s.BorderTopWidth, &s.BorderRightWidth, &s.BorderBottomWidth, &s.BorderLeftWidth,
		&s.Top, &s.Right, &s.Bottom, &s.Left,
		&s.LineHeight, &s.BorderSpacing,
	} {
		if v.Unit == "rem" {
			*v = Value{Number: v.Number * rootPt, Unit: "pt"}
		}
	}
}

// matchedDecl holds a declaration with its matching context for sorting.
type matchedDecl struct {
	decl        parser.Declaration
	specificity [3]int
	order       int
}

// sortDeclarations sorts by specificity (ascending), then source order, so
// that applying them in sequence lets the winning declaration come last.
func sortDeclarations(decls []matchedDecl) {
	sort.Slice(decls, func(i, j int) bool {
		if cmp := CompareSpecificity(decls[i].specificity, decls[j].specificity); cmp != 0 {
			return cmp < 0
		}
		return decls[i].order < decls[j].order
	})
}

// inheritProperties copies inheritable CSS properties from parent to child.
func inheritProperties(child, parent *ComputedStyle) {
	// Font properties (inherited)
	child.FontFamily = parent.FontFamily
	child.FontSize = parent.FontSize
	child.FontWeight = parent.FontWeight
	child.FontStyle = parent.FontStyle
	child.LineHeight = parent.LineHeight

	// Text properties (inherited)
	child.TextAlign = parent.TextAlign
	child.Color = parent.Color
	child.WhiteSpace = parent.WhiteSpace
	child.ListStyleType = parent.ListStyleType
	child.TextDecoration = parent.TextDecoration
}

// applyUADefaults applies user-agent default styles for specific HTML elements.
// These override inherited values but can be overridden by author CSS.
func applyUADefaults(s *ComputedStyle, el *parser.Element) {
	switch el.Tag {
	// Block elements
	case "html", "body", "div", "section", "article", "nav", "aside",
		"header", "footer", "main", "figure", "figcaption", "details":
		s.Display = "block"

	case "p", "blockquote", "address":
		s.Display = "block"
		s.MarginTop = Value{Number: 1, Unit: "em"}
		s.MarginBottom = Value{Number: 1, Unit: "em"}

	case "h1":
		s.Display = "block"
		s.FontSize = Value{Number: 2, Unit: "em"}
		s.FontWeight = 700
		s.MarginTop = Value{Number: 0.67, Unit: "em"}
		s.MarginBottom = Value{Number: 0.67, Unit: "em"}

	case "h2":
		s.Display = "block"
		s.FontSize = Value{Number: 1.5, Unit: "em"}
		s.FontWeight = 700
		s.MarginTop = Value{Number: 0.83, Unit: "em"}
		s.MarginBottom = Value{Number: 0.83, Unit: "em"}

	case "h3":
		s.Display = "block"
		s.FontSize = Value{Number: 1.17, Unit: "em"}
		s.FontWeight = 700
		s.MarginTop = Value{Number: 1, Unit: "em"}
		s.MarginBottom = Value{Number: 1, Unit: "em"}

	case "h4":
		s.Display = "block"
		s.FontWeight = 700
		s.MarginTop = Value{Number: 1.33, Unit: "em"}
		s.MarginBottom = Value{Number: 1.33, Unit: "em"}

	case "h5":
		s.Display = "block"
		s.FontSize = Value{Number: 0.83, Unit: "em"}
		s.FontWeight = 700
		s.MarginTop = Value{Number: 1.67, Unit: "em"}
		s.MarginBottom = Value{Number: 1.67, Unit: "em"}

	case "h6":
		s.Display = "block"
		s.FontSize = Value{Number: 0.67, Unit: "em"}
		s.FontWeight = 700
		s.MarginTop = Value{Number: 2.33, Unit: "em"}
		s.MarginBottom = Value{Number: 2.33, Unit: "em"}

	case "ul", "ol":
		s.Display = "block"
		s.MarginTop = Value{Number: 1, Unit: "em"}
		s.MarginBottom = Value{Number: 1, Unit: "em"}
		s.PaddingLeft = Value{Number: 40, Unit: "px"}

	case "li":
		s.Display = "list-item"
		s.ListStyleType = "disc"
		if el.Parent != nil && el.Parent.Tag == "ol" {
			s.ListStyleType = "decimal"
		}

	case "table":
		s.Display = "table"

	case "tr":
		s.Display = "table-row"

	case "td", "th":
		s.Display = "table-cell"
		s.PaddingTop = Value{Number: 1, Unit: "px"}
		s.PaddingRight = Value{Number: 1, Unit: "px"}
		s.PaddingBottom = Value{Number: 1, Unit: "px"}
		s.PaddingLeft = Value{Number: 1, Unit: "px"}
		if el.Tag == "th" {
			s.FontWeight = 700
			s.TextAlign = "center"
		}

	case "thead", "tbody", "tfoot":
		s.Display = "table-row-group"

	// Inline styling elements — these MUST override inherited values
	case "strong", "b":
		s.FontWeight = 700

	case "em", "i":
		s.FontStyle = "italic"

	case "u":
		s.TextDecoration = "underline"

	case "s", "strike", "del":
		s.TextDecoration = "line-through"

	case "a":
		s.Color = Color{R: 0, G: 0, B: 238, A: 255}
		s.TextDecoration = "underline"

	case "pre", "code":
		s.FontFamily = "Courier"
		s.WhiteSpace = "pre"
		if el.Tag == "pre" {
			s.Display = "block"
			s.MarginTop = Value{Number: 1, Unit: "em"}
			s.MarginBottom = Value{Number: 1, Unit: "em"}
		}

	case "hr":
		s.Display = "block"
		s.MarginTop = Value{Number: 0.5, Unit: "em"}
		s.MarginBottom = Value{Number: 0.5, Unit: "em"}
		s.BorderTopWidth = Value{Number: 1, Unit: "px"}
		s.BorderTopStyle = "solid"
		s.BorderTopColor = Color{R: 128, G: 128, B: 128, A: 255}

	case "br":
		s.Display = "block"

	case "img":
		s.Display = "inline-block"

	case "svg":
		s.Display = "block"
	}
}

// applyDeclaration applies a single CSS declaration to a computed style.
func applyDeclaration(s *ComputedStyle, decl parser.Declaration) {
	prop := strings.ToLower(decl.Property)
	val := decl.Value

	switch prop {
	case "display":
		s.Display = val
	case "width":
		s.Width = ParseValue(val)
	case "height":
		s.Height = ParseValue(val)

	// Margins
	case "margin":
		parts := splitValues(val)
		applyBoxShorthand(parts,
			func(v Value) { s.MarginTop = v },
			func(v Value) { s.MarginRight = v },
			func(v Value) { s.MarginBottom = v },
			func(v Value) { s.MarginLeft = v },
		)
	case "margin-top":
		s.MarginTop = ParseValue(val)
	case "margin-right":
		s.MarginRight = ParseValue(val)
	case "margin-bottom":
		s.MarginBottom = ParseValue(val)
	case "margin-left":
		s.MarginLeft = ParseValue(val)

	// Padding
	case "padding":
		parts := splitValues(val)
		applyBoxShorthand(parts,
			func(v Value) { s.PaddingTop = v },
			func(v Value) { s.PaddingRight = v },
			func(v Value) { s.PaddingBottom = v },
			func(v Value) { s.PaddingLeft = v },
		)
	case "padding-top":
		s.PaddingTop = ParseValue(val)
	case "padding-right":
		s.PaddingRight = ParseValue(val)
	case "padding-bottom":
		s.PaddingBottom = ParseValue(val)
	case "padding-left":
		s.PaddingLeft = ParseValue(val)

	// Border width
	case "border-width":
		v := ParseValue(val)
		s.BorderTopWidth = v
		s.BorderRightWidth = v
		s.BorderBottomWidth = v
		s.BorderLeftWidth = v
	case "border-top-width":
		s.BorderTopWidth = ParseValue(val)
	case "border-right-width":
		s.BorderRightWidth = ParseValue(val)
	case "border-bottom-width":
		s.BorderBottomWidth = ParseValue(val)
	case "border-left-width":
		s.BorderLeftWidth = ParseValue(val)

	// Border style
	case "border-style":
		s.BorderTopStyle = val
		s.BorderRightStyle = val
		s.BorderBottomStyle = val
		s.BorderLeftStyle = val
	case "border-top-style":
		s.BorderTopStyle = val
	case "border-right-style":
		s.BorderRightStyle = val
	case "border-bottom-style":
		s.BorderBottomStyle = val
	case "border-left-style":
		s.BorderLeftStyle = val

	// Border color
	case "border-color":
		if c, ok := parseColorValue(val); ok {
			s.BorderTopColor = c
			s.BorderRightColor = c
			s.BorderBottomColor = c
			s.BorderLeftColor = c
		}
	case "border-top-color":
		setColor(&s.BorderTopColor, val)
	case "border-right-color":
		setColor(&s.BorderRightColor, val)
	case "border-bottom-color":
		setColor(&s.BorderBottomColor, val)
	case "border-left-color":
		setColor(&s.BorderLeftColor, val)

	// Border shorthand
	case "border":
		parseBorderShorthand(s, val)
	case "border-top":
		parseBorderSide(val, &s.BorderTopWidth, &s.BorderTopStyle, &s.BorderTopColor)
	case "border-right":
		parseBorderSide(val, &s.BorderRightWidth, &s.BorderRightStyle, &s.BorderRightColor)
	case "border-bottom":
		parseBorderSide(val, &s.BorderBottomWidth, &s.BorderBottomStyle, &s.BorderBottomColor)
	case "border-left":
		parseBorderSide(val, &s.BorderLeftWidth, &s.BorderLeftStyle, &s.BorderLeftColor)

	// Typography
	case "font-family":
		s.FontFamily = cleanFontFamily(val)
	case "font-size":
		s.FontSize = parseFontSize(val)
	case "font-weight":
		s.FontWeight = ParseFontWeight(val)
	case "font-style":
		s.FontStyle = val
	case "line-height":
		s.LineHeight = ParseLineHeight(val)
	case "text-align":
		s.TextAlign = val
	case "text-decoration":
		s.TextDecoration = val
	case "vertical-align":
		s.VerticalAlign = val

	// Colors
	case "color":
		setColor(&s.Color, val)
	case "background-color":
		setColor(&s.BackgroundColor, val)
	case "background":
		s.BackgroundColor = parseBackgroundColor(val)

	// Positioning
	case "position":
		s.Position = val
	case "top":
		s.Top = ParseValue(val)
	case "right":
		s.Right = ParseValue(val)
	case "bottom":
		s.Bottom = ParseValue(val)
	case "left":
		s.Left = ParseValue(val)
	case "float":
		s.Float = val
	case "clear":
		s.Clear = val

	// List
	case "list-style-type":
		s.ListStyleType = val
	case "list-style":
		s.ListStyleType = val // simplified

	// Table
	case "border-collapse":
		s.BorderCollapse = val
	case "border-spacing":
		s.BorderSpacing = ParseValue(val)

	// Other
	case "overflow":
		s.Overflow = val
	case "white-space":
		s.WhiteSpace = val
	case "opacity":
		if f, err := parseFloat(val); err == nil {
			s.Opacity = f
		}
	case "page-break-before":
		s.PageBreakBefore = val
	case "page-break-after":
		s.PageBreakAfter = val
	case "page-break-inside":
		s.PageBreakInside = val
	}
}

func splitValues(val string) []string {
	return strings.Fields(val)
}

func applyBoxShorthand(parts []string, top, right, bottom, left func(Value)) {
	switch len(parts) {
	case 1:
		v := ParseValue(parts[0])
		top(v)
		right(v)
		bottom(v)
		left(v)
	case 2:
		v := ParseValue(parts[0])
		h := ParseValue(parts[1])
		top(v)
		right(h)
		bottom(v)
		left(h)
	case 3:
		t := ParseValue(parts[0])
		h := ParseValue(parts[1])
		b := ParseValue(parts[2])
		top(t)
		right(h)
		bottom(b)
		left(h)
	case 4:
		top(ParseValue(parts[0]))
		right(ParseValue(parts[1]))
		bottom(ParseValue(parts[2]))
		left(ParseValue(parts[3]))
	}
}

func parseBorderShorthand(s *ComputedStyle, val string) {
	parseBorderSide(val, &s.BorderTopWidth, &s.BorderTopStyle, &s.BorderTopColor)
	s.BorderRightWidth = s.BorderTopWidth
	s.BorderBottomWidth = s.BorderTopWidth
	s.BorderLeftWidth = s.BorderTopWidth
	s.BorderRightStyle = s.BorderTopStyle
	s.BorderBottomStyle = s.BorderTopStyle
	s.BorderLeftStyle = s.BorderTopStyle
	s.BorderRightColor = s.BorderTopColor
	s.BorderBottomColor = s.BorderTopColor
	s.BorderLeftColor = s.BorderTopColor
}

func parseBorderSide(val string, width *Value, bstyle *string, color *Color) {
	parts := parser.SplitTopLevel(val)
	for _, part := range parts {
		if isBorderStyle(part) {
			*bstyle = part
		} else if isBorderWidth(part) {
			*width = ParseValue(part)
		} else if c, ok := parseColorValue(part); ok {
			*color = c
		} else if strings.EqualFold(part, "currentcolor") {
			// Not tracked separately; keep the existing border color.
		} else {
			// Try as width (numbers with units)
			*width = ParseValue(part)
		}
	}
}

// isBorderWidth returns true if the value looks like a border width.
func isBorderWidth(s string) bool {
	if s == "thin" || s == "medium" || s == "thick" {
		return true
	}
	// Check if it starts with a digit or has a unit suffix
	if len(s) > 0 && (s[0] >= '0' && s[0] <= '9') {
		return true
	}
	return false
}

func isBorderStyle(s string) bool {
	switch s {
	case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

// cleanFontFamily strips quotes and normalizes the comma-separated family
// list. The full fallback list is kept (e.g. "Roboto, sans-serif") so the
// font manager can pick the first family that is actually available.
func cleanFontFamily(val string) string {
	val = strings.ReplaceAll(val, "'", "")
	val = strings.ReplaceAll(val, "\"", "")
	var families []string
	for _, part := range strings.Split(val, ",") {
		if part = strings.TrimSpace(part); part != "" {
			families = append(families, part)
		}
	}
	return strings.Join(families, ", ")
}

// parseColorValue parses a CSS color into a Color.
func parseColorValue(val string) (Color, bool) {
	r, g, b, a, ok := parser.ParseColorOK(val)
	return Color{R: r, G: g, B: b, A: a}, ok
}

// setColor assigns a parsed color to dst. Invalid values are ignored,
// matching CSS behavior where an invalid declaration is dropped.
func setColor(dst *Color, val string) {
	if c, ok := parseColorValue(val); ok {
		*dst = c
	}
}

// parseBackgroundColor extracts the color component of a "background"
// shorthand. Per CSS, components that are omitted are reset to their
// initial value, so a shorthand without a color yields transparent.
func parseBackgroundColor(val string) Color {
	for _, part := range parser.SplitTopLevel(val) {
		if c, ok := parseColorValue(part); ok {
			return c
		}
	}
	return Color{R: 255, G: 255, B: 255, A: 0}
}

func parseFontSize(val string) Value {
	switch strings.ToLower(val) {
	case "xx-small":
		return Value{Number: 7, Unit: "pt"}
	case "x-small":
		return Value{Number: 8, Unit: "pt"}
	case "small":
		return Value{Number: 10, Unit: "pt"}
	case "medium":
		return Value{Number: 12, Unit: "pt"}
	case "large":
		return Value{Number: 14, Unit: "pt"}
	case "x-large":
		return Value{Number: 18, Unit: "pt"}
	case "xx-large":
		return Value{Number: 24, Unit: "pt"}
	default:
		return ParseValue(val)
	}
}

func parseFloat(s string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}
