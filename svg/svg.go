// Package svg provides basic SVG parsing and rendering to PDF.
package svg

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/jung-kurt/gofpdf"
)

// Element represents a parsed SVG element.
type Element struct {
	Tag        string
	Attributes map[string]string
	Children   []*Element
}

// SVG represents a parsed SVG document with dimensions.
type SVG struct {
	Width    float64
	Height   float64
	ViewBox  [4]float64 // minX, minY, width, height
	Elements []*Element
}

// Parse parses SVG content from a string. This is a simplified parser
// that handles the most common SVG elements.
func Parse(content string) (*SVG, error) {
	content = strings.TrimSpace(content)
	svg := &SVG{}

	// Simple XML-like parsing for SVG
	p := &svgParser{input: content, pos: 0}
	root := p.parseElement()
	if root == nil {
		return nil, fmt.Errorf("failed to parse SVG")
	}

	// Extract dimensions from root <svg> element
	if w := root.Attributes["width"]; w != "" {
		svg.Width = parseNumber(w)
	}
	if h := root.Attributes["height"]; h != "" {
		svg.Height = parseNumber(h)
	}
	if vb := root.Attributes["viewbox"]; vb != "" {
		parts := strings.Fields(strings.ReplaceAll(vb, ",", " "))
		if len(parts) == 4 {
			svg.ViewBox[0] = parseNumber(parts[0])
			svg.ViewBox[1] = parseNumber(parts[1])
			svg.ViewBox[2] = parseNumber(parts[2])
			svg.ViewBox[3] = parseNumber(parts[3])
		}
	}

	// If no explicit width/height, use viewBox
	if svg.Width == 0 && svg.ViewBox[2] > 0 {
		svg.Width = svg.ViewBox[2]
	}
	if svg.Height == 0 && svg.ViewBox[3] > 0 {
		svg.Height = svg.ViewBox[3]
	}
	if svg.Width == 0 {
		svg.Width = 300
	}
	if svg.Height == 0 {
		svg.Height = 150
	}

	svg.Elements = root.Children
	return svg, nil
}

// Render draws the SVG onto a gofpdf page at the given position and size (in mm).
func Render(pdf *gofpdf.Fpdf, svg *SVG, x, y, widthMM, heightMM float64) {
	if svg == nil || len(svg.Elements) == 0 {
		return
	}

	// Calculate scale factors
	scaleX := widthMM / svg.Width
	scaleY := heightMM / svg.Height

	for _, el := range svg.Elements {
		renderElement(pdf, el, x, y, scaleX, scaleY)
	}
}

func renderElement(pdf *gofpdf.Fpdf, el *Element, offsetX, offsetY, scaleX, scaleY float64) {
	switch el.Tag {
	case "rect":
		renderRect(pdf, el, offsetX, offsetY, scaleX, scaleY)
	case "circle":
		renderCircle(pdf, el, offsetX, offsetY, scaleX, scaleY)
	case "ellipse":
		renderEllipse(pdf, el, offsetX, offsetY, scaleX, scaleY)
	case "line":
		renderLine(pdf, el, offsetX, offsetY, scaleX, scaleY)
	case "polyline", "polygon":
		renderPoly(pdf, el, offsetX, offsetY, scaleX, scaleY, el.Tag == "polygon")
	case "path":
		renderPath(pdf, el, offsetX, offsetY, scaleX, scaleY)
	case "text":
		renderText(pdf, el, offsetX, offsetY, scaleX, scaleY)
	case "g":
		// Group: render children
		for _, child := range el.Children {
			renderElement(pdf, child, offsetX, offsetY, scaleX, scaleY)
		}
	}
}

func renderRect(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64) {
	x := getAttrNum(el, "x") * sx
	y := getAttrNum(el, "y") * sy
	w := getAttrNum(el, "width") * sx
	h := getAttrNum(el, "height") * sy

	fill, stroke, strokeWidth := getColors(el)
	mode := getDrawMode(fill, stroke)

	applyStyle(pdf, fill, stroke, strokeWidth*sx)
	pdf.Rect(ox+x, oy+y, w, h, mode)
}

func renderCircle(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64) {
	cx := getAttrNum(el, "cx") * sx
	cy := getAttrNum(el, "cy") * sy
	r := getAttrNum(el, "r") * math.Min(sx, sy)

	fill, stroke, strokeWidth := getColors(el)
	mode := getDrawMode(fill, stroke)

	applyStyle(pdf, fill, stroke, strokeWidth*sx)
	pdf.Circle(ox+cx, oy+cy, r, mode)
}

func renderEllipse(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64) {
	cx := getAttrNum(el, "cx") * sx
	cy := getAttrNum(el, "cy") * sy
	rx := getAttrNum(el, "rx") * sx
	ry := getAttrNum(el, "ry") * sy

	fill, stroke, strokeWidth := getColors(el)
	mode := getDrawMode(fill, stroke)

	applyStyle(pdf, fill, stroke, strokeWidth*sx)
	pdf.Ellipse(ox+cx, oy+cy, rx, ry, 0, mode)
}

func renderLine(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64) {
	x1 := getAttrNum(el, "x1") * sx
	y1 := getAttrNum(el, "y1") * sy
	x2 := getAttrNum(el, "x2") * sx
	y2 := getAttrNum(el, "y2") * sy

	_, stroke, strokeWidth := getColors(el)
	if stroke == "" {
		stroke = "black"
	}

	applyStroke(pdf, stroke, strokeWidth*sx)
	pdf.Line(ox+x1, oy+y1, ox+x2, oy+y2)
}

func renderPoly(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64, closed bool) {
	pointsStr := el.Attributes["points"]
	if pointsStr == "" {
		return
	}

	points := parsePoints(pointsStr)
	if len(points) < 2 {
		return
	}

	fill, stroke, strokeWidth := getColors(el)
	mode := getDrawMode(fill, stroke)
	applyStyle(pdf, fill, stroke, strokeWidth*sx)

	pts := make([]gofpdf.PointType, len(points))
	for i, p := range points {
		pts[i] = gofpdf.PointType{X: ox + p[0]*sx, Y: oy + p[1]*sy}
	}

	pdf.Polygon(pts, mode)
}

func renderPath(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64) {
	d := el.Attributes["d"]
	if d == "" {
		return
	}

	fill, stroke, strokeWidth := getColors(el)
	mode := getDrawMode(fill, stroke)
	applyStyle(pdf, fill, stroke, strokeWidth*sx)

	// Parse path commands and convert to line segments
	segments := parsePath(d)
	if len(segments) == 0 {
		return
	}

	// Convert to polygon points for simple rendering
	var pts []gofpdf.PointType
	for _, seg := range segments {
		pts = append(pts, gofpdf.PointType{X: ox + seg[0]*sx, Y: oy + seg[1]*sy})
	}

	if len(pts) >= 2 {
		if mode == "F" || mode == "FD" {
			pdf.Polygon(pts, mode)
		} else {
			// Draw as connected lines
			for i := 1; i < len(pts); i++ {
				pdf.Line(pts[i-1].X, pts[i-1].Y, pts[i].X, pts[i].Y)
			}
		}
	}
}

func renderText(pdf *gofpdf.Fpdf, el *Element, ox, oy, sx, sy float64) {
	x := getAttrNum(el, "x") * sx
	y := getAttrNum(el, "y") * sy
	text := getTextContent(el)
	if text == "" {
		return
	}

	fontSize := 12.0
	if fs := el.Attributes["font-size"]; fs != "" {
		fontSize = parseNumber(fs)
	}

	fill, _, _ := getColors(el)
	if fill == "" {
		fill = "black"
	}

	r, g, b := parseColorRGB(fill)
	pdf.SetTextColor(r, g, b)
	pdf.SetFont("Helvetica", "", fontSize*sy)
	pdf.Text(ox+x, oy+y, text)
}

// Helper functions

func getAttrNum(el *Element, name string) float64 {
	return parseNumber(el.Attributes[name])
}

func parseNumber(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "px")
	s = strings.TrimSuffix(s, "pt")
	s = strings.TrimSuffix(s, "mm")
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func getColors(el *Element) (fill, stroke string, strokeWidth float64) {
	fill = el.Attributes["fill"]
	stroke = el.Attributes["stroke"]
	strokeWidth = 1.0
	if sw := el.Attributes["stroke-width"]; sw != "" {
		strokeWidth = parseNumber(sw)
	}

	// Parse style attribute for colors
	if style := el.Attributes["style"]; style != "" {
		for _, decl := range strings.Split(style, ";") {
			parts := strings.SplitN(decl, ":", 2)
			if len(parts) == 2 {
				prop := strings.TrimSpace(parts[0])
				val := strings.TrimSpace(parts[1])
				switch prop {
				case "fill":
					fill = val
				case "stroke":
					stroke = val
				case "stroke-width":
					strokeWidth = parseNumber(val)
				}
			}
		}
	}

	if fill == "" {
		fill = "black" // SVG default
	}
	return
}

func getDrawMode(fill, stroke string) string {
	hasFill := fill != "" && fill != "none" && fill != "transparent"
	hasStroke := stroke != "" && stroke != "none" && stroke != "transparent"

	if hasFill && hasStroke {
		return "FD"
	}
	if hasFill {
		return "F"
	}
	if hasStroke {
		return "D"
	}
	return "F"
}

func applyStyle(pdf *gofpdf.Fpdf, fill, stroke string, strokeWidth float64) {
	if fill != "" && fill != "none" {
		r, g, b := parseColorRGB(fill)
		pdf.SetFillColor(r, g, b)
	}
	if stroke != "" && stroke != "none" {
		r, g, b := parseColorRGB(stroke)
		pdf.SetDrawColor(r, g, b)
	}
	if strokeWidth > 0 {
		pdf.SetLineWidth(strokeWidth)
	}
}

func applyStroke(pdf *gofpdf.Fpdf, stroke string, strokeWidth float64) {
	if stroke != "" && stroke != "none" {
		r, g, b := parseColorRGB(stroke)
		pdf.SetDrawColor(r, g, b)
	}
	if strokeWidth > 0 {
		pdf.SetLineWidth(strokeWidth)
	} else {
		pdf.SetLineWidth(0.2)
	}
}

func parseColorRGB(color string) (int, int, int) {
	color = strings.TrimSpace(strings.ToLower(color))

	// Named colors
	switch color {
	case "black":
		return 0, 0, 0
	case "white":
		return 255, 255, 255
	case "red":
		return 255, 0, 0
	case "green":
		return 0, 128, 0
	case "blue":
		return 0, 0, 255
	case "yellow":
		return 255, 255, 0
	case "cyan", "aqua":
		return 0, 255, 255
	case "magenta", "fuchsia":
		return 255, 0, 255
	case "gray", "grey":
		return 128, 128, 128
	case "orange":
		return 255, 165, 0
	case "purple":
		return 128, 0, 128
	case "navy":
		return 0, 0, 128
	case "teal":
		return 0, 128, 128
	case "silver":
		return 192, 192, 192
	case "maroon":
		return 128, 0, 0
	case "olive":
		return 128, 128, 0
	case "lime":
		return 0, 255, 0
	}

	// Hex
	if strings.HasPrefix(color, "#") {
		hex := color[1:]
		switch len(hex) {
		case 3:
			r := hexVal(hex[0]) * 17
			g := hexVal(hex[1]) * 17
			b := hexVal(hex[2]) * 17
			return r, g, b
		case 6:
			r := hexVal(hex[0])*16 + hexVal(hex[1])
			g := hexVal(hex[2])*16 + hexVal(hex[3])
			b := hexVal(hex[4])*16 + hexVal(hex[5])
			return r, g, b
		}
	}

	// rgb()
	if strings.HasPrefix(color, "rgb(") {
		inner := color[4 : len(color)-1]
		parts := strings.Split(inner, ",")
		if len(parts) == 3 {
			r, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
			g, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
			b, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
			return r, g, b
		}
	}

	return 0, 0, 0
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 0
}

func parsePoints(s string) [][2]float64 {
	s = strings.ReplaceAll(s, ",", " ")
	fields := strings.Fields(s)

	var points [][2]float64
	for i := 0; i+1 < len(fields); i += 2 {
		x := parseNumber(fields[i])
		y := parseNumber(fields[i+1])
		points = append(points, [2]float64{x, y})
	}
	return points
}

// parsePath parses SVG path "d" attribute into line segments.
// Supports: M, L, H, V, Z, C (cubic bezier approximated as line)
func parsePath(d string) [][2]float64 {
	var points [][2]float64
	var curX, curY float64
	var startX, startY float64

	tokens := tokenizePath(d)
	i := 0

	for i < len(tokens) {
		cmd := tokens[i]
		i++

		switch cmd {
		case "M", "m":
			if i+1 < len(tokens) {
				x := parseNumber(tokens[i])
				y := parseNumber(tokens[i+1])
				i += 2
				if cmd == "m" {
					curX += x
					curY += y
				} else {
					curX = x
					curY = y
				}
				startX, startY = curX, curY
				points = append(points, [2]float64{curX, curY})

				// Subsequent coordinate pairs are treated as lineto
				for i+1 < len(tokens) && !isCommand(tokens[i]) {
					x = parseNumber(tokens[i])
					y = parseNumber(tokens[i+1])
					i += 2
					if cmd == "m" {
						curX += x
						curY += y
					} else {
						curX = x
						curY = y
					}
					points = append(points, [2]float64{curX, curY})
				}
			}

		case "L", "l":
			for i+1 < len(tokens) && !isCommand(tokens[i]) {
				x := parseNumber(tokens[i])
				y := parseNumber(tokens[i+1])
				i += 2
				if cmd == "l" {
					curX += x
					curY += y
				} else {
					curX = x
					curY = y
				}
				points = append(points, [2]float64{curX, curY})
			}

		case "H", "h":
			for i < len(tokens) && !isCommand(tokens[i]) {
				x := parseNumber(tokens[i])
				i++
				if cmd == "h" {
					curX += x
				} else {
					curX = x
				}
				points = append(points, [2]float64{curX, curY})
			}

		case "V", "v":
			for i < len(tokens) && !isCommand(tokens[i]) {
				y := parseNumber(tokens[i])
				i++
				if cmd == "v" {
					curY += y
				} else {
					curY = y
				}
				points = append(points, [2]float64{curX, curY})
			}

		case "C", "c":
			// Cubic bezier — approximate with endpoint
			for i+5 < len(tokens) && !isCommand(tokens[i]) {
				// Skip control points, just use endpoint
				i += 4 // skip x1,y1,x2,y2
				x := parseNumber(tokens[i])
				y := parseNumber(tokens[i+1])
				i += 2
				if cmd == "c" {
					curX += x
					curY += y
				} else {
					curX = x
					curY = y
				}
				points = append(points, [2]float64{curX, curY})
			}

		case "S", "s":
			// Smooth cubic — approximate with endpoint
			for i+3 < len(tokens) && !isCommand(tokens[i]) {
				i += 2 // skip x2, y2
				x := parseNumber(tokens[i])
				y := parseNumber(tokens[i+1])
				i += 2
				if cmd == "s" {
					curX += x
					curY += y
				} else {
					curX = x
					curY = y
				}
				points = append(points, [2]float64{curX, curY})
			}

		case "Q", "q":
			// Quadratic bezier — approximate with endpoint
			for i+3 < len(tokens) && !isCommand(tokens[i]) {
				i += 2 // skip control point
				x := parseNumber(tokens[i])
				y := parseNumber(tokens[i+1])
				i += 2
				if cmd == "q" {
					curX += x
					curY += y
				} else {
					curX = x
					curY = y
				}
				points = append(points, [2]float64{curX, curY})
			}

		case "Z", "z":
			curX = startX
			curY = startY
			points = append(points, [2]float64{curX, curY})
		}
	}

	return points
}

func tokenizePath(d string) []string {
	var tokens []string
	var current strings.Builder

	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}

	for i := 0; i < len(d); i++ {
		ch := rune(d[i])
		if unicode.IsLetter(ch) {
			flush()
			tokens = append(tokens, string(ch))
		} else if ch == ',' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			flush()
		} else if ch == '-' && current.Len() > 0 {
			flush()
			current.WriteRune(ch)
		} else {
			current.WriteRune(ch)
		}
	}
	flush()

	return tokens
}

func isCommand(s string) bool {
	if len(s) != 1 {
		return false
	}
	ch := s[0]
	return unicode.IsLetter(rune(ch))
}

func getTextContent(el *Element) string {
	if el.Attributes["_text"] != "" {
		return el.Attributes["_text"]
	}
	return ""
}

// svgParser is a simple XML-like parser for SVG content.
type svgParser struct {
	input string
	pos   int
}

func (p *svgParser) parseElement() *Element {
	p.skipWhitespace()

	// Skip XML declaration and DOCTYPE
	for p.pos < len(p.input) {
		if p.pos+1 < len(p.input) && p.input[p.pos] == '<' && p.input[p.pos+1] == '?' {
			p.skipUntil('>')
			p.pos++
			p.skipWhitespace()
			continue
		}
		if p.pos+1 < len(p.input) && p.input[p.pos] == '<' && p.input[p.pos+1] == '!' {
			p.skipUntil('>')
			p.pos++
			p.skipWhitespace()
			continue
		}
		break
	}

	if p.pos >= len(p.input) || p.input[p.pos] != '<' {
		return nil
	}
	p.pos++ // skip '<'

	// Read tag name
	tag := p.readName()
	if tag == "" {
		return nil
	}

	el := &Element{
		Tag:        strings.ToLower(tag),
		Attributes: make(map[string]string),
	}

	// Read attributes
	for p.pos < len(p.input) && p.input[p.pos] != '>' && p.input[p.pos] != '/' {
		p.skipWhitespace()
		if p.pos >= len(p.input) || p.input[p.pos] == '>' || p.input[p.pos] == '/' {
			break
		}
		name := p.readName()
		if name == "" {
			p.pos++
			continue
		}
		p.skipWhitespace()
		if p.pos < len(p.input) && p.input[p.pos] == '=' {
			p.pos++
			p.skipWhitespace()
			val := p.readAttrValue()
			el.Attributes[strings.ToLower(name)] = val
		} else {
			el.Attributes[strings.ToLower(name)] = ""
		}
	}

	// Self-closing
	if p.pos < len(p.input) && p.input[p.pos] == '/' {
		p.pos++
		if p.pos < len(p.input) && p.input[p.pos] == '>' {
			p.pos++
		}
		return el
	}

	if p.pos < len(p.input) && p.input[p.pos] == '>' {
		p.pos++
	}

	// Read children and text content
	var textContent strings.Builder
	for p.pos < len(p.input) {
		p.skipWhitespace()
		if p.pos+1 < len(p.input) && p.input[p.pos] == '<' && p.input[p.pos+1] == '/' {
			// Closing tag
			p.pos += 2
			p.skipUntil('>')
			p.pos++
			break
		}
		if p.pos < len(p.input) && p.input[p.pos] == '<' {
			child := p.parseElement()
			if child != nil {
				el.Children = append(el.Children, child)
			}
		} else {
			// Text content
			start := p.pos
			for p.pos < len(p.input) && p.input[p.pos] != '<' {
				p.pos++
			}
			textContent.WriteString(p.input[start:p.pos])
		}
	}

	if text := strings.TrimSpace(textContent.String()); text != "" {
		el.Attributes["_text"] = text
	}

	return el
}

func (p *svgParser) skipWhitespace() {
	for p.pos < len(p.input) && (p.input[p.pos] == ' ' || p.input[p.pos] == '\t' ||
		p.input[p.pos] == '\n' || p.input[p.pos] == '\r') {
		p.pos++
	}
}

func (p *svgParser) skipUntil(ch byte) {
	for p.pos < len(p.input) && p.input[p.pos] != ch {
		p.pos++
	}
}

func (p *svgParser) readName() string {
	start := p.pos
	for p.pos < len(p.input) {
		ch := p.input[p.pos]
		if unicode.IsLetter(rune(ch)) || unicode.IsDigit(rune(ch)) || ch == '-' || ch == '_' || ch == ':' {
			p.pos++
		} else {
			break
		}
	}
	return p.input[start:p.pos]
}

func (p *svgParser) readAttrValue() string {
	if p.pos >= len(p.input) {
		return ""
	}
	if p.input[p.pos] == '"' || p.input[p.pos] == '\'' {
		quote := p.input[p.pos]
		p.pos++
		start := p.pos
		for p.pos < len(p.input) && p.input[p.pos] != quote {
			p.pos++
		}
		val := p.input[start:p.pos]
		if p.pos < len(p.input) {
			p.pos++ // skip closing quote
		}
		return val
	}
	// Unquoted value
	start := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != ' ' && p.input[p.pos] != '>' && p.input[p.pos] != '/' {
		p.pos++
	}
	return p.input[start:p.pos]
}
