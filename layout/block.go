package layout

import (
	"fmt"
	"strings"

	"github.com/zlfzx/htmlpdf/font"
	"github.com/zlfzx/htmlpdf/image"
	"github.com/zlfzx/htmlpdf/style"
)

// layoutContext holds state during the layout process.
type layoutContext struct {
	cfg         Config
	fontManager *font.Manager
	imgLoader   *image.Loader
	// pageBreakYs tracks Y positions where explicit page breaks occur.
	// Used by table layout to correctly compute page-relative positions.
	pageBreakYs []float64
}

// BuildLayoutTree takes a styled tree and produces a layout tree with computed positions.
// All positions in the resulting tree are ABSOLUTE coordinates in points.
func BuildLayoutTree(styledNode *style.StyledNode, cfg Config) *Box {
	ctx := &layoutContext{
		cfg:         cfg,
		fontManager: cfg.FontManager,
		imgLoader:   cfg.ImageLoader,
	}

	root := &Box{
		Type:  BlockBox,
		X:     0,
		Y:     0,
		Width: cfg.ContainerWidth,
		Style: &styledNode.Style,
	}

	// Layout starting at (0, 0) — the renderer will add page margins
	endY := ctx.layoutBlock(root, styledNode, 0, 0, cfg.ContainerWidth)
	root.Height = endY

	return root
}

// measureText measures text width using the font manager.
func (ctx *layoutContext) measureText(text string, s *style.ComputedStyle, containerWidth float64) float64 {
	fontSize := ctx.fontSize(s, containerWidth)

	if ctx.fontManager != nil {
		fs := font.FontStyle{
			Family: s.FontFamily,
			Bold:   s.FontWeight >= 700,
			Italic: s.FontStyle == "italic",
		}
		return ctx.fontManager.MeasureString(text, s.FontFamily, fs, fontSize)
	}

	return float64(len(text)) * font.CharWidth(fontSize, s.FontFamily, s.FontWeight >= 700)
}

// spaceWidth returns the width of a space character.
func (ctx *layoutContext) spaceWidth(s *style.ComputedStyle, containerWidth float64) float64 {
	fontSize := ctx.fontSize(s, containerWidth)

	if ctx.fontManager != nil {
		fs := font.FontStyle{
			Family: s.FontFamily,
			Bold:   s.FontWeight >= 700,
			Italic: s.FontStyle == "italic",
		}
		return ctx.fontManager.SpaceWidth(s.FontFamily, fs, fontSize)
	}

	return font.CharWidth(fontSize, s.FontFamily, s.FontWeight >= 700)
}

func (ctx *layoutContext) fontSize(s *style.ComputedStyle, containerWidth float64) float64 {
	fs := s.FontSize.ToPoints(12, containerWidth)
	if fs <= 0 {
		fs = 12
	}
	return fs
}

// layoutBlock lays out a block-level element.
// startX, startY: the absolute position of the top-left of this block's margin box.
// containerWidth: the available width for this block.
// Returns the Y position after this block (bottom of margin box).
func (ctx *layoutContext) layoutBlock(parent *Box, node *style.StyledNode, startX, startY, containerWidth float64) float64 {
	if node.IsText {
		return startY
	}

	s := &node.Style
	fontSize := ctx.fontSize(s, containerWidth)

	// Compute box model values
	marginTop := s.MarginTop.ToPoints(fontSize, containerWidth)
	marginBottom := s.MarginBottom.ToPoints(fontSize, containerWidth)
	marginLeft := s.MarginLeft.ToPoints(fontSize, containerWidth)
	marginRight := s.MarginRight.ToPoints(fontSize, containerWidth)
	paddingTop := s.PaddingTop.ToPoints(fontSize, containerWidth)
	paddingBottom := s.PaddingBottom.ToPoints(fontSize, containerWidth)
	paddingLeft := s.PaddingLeft.ToPoints(fontSize, containerWidth)
	paddingRight := s.PaddingRight.ToPoints(fontSize, containerWidth)
	borderTop := s.BorderTopWidth.ToPoints(fontSize, containerWidth)
	borderBottom := s.BorderBottomWidth.ToPoints(fontSize, containerWidth)
	borderLeft := s.BorderLeftWidth.ToPoints(fontSize, containerWidth)
	borderRight := s.BorderRightWidth.ToPoints(fontSize, containerWidth)

	// Compute content width
	contentWidth := containerWidth - marginLeft - marginRight - paddingLeft - paddingRight - borderLeft - borderRight
	if !s.Width.IsZero() && !s.Width.IsAuto() {
		contentWidth = s.Width.ToPoints(fontSize, containerWidth)
	}
	if contentWidth < 0 {
		contentWidth = 0
	}

	// Content area X, Y (absolute coordinates)
	contentX := startX + marginLeft + borderLeft + paddingLeft
	contentY := startY + marginTop + borderTop + paddingTop

	box := &Box{
		Type:          getBoxType(s),
		X:             contentX,
		Y:             contentY,
		Width:         contentWidth,
		MarginTop:     marginTop,
		MarginRight:   marginRight,
		MarginBottom:  marginBottom,
		MarginLeft:    marginLeft,
		PaddingTop:    paddingTop,
		PaddingRight:  paddingRight,
		PaddingBottom: paddingBottom,
		PaddingLeft:   paddingLeft,
		BorderTop:     borderTop,
		BorderRight:   borderRight,
		BorderBottom:  borderBottom,
		BorderLeft:    borderLeft,
		Style:         s,
		TextAlign:     s.TextAlign,
	}

	// Page break
	if s.PageBreakBefore == "always" {
		// Jump startY to the next page boundary so layout places content
		// at the correct position. Layout fully handles this — no pageBreakYs
		// entry is needed and PageBreakBefore is NOT set on the box, so the
		// renderer does not add any extra offset on top.
		if ctx.cfg.ContainerHeight > 0 {
			effY := ctx.effectivePageY(startY)
			page := int(effY / ctx.cfg.ContainerHeight)
			posOnPage := effY - float64(page)*ctx.cfg.ContainerHeight
			if posOnPage > 0 {
				// Push startY to the top of the next page in layout coordinates.
				startY += ctx.cfg.ContainerHeight - posOnPage

				// Recompute content position with the new startY
				contentY = startY + marginTop + borderTop + paddingTop
				box.X = startX + marginLeft + borderLeft + paddingLeft
				box.Y = contentY
			}
		}
		// Do NOT set box.PageBreakBefore or append to pageBreakYs.
		// Layout has already jumped startY, so no further adjustments needed.
	}
	if s.PageBreakAfter == "always" {
		box.PageBreakAfter = true
	}

	// Handle special elements
	if node.Element != nil {
		switch node.Element.Tag {
		case "hr":
			box.Type = HRBox
			box.Height = borderTop
			if box.Height <= 0 {
				box.Height = 0.75
			}
			parent.Children = append(parent.Children, box)
			return startY + marginTop + borderTop + paddingTop + box.Height + paddingBottom + borderBottom + marginBottom

		case "img":
			return ctx.layoutImage(parent, node, box, containerWidth, startX, startY)

		case "svg":
			return ctx.layoutSVG(parent, node, box, containerWidth, startX, startY)

		case "br":
			// br is handled inline, not as a block
			return startY
		}
	}

	// Handle table
	if s.Display == "table" {
		return ctx.layoutTable(parent, node, startX, startY, containerWidth, fontSize)
	}

	// Handle list-item marker
	if s.Display == "list-item" {
		box.ListMarker = ctx.getListMarker(node, s)
	}

	// Layout children within this box
	cursorY := contentY // absolute Y cursor for placing children

	// Determine layout context
	hasBlockChildren := false
	hasInlineChildren := false
	for _, child := range node.Children {
		if child.IsText {
			hasInlineChildren = true
		} else if child.Element != nil && child.Element.Tag == "br" {
			hasInlineChildren = true
		} else {
			switch child.Style.Display {
			case "block", "table", "list-item":
				hasBlockChildren = true
			default:
				hasInlineChildren = true
			}
		}
	}

	if hasBlockChildren && hasInlineChildren {
		cursorY = ctx.layoutMixedContent(box, node, contentX, cursorY, contentWidth, fontSize)
	} else if hasBlockChildren {
		cursorY = ctx.layoutBlockChildren(box, node, contentX, cursorY, contentWidth, fontSize)
	} else if hasInlineChildren {
		cursorY = ctx.layoutInlineContent(box, node, contentX, cursorY, contentWidth, fontSize)
	}

	// Compute height
	contentHeight := cursorY - contentY
	if !s.Height.IsZero() && !s.Height.IsAuto() {
		contentHeight = s.Height.ToPoints(fontSize, containerWidth)
	}
	if contentHeight < 0 {
		contentHeight = 0
	}
	box.Height = contentHeight

	parent.Children = append(parent.Children, box)

	// Return the Y after this box (including bottom padding, border, margin)
	return contentY + contentHeight + paddingBottom + borderBottom + marginBottom
}

// layoutImage handles <img> element layout.
func (ctx *layoutContext) layoutImage(parent *Box, node *style.StyledNode, box *Box, containerWidth, startX, startY float64) float64 {
	box.Type = ImageBox
	s := &node.Style
	fontSize := ctx.fontSize(s, containerWidth)

	if ctx.imgLoader != nil && node.Element != nil {
		src := node.Element.Attributes["src"]
		if src != "" {
			imgData, err := ctx.imgLoader.Load(src)
			if err == nil && imgData != nil {
				box.ImageData = imgData

				if !s.Width.IsZero() && !s.Width.IsAuto() {
					box.Width = s.Width.ToPoints(fontSize, containerWidth)
				} else {
					box.Width = imgData.WidthPt
				}

				if !s.Height.IsZero() && !s.Height.IsAuto() {
					box.Height = s.Height.ToPoints(fontSize, containerWidth)
				} else if box.Width > 0 && imgData.WidthPt > 0 {
					box.Height = box.Width * (imgData.HeightPt / imgData.WidthPt)
				} else {
					box.Height = imgData.HeightPt
				}

				if box.Width > containerWidth {
					ratio := containerWidth / box.Width
					box.Width = containerWidth
					box.Height *= ratio
				}
			}
		}
	}

	if box.Width <= 0 {
		box.Width = 75
	}
	if box.Height <= 0 {
		box.Height = 75
	}

	parent.Children = append(parent.Children, box)
	return startY + box.MarginTop + box.BorderTop + box.PaddingTop + box.Height + box.PaddingBottom + box.BorderBottom + box.MarginBottom
}

// layoutSVG handles <svg> element layout.
func (ctx *layoutContext) layoutSVG(parent *Box, node *style.StyledNode, box *Box, containerWidth, startX, startY float64) float64 {
	box.Type = SVGBox
	s := &node.Style
	fontSize := ctx.fontSize(s, containerWidth)

	// Determine SVG dimensions from attributes or CSS
	svgWidth := 300.0 // default
	svgHeight := 150.0

	if node.Element != nil {
		if w := node.Element.Attributes["width"]; w != "" {
			svgWidth = parseAttrNumber(w)
		}
		if h := node.Element.Attributes["height"]; h != "" {
			svgHeight = parseAttrNumber(h)
		}
		// viewBox can also provide dimensions
		if vb := node.Element.Attributes["viewbox"]; vb != "" && svgWidth == 300 {
			parts := strings.Fields(strings.ReplaceAll(vb, ",", " "))
			if len(parts) == 4 {
				svgWidth = parseAttrNumber(parts[2])
				svgHeight = parseAttrNumber(parts[3])
			}
		}
	}

	// Apply CSS width/height overrides
	if !s.Width.IsZero() && !s.Width.IsAuto() {
		svgWidth = s.Width.ToPoints(fontSize, containerWidth)
	}
	if !s.Height.IsZero() && !s.Height.IsAuto() {
		svgHeight = s.Height.ToPoints(fontSize, containerWidth)
	}

	// Constrain to container
	if svgWidth > containerWidth {
		ratio := containerWidth / svgWidth
		svgWidth = containerWidth
		svgHeight *= ratio
	}

	box.Width = svgWidth
	box.Height = svgHeight

	// Store raw SVG content for rendering
	if node.Element != nil {
		box.SVGContent = reconstructSVG(node)
	}

	parent.Children = append(parent.Children, box)
	return startY + box.MarginTop + box.BorderTop + box.PaddingTop + box.Height + box.PaddingBottom + box.BorderBottom + box.MarginBottom
}

// reconstructSVG reconstructs SVG XML from the styled node tree.
func reconstructSVG(node *style.StyledNode) string {
	if node.Element == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("<")
	sb.WriteString(node.Element.Tag)
	for k, v := range node.Element.Attributes {
		if k == "style" || k == "class" || k == "id" {
			continue
		}
		sb.WriteString(" ")
		sb.WriteString(k)
		sb.WriteString("=\"")
		sb.WriteString(v)
		sb.WriteString("\"")
	}
	if len(node.Children) == 0 && !node.IsText {
		sb.WriteString("/>")
		return sb.String()
	}
	sb.WriteString(">")
	for _, child := range node.Children {
		if child.IsText {
			sb.WriteString(child.Text)
		} else {
			sb.WriteString(reconstructSVG(child))
		}
	}
	sb.WriteString("</")
	sb.WriteString(node.Element.Tag)
	sb.WriteString(">")
	return sb.String()
}

func parseAttrNumber(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "px")
	s = strings.TrimSuffix(s, "pt")
	var v float64
	fmt.Sscanf(s, "%f", &v)
	return v
}

// layoutBlockChildren lays out block-level children sequentially.
func (ctx *layoutContext) layoutBlockChildren(parent *Box, node *style.StyledNode, contentX, cursorY, containerWidth, parentFontSize float64) float64 {
	for _, child := range node.Children {
		if child.IsText {
			continue
		}
		if child.Style.Display == "none" {
			continue
		}

		prevChildCount := len(parent.Children)
		prevCursorY := cursorY
		cursorY = ctx.layoutBlock(parent, child, contentX, cursorY, containerWidth)
		cursorY = ctx.avoidPageBreakForChild(parent, child, contentX, prevCursorY, containerWidth, prevChildCount, cursorY)
	}
	return cursorY
}

// layoutMixedContent handles mixed block/inline content.
func (ctx *layoutContext) layoutMixedContent(parent *Box, node *style.StyledNode, contentX, cursorY, containerWidth, parentFontSize float64) float64 {
	var inlineRun []*style.StyledNode

	flushInline := func() {
		if len(inlineRun) == 0 {
			return
		}
		anonNode := &style.StyledNode{
			Style:    style.DefaultBlockStyle(),
			Children: inlineRun,
		}
		anonNode.Style.TextAlign = node.Style.TextAlign
		anonNode.Style.FontSize = node.Style.FontSize
		anonNode.Style.FontFamily = node.Style.FontFamily
		anonNode.Style.FontWeight = node.Style.FontWeight
		anonNode.Style.Color = node.Style.Color
		anonNode.Style.LineHeight = node.Style.LineHeight
		cursorY = ctx.layoutBlock(parent, anonNode, contentX, cursorY, containerWidth)
		inlineRun = nil
	}

	for _, child := range node.Children {
		if child.IsText {
			inlineRun = append(inlineRun, child)
		} else if child.Element != nil && child.Element.Tag == "br" {
			inlineRun = append(inlineRun, child)
		} else if child.Style.Display == "block" || child.Style.Display == "table" || child.Style.Display == "list-item" {
			flushInline()

			prevChildCount := len(parent.Children)
			prevCursorY := cursorY
			cursorY = ctx.layoutBlock(parent, child, contentX, cursorY, containerWidth)
			cursorY = ctx.avoidPageBreakForChild(parent, child, contentX, prevCursorY, containerWidth, prevChildCount, cursorY)
		} else {
			inlineRun = append(inlineRun, child)
		}
	}
	flushInline()

	return cursorY
}

// layoutInlineContent handles inline content (text and inline elements).
// contentX: absolute X of the content area.
// startY: absolute Y where inline content begins.
// Returns the absolute Y after all inline content.
func (ctx *layoutContext) layoutInlineContent(parent *Box, node *style.StyledNode, contentX, startY, containerWidth, parentFontSize float64) float64 {
	fontSize := ctx.fontSize(&node.Style, containerWidth)
	lineHeight := node.Style.LineHeight.ToPoints(fontSize, containerWidth)
	if lineHeight <= 0 {
		lineHeight = fontSize * 1.4
	}

	// Track where children start so we can apply text-align after layout
	childStartIdx := len(parent.Children)

	cursorX := 0.0 // relative to contentX
	cursorY := startY

	for _, child := range node.Children {
		if child.IsText {
			cursorX, cursorY = ctx.layoutText(parent, child, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize)
		} else if child.Element != nil && child.Element.Tag == "br" {
			cursorX = 0
			cursorY += lineHeight
		} else if child.Style.Display == "none" {
			continue
		} else {
			cursorX, cursorY = ctx.layoutInlineElement(parent, child, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize)
		}
	}

	// Account for the last line
	if cursorX > 0 {
		cursorY += lineHeight
	}

	// Apply text-align to the inline boxes we just laid out
	textAlign := node.Style.TextAlign
	if textAlign != "" && textAlign != "left" {
		applyTextAlign(parent.Children[childStartIdx:], contentX, containerWidth, textAlign)
	}

	return cursorY
}

// applyTextAlign shifts text/inline boxes horizontally to implement text-align.
// It groups boxes by their Y position (same line) and shifts each line.
func applyTextAlign(boxes []*Box, contentX, containerWidth float64, align string) {
	if len(boxes) == 0 {
		return
	}

	// Group boxes by line (same Y position, with small tolerance)
	type lineInfo struct {
		y        float64
		boxes    []*Box
		maxRight float64 // rightmost edge of boxes on this line
	}

	var lines []lineInfo
	for _, box := range boxes {
		// Only apply to text boxes and inline image boxes
		if box.Type != TextBox && box.Type != ImageBox {
			continue
		}

		found := false
		for i := range lines {
			// Same line if Y is within 0.5pt tolerance
			if box.Y >= lines[i].y-0.5 && box.Y <= lines[i].y+0.5 {
				lines[i].boxes = append(lines[i].boxes, box)
				right := box.X + box.Width
				if right > lines[i].maxRight {
					lines[i].maxRight = right
				}
				found = true
				break
			}
		}
		if !found {
			lines = append(lines, lineInfo{
				y:        box.Y,
				boxes:    []*Box{box},
				maxRight: box.X + box.Width,
			})
		}
	}

	// Shift each line based on alignment
	for _, line := range lines {
		// Calculate line width (from contentX to maxRight)
		lineWidth := line.maxRight - contentX
		if lineWidth >= containerWidth {
			continue // line is full, no alignment needed
		}

		var offset float64
		switch align {
		case "center":
			offset = (containerWidth - lineWidth) / 2
		case "right":
			offset = containerWidth - lineWidth
		default:
			continue
		}

		if offset <= 0 {
			continue
		}

		for _, box := range line.boxes {
			box.X += offset
		}
	}
}

// layoutText places words on lines with wrapping.
// contentX: absolute X of the content area.
// cursorX: relative X within the line.
// cursorY: absolute Y of the current line.
func (ctx *layoutContext) layoutText(parent *Box, node *style.StyledNode, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize float64) (float64, float64) {
	text := node.Text
	if node.Style.WhiteSpace == "normal" {
		text = collapseWhitespace(text)
	}

	if node.Style.WhiteSpace == "pre" || node.Style.WhiteSpace == "pre-wrap" {
		return ctx.layoutPreformattedText(parent, node, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize)
	}

	words := strings.Fields(text)
	if len(words) == 0 {
		return cursorX, cursorY
	}

	spaceW := ctx.spaceWidth(&node.Style, containerWidth)

	for _, word := range words {
		wordWidth := ctx.measureText(word, &node.Style, containerWidth)

		// Word wrap
		if cursorX > 0 && cursorX+wordWidth > containerWidth {
			cursorX = 0
			cursorY += lineHeight
		}

		// Place word (absolute position)
		textBox := &Box{
			Type:   TextBox,
			X:      contentX + cursorX,
			Y:      cursorY,
			Width:  wordWidth,
			Height: lineHeight,
			Text:   word,
			Style:  &node.Style,
		}
		parent.Children = append(parent.Children, textBox)

		cursorX += wordWidth + spaceW
	}

	return cursorX, cursorY
}

// layoutPreformattedText handles <pre> content.
func (ctx *layoutContext) layoutPreformattedText(parent *Box, node *style.StyledNode, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize float64) (float64, float64) {
	lines := strings.Split(node.Text, "\n")

	for i, line := range lines {
		if line == "" && i > 0 {
			cursorY += lineHeight
			cursorX = 0
			continue
		}
		if line == "" {
			continue
		}

		wordWidth := ctx.measureText(line, &node.Style, containerWidth)

		textBox := &Box{
			Type:   TextBox,
			X:      contentX + cursorX,
			Y:      cursorY,
			Width:  wordWidth,
			Height: lineHeight,
			Text:   line,
			Style:  &node.Style,
		}
		parent.Children = append(parent.Children, textBox)

		if i < len(lines)-1 {
			cursorY += lineHeight
			cursorX = 0
		} else {
			cursorX += wordWidth
		}
	}

	return cursorX, cursorY
}

// layoutInlineElement lays out an inline element within a line.
func (ctx *layoutContext) layoutInlineElement(parent *Box, node *style.StyledNode, contentX, cursorX, cursorY, containerWidth, lineHeight, parentFontSize float64) (float64, float64) {
	s := &node.Style
	fontSize := ctx.fontSize(s, containerWidth)

	// Handle inline images
	if node.Element != nil && node.Element.Tag == "img" && ctx.imgLoader != nil {
		src := node.Element.Attributes["src"]
		if src != "" {
			imgData, err := ctx.imgLoader.Load(src)
			if err == nil && imgData != nil {
				imgWidth := imgData.WidthPt
				imgHeight := imgData.HeightPt

				// Apply CSS width/height
				if !s.Width.IsZero() && !s.Width.IsAuto() {
					imgWidth = s.Width.ToPoints(fontSize, containerWidth)
				}
				if !s.Height.IsZero() && !s.Height.IsAuto() {
					imgHeight = s.Height.ToPoints(fontSize, containerWidth)
				}

				// Maintain aspect ratio if only width is set
				if !s.Width.IsZero() && !s.Width.IsAuto() && (s.Height.IsZero() || s.Height.IsAuto()) && imgData.WidthPt > 0 {
					imgHeight = imgWidth * (imgData.HeightPt / imgData.WidthPt)
				}

				// Constrain to container width
				if imgWidth > containerWidth {
					ratio := containerWidth / imgWidth
					imgWidth = containerWidth
					imgHeight *= ratio
				}

				// Check if image fits on current line
				if cursorX > 0 && cursorX+imgWidth > containerWidth {
					cursorX = 0
					cursorY += lineHeight
				}

				imgBox := &Box{
					Type:      ImageBox,
					X:         contentX + cursorX,
					Y:         cursorY,
					Width:     imgWidth,
					Height:    imgHeight,
					ImageData: imgData,
					Style:     s,
				}
				parent.Children = append(parent.Children, imgBox)

				cursorX += imgWidth
				// If image is taller than lineHeight, adjust
				if imgHeight > lineHeight {
					cursorY += imgHeight - lineHeight
				}
				return cursorX, cursorY
			}
		}
		// Image failed to load — skip
		return cursorX, cursorY
	}

	// Layout children inline — inheriting current cursor position
	for _, child := range node.Children {
		if child.IsText {
			cursorX, cursorY = ctx.layoutText(parent, child, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize)
		} else if child.Element != nil && child.Element.Tag == "br" {
			cursorX = 0
			cursorY += lineHeight
		} else {
			cursorX, cursorY = ctx.layoutInlineElement(parent, child, contentX, cursorX, cursorY, containerWidth, lineHeight, fontSize)
		}
	}

	return cursorX, cursorY
}

// getListMarker returns the list marker string for a list item.
func (ctx *layoutContext) getListMarker(node *style.StyledNode, s *style.ComputedStyle) string {
	switch s.ListStyleType {
	case "disc":
		return "\u2022" // bullet
	case "circle":
		return "\u25e6"
	case "square":
		return "\u25aa"
	case "decimal":
		if node.Element != nil && node.Element.Parent != nil {
			idx := 0
			for _, child := range node.Element.Parent.Children {
				if child.Type == 0 && child.Element != nil && child.Element.Tag == "li" {
					idx++
					if child.Element == node.Element {
						return fmt.Sprintf("%d.", idx)
					}
				}
			}
		}
		return "1."
	case "lower-alpha":
		if node.Element != nil && node.Element.Parent != nil {
			idx := 0
			for _, child := range node.Element.Parent.Children {
				if child.Type == 0 && child.Element != nil && child.Element.Tag == "li" {
					idx++
					if child.Element == node.Element {
						if idx <= 26 {
							return string(rune('a'+idx-1)) + "."
						}
						return fmt.Sprintf("%d.", idx)
					}
				}
			}
		}
		return "a."
	case "upper-alpha":
		if node.Element != nil && node.Element.Parent != nil {
			idx := 0
			for _, child := range node.Element.Parent.Children {
				if child.Type == 0 && child.Element != nil && child.Element.Tag == "li" {
					idx++
					if child.Element == node.Element {
						if idx <= 26 {
							return string(rune('A'+idx-1)) + "."
						}
						return fmt.Sprintf("%d.", idx)
					}
				}
			}
		}
		return "A."
	case "none":
		return ""
	default:
		return "\u2022"
	}
}

func getBoxType(s *style.ComputedStyle) BoxType {
	switch s.Display {
	case "block":
		return BlockBox
	case "inline", "inline-block":
		return InlineBox
	case "table":
		return TableBox
	case "table-row":
		return TableRowBox
	case "table-cell":
		return TableCellBox
	case "list-item":
		return ListItemBox
	default:
		return BlockBox
	}
}

// shouldAvoidPageBreak returns true if this block should not be split across pages.
// Only blocks with visible backgrounds or borders warrant avoidance —
// plain text blocks (p, h1-h6, div without styles) can be split freely.
func shouldAvoidPageBreak(box *Box) bool {
	if box.Style == nil {
		return false
	}
	s := box.Style
	// Has a visible background
	if s.BackgroundColor.A > 0 {
		return true
	}
	// Has any visible border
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

// avoidPageBreakForChild checks if the last added child crosses a page boundary
// and should be re-laid out on the next page. Only applies to visually styled blocks.
// Returns the new cursorY after re-layout (or the original cursorY if no shift needed).
func (ctx *layoutContext) avoidPageBreakForChild(
	parent *Box,
	child *style.StyledNode,
	contentX, prevCursorY float64,
	containerWidth float64,
	prevChildCount int,
	cursorY float64,
) float64 {
	if ctx.cfg.ContainerHeight <= 0 || len(parent.Children) <= prevChildCount {
		return cursorY
	}

	lastChild := parent.Children[len(parent.Children)-1]

	// Only avoid page breaks for visually styled blocks (background or border)
	if !shouldAvoidPageBreak(lastChild) {
		return cursorY
	}

	totalH := lastChild.TotalHeight()

	// Only avoid if the block fits on a single page
	if totalH >= ctx.cfg.ContainerHeight {
		return cursorY
	}

	marginBoxY := lastChild.Y - lastChild.PaddingTop - lastChild.BorderTop - lastChild.MarginTop
	marginBoxEnd := marginBoxY + totalH

	effStart := ctx.effectivePageY(marginBoxY)
	effEnd := ctx.effectivePageY(marginBoxEnd)

	startPage := int(effStart / ctx.cfg.ContainerHeight)
	endPage := int(effEnd / ctx.cfg.ContainerHeight)

	if startPage == endPage {
		return cursorY
	}

	// Block crosses page boundary — shift to next page
	posOnPage := effStart - float64(startPage)*ctx.cfg.ContainerHeight
	remaining := ctx.cfg.ContainerHeight - posOnPage

	parent.Children = parent.Children[:prevChildCount]
	return ctx.layoutBlock(parent, child, contentX, prevCursorY+remaining, containerWidth)
}

// This mirrors the renderer's toPageY logic so layout can predict pagination correctly.
func (ctx *layoutContext) effectivePageY(y float64) float64 {
	pageHeight := ctx.cfg.ContainerHeight
	if pageHeight <= 0 {
		return y
	}
	cumulativeOffset := 0.0
	for _, breakY := range ctx.pageBreakYs {
		if y <= breakY {
			break
		}
		posOnPage := (breakY + cumulativeOffset) - float64(int((breakY+cumulativeOffset)/pageHeight))*pageHeight
		padding := pageHeight - posOnPage
		cumulativeOffset += padding
	}
	return y + cumulativeOffset
}

// avoidPageBreak checks if an element starting at startY with the given height
// would cross a page boundary. If so, it returns a new startY that pushes the
// element to the top of the next page. Otherwise returns startY unchanged.
func (ctx *layoutContext) avoidPageBreak(startY, height float64) float64 {
	pageHeight := ctx.cfg.ContainerHeight
	if pageHeight <= 0 {
		return startY
	}

	// Calculate effective positions accounting for explicit page breaks
	effStart := ctx.effectivePageY(startY)
	effEnd := ctx.effectivePageY(startY + height)

	// Determine which page start and end fall on
	startPage := int(effStart / pageHeight)
	endPage := int(effEnd / pageHeight)

	// If the element fits entirely on one page, no adjustment needed
	if startPage == endPage {
		return startY
	}

	// If the element is taller than a full page, don't try to avoid the break
	// (it will inevitably cross a boundary no matter where we place it)
	if height >= pageHeight {
		return startY
	}

	// Push to the next page boundary: calculate how much space remains on current page
	posOnPage := effStart - float64(startPage)*pageHeight
	remaining := pageHeight - posOnPage

	// Advance startY by the remaining space so the element starts at the next page top
	return startY + remaining
}

func collapseWhitespace(s string) string {
	var result strings.Builder
	prevSpace := false
	for _, ch := range s {
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			if !prevSpace {
				result.WriteByte(' ')
				prevSpace = true
			}
		} else {
			result.WriteRune(ch)
			prevSpace = false
		}
	}
	return result.String()
}
