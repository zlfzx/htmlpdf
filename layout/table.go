package layout

import (
	"strconv"
	"strings"

	"github.com/zlfzx/htmlpdf/style"
)

// tableGrid represents the grid structure of a table for colspan/rowspan support.
type tableGrid struct {
	rows  int
	cols  int
	cells [][]*gridCell // [row][col]
}

// gridCell represents a cell in the table grid.
type gridCell struct {
	node    *style.StyledNode
	colspan int
	rowspan int
	// Is this the origin cell (top-left of a spanned cell)?
	isOrigin bool
	// Origin coordinates for spanned cells
	originRow int
	originCol int
}

// buildTableGrid builds a grid accounting for colspan and rowspan.
func buildTableGrid(rows []*style.StyledNode) *tableGrid {
	if len(rows) == 0 {
		return &tableGrid{}
	}

	// First pass: determine grid dimensions
	maxCols := 0
	for _, row := range rows {
		cols := 0
		for _, cell := range row.Children {
			if cell.IsText || cell.Element == nil {
				continue
			}
			if cell.Element.Tag != "td" && cell.Element.Tag != "th" {
				continue
			}
			cs := getColspan(cell)
			cols += cs
		}
		if cols > maxCols {
			maxCols = cols
		}
	}
	if maxCols == 0 {
		maxCols = 1
	}

	numRows := len(rows)
	grid := &tableGrid{
		rows:  numRows,
		cols:  maxCols,
		cells: make([][]*gridCell, numRows),
	}
	for r := 0; r < numRows; r++ {
		grid.cells[r] = make([]*gridCell, maxCols)
	}

	// Second pass: place cells in grid
	for r, row := range rows {
		colIdx := 0
		for _, cell := range row.Children {
			if cell.IsText || cell.Element == nil {
				continue
			}
			if cell.Element.Tag != "td" && cell.Element.Tag != "th" {
				continue
			}

			// Skip occupied cells (from previous rowspan)
			for colIdx < maxCols && grid.cells[r][colIdx] != nil {
				colIdx++
			}
			if colIdx >= maxCols {
				break
			}

			cs := getColspan(cell)
			rs := getRowspan(cell)

			// Clamp spans to grid bounds
			if colIdx+cs > maxCols {
				cs = maxCols - colIdx
			}
			if r+rs > numRows {
				rs = numRows - r
			}

			// Place cell in grid
			for dr := 0; dr < rs; dr++ {
				for dc := 0; dc < cs; dc++ {
					grid.cells[r+dr][colIdx+dc] = &gridCell{
						node:      cell,
						colspan:   cs,
						rowspan:   rs,
						isOrigin:  dr == 0 && dc == 0,
						originRow: r,
						originCol: colIdx,
					}
				}
			}

			colIdx += cs
		}
	}

	return grid
}

func getColspan(cell *style.StyledNode) int {
	if cell.Element == nil {
		return 1
	}
	val := cell.Element.Attributes["colspan"]
	if val == "" {
		return 1
	}
	n, err := strconv.Atoi(val)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

func getRowspan(cell *style.StyledNode) int {
	if cell.Element == nil {
		return 1
	}
	val := cell.Element.Attributes["rowspan"]
	if val == "" {
		return 1
	}
	n, err := strconv.Atoi(val)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// layoutTable performs table layout with colspan/rowspan support.
func (ctx *layoutContext) layoutTable(parent *Box, node *style.StyledNode, startX, startY, containerWidth, fontSize float64) float64 {
	s := &node.Style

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

	tableWidth := containerWidth - marginLeft - marginRight - paddingLeft - paddingRight - borderLeft - borderRight
	if !s.Width.IsZero() && !s.Width.IsAuto() {
		tableWidth = s.Width.ToPoints(fontSize, containerWidth)
	}
	if tableWidth < 0 {
		tableWidth = 0
	}

	contentX := startX + marginLeft + borderLeft + paddingLeft
	contentY := startY + marginTop + borderTop + paddingTop

	tableBox := &Box{
		Type:          TableBox,
		X:             contentX,
		Y:             contentY,
		Width:         tableWidth,
		MarginTop:     marginTop,
		MarginBottom:  marginBottom,
		MarginLeft:    marginLeft,
		MarginRight:   marginRight,
		PaddingTop:    paddingTop,
		PaddingBottom: paddingBottom,
		PaddingLeft:   paddingLeft,
		PaddingRight:  paddingRight,
		BorderTop:     borderTop,
		BorderBottom:  borderBottom,
		BorderLeft:    borderLeft,
		BorderRight:   borderRight,
		Style:         s,
	}

	// Collect rows
	rows := collectTableRows(node)
	if len(rows) == 0 {
		tableBox.Height = 0
		parent.Children = append(parent.Children, tableBox)
		return startY + tableBox.TotalHeight()
	}

	// Build grid with colspan/rowspan
	grid := buildTableGrid(rows)

	// Calculate column widths
	colWidths := ctx.calculateColumnWidthsGrid(grid, tableWidth, fontSize)

	// Border spacing
	spacing := s.BorderSpacing.ToPoints(fontSize, containerWidth)

	// Layout rows — first pass to determine row heights
	rowHeights := make([]float64, grid.rows)
	for r := 0; r < grid.rows; r++ {
		rowHeights[r] = fontSize * 1.6 // minimum

		// Respect explicit height on <tr> elements
		if !rows[r].Style.Height.IsZero() && !rows[r].Style.Height.IsAuto() {
			explicitH := rows[r].Style.Height.ToPoints(fontSize, containerWidth)
			if explicitH > rowHeights[r] {
				rowHeights[r] = explicitH
			}
		}
	}

	// Calculate natural height of each cell and determine row heights
	// (only consider cells that don't rowspan, or are at the last row of their span)
	for r := 0; r < grid.rows; r++ {
		for c := 0; c < grid.cols; c++ {
			gc := grid.cells[r][c]
			if gc == nil || !gc.isOrigin {
				continue
			}

			// Calculate cell width (sum of spanned columns + spacing)
			cellWidth := 0.0
			for dc := 0; dc < gc.colspan; dc++ {
				cellWidth += colWidths[c+dc]
				if dc > 0 {
					cellWidth += spacing
				}
			}

			// Calculate cell content height
			cellHeight := ctx.measureCellHeight(gc.node, cellWidth, fontSize)

			// Respect explicit height on <td>/<th> elements
			if !gc.node.Style.Height.IsZero() && !gc.node.Style.Height.IsAuto() {
				explicitH := gc.node.Style.Height.ToPoints(fontSize, cellWidth)
				if explicitH > cellHeight {
					cellHeight = explicitH
				}
			}

			if gc.rowspan == 1 {
				if cellHeight > rowHeights[r] {
					rowHeights[r] = cellHeight
				}
			} else {
				// For rowspan > 1, distribute height across rows
				existingHeight := 0.0
				for dr := 0; dr < gc.rowspan-1; dr++ {
					existingHeight += rowHeights[r+dr] + spacing
				}
				remaining := cellHeight - existingHeight
				lastRow := r + gc.rowspan - 1
				if remaining > rowHeights[lastRow] {
					rowHeights[lastRow] = remaining
				}
			}
		}
	}

	// Second pass: place cells using calculated row heights
	// If a row would cross a page boundary, push it to the next page
	// to avoid splitting row content across pages.
	rowY := contentY
	for r := 0; r < grid.rows; r++ {

		// Check if this row would cross a page boundary and push to next page if so
		rowY = ctx.avoidPageBreak(rowY, rowHeights[r])

		rowBox := &Box{
			Type:   TableRowBox,
			X:      contentX,
			Y:      rowY,
			Width:  tableWidth,
			Height: rowHeights[r],
			Style:  &rows[r].Style,
		}

		cellX := contentX
		for c := 0; c < grid.cols; c++ {
			gc := grid.cells[r][c]
			if gc == nil {
				cellX += colWidths[c] + spacing
				continue
			}
			if !gc.isOrigin {
				cellX += colWidths[c] + spacing
				continue
			}

			// Calculate total width for this cell (colspan)
			cellWidth := 0.0
			for dc := 0; dc < gc.colspan; dc++ {
				cellWidth += colWidths[c+dc]
				if dc > 0 {
					cellWidth += spacing
				}
			}

			// Calculate total height for this cell (rowspan)
			cellHeight := 0.0
			for dr := 0; dr < gc.rowspan; dr++ {
				cellHeight += rowHeights[r+dr]
				if dr > 0 {
					cellHeight += spacing
				}
			}

			ctx.layoutTableCellAt(rowBox, gc.node, cellX, rowY, cellWidth, cellHeight, fontSize)

			cellX += colWidths[c] + spacing
		}

		// After laying out all cells in this row, check if any cell grew beyond rowHeights[r]
		// (can happen when measureCellHeight underestimates due to word wrapping)
		actualRowHeight := rowHeights[r]
		for _, cellBox := range rowBox.Children {
			cellTotalH := cellBox.Height + cellBox.PaddingTop + cellBox.PaddingBottom + cellBox.BorderTop + cellBox.BorderBottom
			if cellTotalH > actualRowHeight {
				actualRowHeight = cellTotalH
			}
		}
		rowHeights[r] = actualRowHeight
		rowBox.Height = actualRowHeight

		tableBox.Children = append(tableBox.Children, rowBox)
		rowY += rowHeights[r] + spacing
	}

	tableBox.Height = rowY - contentY
	parent.Children = append(parent.Children, tableBox)

	return contentY + tableBox.Height + paddingBottom + borderBottom + marginBottom
}

// calculateColumnWidthsGrid calculates column widths accounting for colspan.
func (ctx *layoutContext) calculateColumnWidthsGrid(grid *tableGrid, tableWidth, fontSize float64) []float64 {
	maxCols := grid.cols
	maxWidths := make([]float64, maxCols)
	explicitWidths := make([]float64, maxCols) // CSS-specified widths
	hasExplicit := make([]bool, maxCols)

	// First pass: check for explicit CSS widths on cells (only non-colspan cells)
	for r := 0; r < grid.rows; r++ {
		for c := 0; c < grid.cols; c++ {
			gc := grid.cells[r][c]
			if gc == nil || !gc.isOrigin || gc.colspan > 1 {
				continue
			}

			s := &gc.node.Style
			if !s.Width.IsZero() && !s.Width.IsAuto() {
				w := s.Width.ToPoints(fontSize, tableWidth)
				if w > explicitWidths[c] {
					explicitWidths[c] = w
					hasExplicit[c] = true
				}
			}
		}
	}

	// Second pass: measure content widths for cells without explicit width
	for r := 0; r < grid.rows; r++ {
		for c := 0; c < grid.cols; c++ {
			gc := grid.cells[r][c]
			if gc == nil || !gc.isOrigin || gc.colspan > 1 {
				continue
			}

			if hasExplicit[c] {
				continue // already have explicit width
			}

			cellText := extractTextContent(gc.node)
			textWidth := ctx.measureText(cellText, &gc.node.Style, tableWidth)
			cellPadding := gc.node.Style.PaddingLeft.ToPoints(fontSize, tableWidth) +
				gc.node.Style.PaddingRight.ToPoints(fontSize, tableWidth) +
				gc.node.Style.BorderLeftWidth.ToPoints(fontSize, tableWidth) +
				gc.node.Style.BorderRightWidth.ToPoints(fontSize, tableWidth)

			maxW := textWidth + cellPadding + 10
			if maxW > maxWidths[c] {
				maxWidths[c] = maxW
			}
		}
	}

	// Merge: use explicit widths where available, content widths otherwise
	for i := 0; i < maxCols; i++ {
		if hasExplicit[i] {
			maxWidths[i] = explicitWidths[i]
		}
	}

	// Ensure minimum width
	for i := 0; i < maxCols; i++ {
		if maxWidths[i] < fontSize*3 {
			maxWidths[i] = fontSize * 3
		}
	}

	// Distribute widths
	colWidths := make([]float64, maxCols)

	// Check if any column has explicit percentage/absolute widths
	totalExplicit := 0.0
	totalAuto := 0.0
	autoCount := 0
	for i := 0; i < maxCols; i++ {
		if hasExplicit[i] {
			totalExplicit += maxWidths[i]
		} else {
			totalAuto += maxWidths[i]
			autoCount++
		}
	}

	if totalExplicit > 0 {
		// Some columns have explicit widths — distribute remaining to auto columns
		remaining := tableWidth - totalExplicit
		if remaining < 0 {
			remaining = 0
		}
		for i := 0; i < maxCols; i++ {
			if hasExplicit[i] {
				colWidths[i] = maxWidths[i]
			} else if autoCount > 0 && totalAuto > 0 {
				colWidths[i] = (maxWidths[i] / totalAuto) * remaining
			} else if autoCount > 0 {
				colWidths[i] = remaining / float64(autoCount)
			}
		}
	} else {
		// No explicit widths — proportional distribution based on content
		totalMax := 0.0
		for i := 0; i < maxCols; i++ {
			totalMax += maxWidths[i]
		}

		if totalMax <= tableWidth && totalMax > 0 {
			for i := 0; i < maxCols; i++ {
				colWidths[i] = (maxWidths[i] / totalMax) * tableWidth
			}
		} else {
			for i := 0; i < maxCols; i++ {
				colWidths[i] = tableWidth / float64(maxCols)
			}
		}
	}

	return colWidths
}

// measureCellHeight measures the natural height of a cell's content.
func (ctx *layoutContext) measureCellHeight(cell *style.StyledNode, width, fontSize float64) float64 {
	s := &cell.Style
	paddingTop := s.PaddingTop.ToPoints(fontSize, width)
	paddingBottom := s.PaddingBottom.ToPoints(fontSize, width)
	borderTop := s.BorderTopWidth.ToPoints(fontSize, width)
	borderBottom := s.BorderBottomWidth.ToPoints(fontSize, width)
	paddingLeft := s.PaddingLeft.ToPoints(fontSize, width)
	paddingRight := s.PaddingRight.ToPoints(fontSize, width)
	borderLeft := s.BorderLeftWidth.ToPoints(fontSize, width)
	borderRight := s.BorderRightWidth.ToPoints(fontSize, width)

	contentWidth := width - paddingLeft - paddingRight - borderLeft - borderRight
	if contentWidth < 0 {
		contentWidth = 0
	}

	lineHeight := fontSize * 1.4
	contentHeight := 0.0

	// Walk children to measure height more accurately
	for _, child := range cell.Children {
		if child.IsText {
			text := child.Text
			if text != "" {
				textWidth := ctx.measureText(text, &child.Style, contentWidth)
				lines := int(textWidth/contentWidth) + 1
				contentHeight += float64(lines) * lineHeight
			}
		} else {
			// Block child: measure recursively
			childHeight := ctx.measureBlockHeight(child, contentWidth, fontSize)
			contentHeight += childHeight
		}
	}

	if contentHeight < lineHeight {
		contentHeight = lineHeight
	}

	return contentHeight + paddingTop + paddingBottom + borderTop + borderBottom
}

// measureBlockHeight estimates the height of a block element.
func (ctx *layoutContext) measureBlockHeight(node *style.StyledNode, containerWidth, parentFontSize float64) float64 {
	if node.IsText {
		return 0
	}

	s := &node.Style
	fontSize := s.FontSize.ToPoints(parentFontSize, containerWidth)
	if fontSize <= 0 {
		fontSize = parentFontSize
	}
	lineHeight := fontSize * 1.4

	marginTop := s.MarginTop.ToPoints(fontSize, containerWidth)
	marginBottom := s.MarginBottom.ToPoints(fontSize, containerWidth)
	paddingTop := s.PaddingTop.ToPoints(fontSize, containerWidth)
	paddingBottom := s.PaddingBottom.ToPoints(fontSize, containerWidth)
	borderTop := s.BorderTopWidth.ToPoints(fontSize, containerWidth)
	borderBottom := s.BorderBottomWidth.ToPoints(fontSize, containerWidth)

	contentHeight := 0.0
	for _, child := range node.Children {
		if child.IsText {
			text := child.Text
			if text != "" {
				textWidth := ctx.measureText(text, &child.Style, containerWidth)
				lines := int(textWidth/containerWidth) + 1
				contentHeight += float64(lines) * lineHeight
			}
		} else {
			contentHeight += ctx.measureBlockHeight(child, containerWidth, fontSize)
		}
	}

	if contentHeight < lineHeight && len(node.Children) > 0 {
		contentHeight = lineHeight
	}

	return marginTop + borderTop + paddingTop + contentHeight + paddingBottom + borderBottom + marginBottom
}

// layoutTableCellAt lays out a cell at the given position with explicit dimensions.
func (ctx *layoutContext) layoutTableCellAt(rowBox *Box, cell *style.StyledNode, cellX, cellY, width, height, fontSize float64) {
	s := &cell.Style

	paddingTop := s.PaddingTop.ToPoints(fontSize, width)
	paddingBottom := s.PaddingBottom.ToPoints(fontSize, width)
	paddingLeft := s.PaddingLeft.ToPoints(fontSize, width)
	paddingRight := s.PaddingRight.ToPoints(fontSize, width)
	borderTop := s.BorderTopWidth.ToPoints(fontSize, width)
	borderBottom := s.BorderBottomWidth.ToPoints(fontSize, width)
	borderLeft := s.BorderLeftWidth.ToPoints(fontSize, width)
	borderRight := s.BorderRightWidth.ToPoints(fontSize, width)

	contentWidth := width - paddingLeft - paddingRight - borderLeft - borderRight
	if contentWidth < 0 {
		contentWidth = 0
	}

	contentX := cellX + borderLeft + paddingLeft
	contentY := cellY + borderTop + paddingTop

	cellBox := &Box{
		Type:          TableCellBox,
		X:             contentX,
		Y:             contentY,
		Width:         contentWidth,
		Height:        height - paddingTop - paddingBottom - borderTop - borderBottom,
		PaddingTop:    paddingTop,
		PaddingBottom: paddingBottom,
		PaddingLeft:   paddingLeft,
		PaddingRight:  paddingRight,
		BorderTop:     borderTop,
		BorderBottom:  borderBottom,
		BorderLeft:    borderLeft,
		BorderRight:   borderRight,
		Style:         s,
		TextAlign:     s.TextAlign,
	}

	// Layout cell content
	lineHeight := fontSize * 1.4
	cursorX := 0.0
	endY := contentY

	for _, child := range cell.Children {
		if child.IsText {
			cursorX, endY = ctx.layoutText(cellBox, child, contentX, cursorX, endY, contentWidth, lineHeight, fontSize)
		} else if child.Style.Display == "block" || child.Style.Display == "table" || child.Style.Display == "list-item" {
			if cursorX > 0 {
				endY += lineHeight
				cursorX = 0
			}
			endY = ctx.layoutBlock(cellBox, child, contentX, endY, contentWidth)
		} else {
			cursorX, endY = ctx.layoutInlineElement(cellBox, child, contentX, cursorX, endY, contentWidth, lineHeight, fontSize)
		}
	}

	if cursorX > 0 {
		endY += lineHeight
	}

	// Use measured height or provided height, whichever is larger
	measuredHeight := endY - contentY
	if measuredHeight < cellBox.Height {
		// keep the provided height (from rowspan calculation)
	} else {
		cellBox.Height = measuredHeight
	}

	if cellBox.Height < lineHeight {
		cellBox.Height = lineHeight
	}

	// Apply text-align (horizontal alignment) to inline children
	textAlign := s.TextAlign
	if textAlign != "" && textAlign != "left" {
		applyTextAlign(cellBox.Children, contentX, contentWidth, textAlign)
	}

	// Apply vertical-align to shift content vertically within the cell
	vertAlign := s.VerticalAlign
	if vertAlign == "middle" || vertAlign == "bottom" {
		contentHeight := endY - contentY
		availableHeight := cellBox.Height
		if contentHeight < availableHeight {
			var offsetY float64
			switch vertAlign {
			case "middle":
				offsetY = (availableHeight - contentHeight) / 2
			case "bottom":
				offsetY = availableHeight - contentHeight
			}
			if offsetY > 0 {
				shiftBoxesY(cellBox.Children, offsetY)
			}
		}
	}

	rowBox.Children = append(rowBox.Children, cellBox)
}

// shiftBoxesY shifts all boxes and their children by the given Y offset.
func shiftBoxesY(boxes []*Box, offset float64) {
	for _, box := range boxes {
		box.Y += offset
		shiftBoxesY(box.Children, offset)
	}
}

func extractTextContent(node *style.StyledNode) string {
	if node.IsText {
		return node.Text
	}
	var sb strings.Builder
	appendTextContent(&sb, node)
	return sb.String()
}

func appendTextContent(sb *strings.Builder, node *style.StyledNode) {
	if node.IsText {
		sb.WriteString(node.Text)
		return
	}
	for _, child := range node.Children {
		appendTextContent(sb, child)
	}
}

func collectTableRows(node *style.StyledNode) []*style.StyledNode {
	var rows []*style.StyledNode
	for _, child := range node.Children {
		if child.IsText || child.Element == nil {
			continue
		}
		switch child.Element.Tag {
		case "tr":
			rows = append(rows, child)
		case "thead", "tbody", "tfoot":
			for _, gc := range child.Children {
				if !gc.IsText && gc.Element != nil && gc.Element.Tag == "tr" {
					rows = append(rows, gc)
				}
			}
		}
	}
	return rows
}
