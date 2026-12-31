// Package svg provides basic SVG parsing and rendering to PDF.
//
// Supported: rect (incl. rx/ry), circle, ellipse, line, polyline, polygon,
// path (all commands, including curves and arcs), text, g; the viewBox and
// preserveAspectRatio attributes; transform (matrix, translate, scale,
// rotate, skewX, skewY); inherited presentation attributes and the style
// attribute; currentColor; gradients approximated by their first stop.
package svg

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"unicode"

	"codeberg.org/go-pdf/fpdf"
	"github.com/zlfzx/htmlpdf/parser"
)

// mmPerPx converts CSS pixels (SVG user units without a viewBox) to mm.
const mmPerPx = 25.4 / 96

// mmToPt converts millimeters to points.
const mmToPt = 72 / 25.4

// Element represents a parsed SVG element.
type Element struct {
	Tag        string
	Attributes map[string]string
	Children   []*Element
}

// SVG represents a parsed SVG document with dimensions.
type SVG struct {
	Width      float64    // width attribute in user units (px); 0 if absent
	Height     float64    // height attribute in user units (px); 0 if absent
	ViewBox    [4]float64 // minX, minY, width, height
	HasViewBox bool
	// PreserveAspectRatio is the raw preserveAspectRatio attribute
	// (default "xMidYMid meet").
	PreserveAspectRatio string
	Elements            []*Element
	// Root is the <svg> element itself; its presentation attributes
	// (fill, stroke, ...) are inherited by Elements.
	Root *Element
	// Color is the value of currentColor (typically the CSS color of the
	// surrounding HTML). Defaults to black.
	Color [3]int

	ids map[string]*Element
}

// Parse parses SVG content from a string. This is a simplified parser
// that handles the most common SVG elements.
func Parse(content string) (*SVG, error) {
	content = strings.TrimSpace(content)
	svg := &SVG{ids: make(map[string]*Element)}

	p := &svgParser{input: content, pos: 0}
	root := p.parseElement()
	if root == nil {
		return nil, fmt.Errorf("failed to parse SVG")
	}

	svg.Width = parseNumber(root.Attributes["width"])
	svg.Height = parseNumber(root.Attributes["height"])
	if vb, ok := ParseViewBox(root.Attributes["viewbox"]); ok {
		svg.ViewBox = vb
		svg.HasViewBox = true
	}
	svg.PreserveAspectRatio = root.Attributes["preserveaspectratio"]

	if svg.Width <= 0 {
		svg.Width = svg.ViewBox[2]
	}
	if svg.Height <= 0 {
		svg.Height = svg.ViewBox[3]
	}
	if svg.Width <= 0 {
		svg.Width = 300
	}
	if svg.Height <= 0 {
		svg.Height = 150
	}

	svg.Root = root
	svg.Elements = root.Children
	var index func(els []*Element)
	index = func(els []*Element) {
		for _, el := range els {
			if id := el.Attributes["id"]; id != "" {
				svg.ids[id] = el
			}
			index(el.Children)
		}
	}
	index(svg.Elements)
	return svg, nil
}

// ParseViewBox parses a viewBox attribute ("minX minY width height").
// It reports false unless width and height are positive.
func ParseViewBox(s string) ([4]float64, bool) {
	var vb [4]float64
	fields := strings.Fields(strings.ReplaceAll(s, ",", " "))
	if len(fields) != 4 {
		return vb, false
	}
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return vb, false
		}
		vb[i] = v
	}
	return vb, vb[2] > 0 && vb[3] > 0
}

// Render draws the SVG onto the current fpdf page in the box at (x, y) with
// the given size (all in mm). Content outside the box is clipped.
func Render(pdf *fpdf.Fpdf, svg *SVG, x, y, widthMM, heightMM float64) {
	if svg == nil || len(svg.Elements) == 0 || widthMM <= 0 || heightMM <= 0 {
		return
	}

	vb := svg.ViewBox
	if !svg.HasViewBox {
		// Without a viewBox one user unit is one CSS pixel.
		vb = [4]float64{0, 0, widthMM / mmPerPx, heightMM / mmPerPx}
	}
	ctm := viewBoxTransform(vb, svg.PreserveAspectRatio, x, y, widthMM, heightMM)

	r := &renderer{
		pdf:       pdf,
		svg:       svg,
		vb:        vb,
		translate: pdf.UnicodeTranslatorFromDescriptor(""),
	}

	pdf.ClipRect(x, y, widthMM, heightMM, false)
	defer pdf.ClipEnd()
	// Graphics state set here (line caps, colors) must not leak into the
	// surrounding HTML rendering.
	defer pdf.SetLineCapStyle("butt")
	defer pdf.SetLineJoinStyle("miter")
	defer pdf.SetDashPattern([]float64{}, 0)

	st := defaultPresentation(svg.Color)
	if svg.Root != nil {
		if rootStyle, visible := st.inherit(svg.Root); visible {
			st = rootStyle
		} else {
			return
		}
	}
	for _, el := range svg.Elements {
		r.renderElement(el, ctm, st)
	}
}

// viewBoxTransform maps viewBox user units onto the viewport box in mm,
// honoring preserveAspectRatio (align + meet/slice, or none).
func viewBoxTransform(vb [4]float64, par string, x, y, w, h float64) matrix {
	sx := w / vb[2]
	sy := h / vb[3]

	fields := strings.Fields(strings.ToLower(par))
	align, meetOrSlice := "xmidymid", "meet"
	if len(fields) > 0 && fields[0] == "defer" {
		fields = fields[1:]
	}
	if len(fields) > 0 {
		align = fields[0]
	}
	if len(fields) > 1 {
		meetOrSlice = fields[1]
	}

	tx, ty := x, y
	if align != "none" {
		s := math.Min(sx, sy)
		if meetOrSlice == "slice" {
			s = math.Max(sx, sy)
		}
		sx, sy = s, s
		extraX := w - vb[2]*s
		extraY := h - vb[3]*s
		switch {
		case strings.HasPrefix(align, "xmid"):
			tx += extraX / 2
		case strings.HasPrefix(align, "xmax"):
			tx += extraX
		}
		switch {
		case strings.HasSuffix(align, "ymid"):
			ty += extraY / 2
		case strings.HasSuffix(align, "ymax"):
			ty += extraY
		}
	}
	return matrix{sx, 0, 0, sy, tx - vb[0]*sx, ty - vb[1]*sy}
}

// --- presentation attributes -------------------------------------------

// presentation holds the inherited SVG presentation attributes.
type presentation struct {
	fill        string
	stroke      string
	strokeWidth float64
	fillRule    string
	lineCap     string
	lineJoin    string
	fontSize    float64
	fontWeight  string
	fontStyle   string
	textAnchor  string
	color       [3]int
}

func defaultPresentation(color [3]int) presentation {
	return presentation{
		fill:        "black",
		stroke:      "none",
		strokeWidth: 1,
		fillRule:    "nonzero",
		lineCap:     "butt",
		lineJoin:    "miter",
		fontSize:    16,
		fontWeight:  "normal",
		fontStyle:   "normal",
		textAnchor:  "start",
		color:       color,
	}
}

// inherit applies el's presentation attributes and style attribute on top
// of the parent's values. It reports false if the element is not displayed.
func (p presentation) inherit(el *Element) (presentation, bool) {
	props := make(map[string]string)
	for _, name := range []string{"fill", "stroke", "stroke-width", "fill-rule", "stroke-linecap",
		"stroke-linejoin", "font-size", "font-weight", "font-style", "text-anchor", "color", "display", "visibility"} {
		if v, ok := el.Attributes[name]; ok {
			props[name] = strings.TrimSpace(v)
		}
	}
	// The style attribute overrides presentation attributes.
	for _, decl := range strings.Split(el.Attributes["style"], ";") {
		if k, v, ok := strings.Cut(decl, ":"); ok {
			props[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}

	if props["display"] == "none" {
		return p, false
	}
	if v := props["visibility"]; v == "hidden" || v == "collapse" {
		return p, false
	}
	if v, ok := props["color"]; ok {
		if r, g, b, _, ok := parser.ParseColorOK(v); ok {
			p.color = [3]int{r, g, b}
		}
	}
	if v, ok := props["fill"]; ok && v != "inherit" {
		p.fill = v
	}
	if v, ok := props["stroke"]; ok && v != "inherit" {
		p.stroke = v
	}
	if v, ok := props["stroke-width"]; ok {
		if w := parseNumber(v); w >= 0 {
			p.strokeWidth = w
		}
	}
	if v, ok := props["fill-rule"]; ok {
		p.fillRule = v
	}
	if v, ok := props["stroke-linecap"]; ok {
		p.lineCap = v
	}
	if v, ok := props["stroke-linejoin"]; ok {
		p.lineJoin = v
	}
	if v, ok := props["font-size"]; ok {
		if fs := parseNumber(v); fs > 0 {
			p.fontSize = fs
		}
	}
	if v, ok := props["font-weight"]; ok {
		p.fontWeight = v
	}
	if v, ok := props["font-style"]; ok {
		p.fontStyle = v
	}
	if v, ok := props["text-anchor"]; ok {
		p.textAnchor = v
	}
	return p, true
}

// resolvePaint resolves an SVG paint value. ok is false for "none" or an
// unusable value.
func (r *renderer) resolvePaint(value string, st presentation) (rgb [3]int, ok bool) {
	v := strings.TrimSpace(value)
	lower := strings.ToLower(v)
	switch {
	case lower == "" || lower == "none" || lower == "transparent":
		return rgb, false
	case lower == "currentcolor":
		return st.color, true
	case strings.HasPrefix(lower, "url("):
		// url(#id) [fallback]
		end := strings.IndexByte(v, ')')
		if end < 0 {
			return rgb, false
		}
		ref := strings.Trim(strings.TrimSpace(v[4:end]), `"'`)
		if c, found := r.gradientColor(strings.TrimPrefix(ref, "#")); found {
			return c, true
		}
		if fallback := strings.TrimSpace(v[end+1:]); fallback != "" {
			return r.resolvePaint(fallback, st)
		}
		return rgb, false
	}
	if cr, cg, cb, a, ok := parser.ParseColorOK(v); ok {
		if a == 0 {
			return rgb, false
		}
		return [3]int{cr, cg, cb}, true
	}
	// Unknown paint: keep the historical behavior of painting black.
	return [3]int{0, 0, 0}, true
}

// gradientColor approximates a gradient by its first stop color.
func (r *renderer) gradientColor(id string) ([3]int, bool) {
	el := r.svg.ids[id]
	if el == nil || (el.Tag != "lineargradient" && el.Tag != "radialgradient") {
		return [3]int{}, false
	}
	for _, stop := range el.Children {
		if stop.Tag != "stop" {
			continue
		}
		color := stop.Attributes["stop-color"]
		for _, decl := range strings.Split(stop.Attributes["style"], ";") {
			if k, v, ok := strings.Cut(decl, ":"); ok && strings.TrimSpace(k) == "stop-color" {
				color = strings.TrimSpace(v)
			}
		}
		if color == "" {
			color = "black"
		}
		if cr, cg, cb, _, ok := parser.ParseColorOK(color); ok {
			return [3]int{cr, cg, cb}, true
		}
		return [3]int{}, false
	}
	// A gradient may inherit its stops from another via href.
	href := el.Attributes["href"]
	if href == "" {
		href = el.Attributes["xlink:href"]
	}
	if strings.HasPrefix(href, "#") && href[1:] != id {
		return r.gradientColor(href[1:])
	}
	return [3]int{}, false
}

// --- rendering ---------------------------------------------------------

type renderer struct {
	pdf       *fpdf.Fpdf
	svg       *SVG
	vb        [4]float64
	translate func(string) string
	depth     int
}

const maxRenderDepth = 64

func (r *renderer) renderElement(el *Element, parent matrix, parentStyle presentation) {
	st, visible := parentStyle.inherit(el)
	if !visible {
		return
	}
	ctm := parent
	if t, ok := el.Attributes["transform"]; ok {
		ctm = parent.mul(parseTransform(t))
	}

	switch el.Tag {
	case "g", "a", "switch":
		if r.depth >= maxRenderDepth {
			return
		}
		r.depth++
		for _, child := range el.Children {
			r.renderElement(child, ctm, st)
		}
		r.depth--
	case "rect":
		r.drawPath(rectPath(r.length(el, "x", 'x'), r.length(el, "y", 'y'),
			r.length(el, "width", 'x'), r.length(el, "height", 'y'),
			r.lengthOr(el, "rx", 'x', -1), r.lengthOr(el, "ry", 'y', -1)), ctm, st, true)
	case "circle":
		rad := r.length(el, "r", 'r')
		r.drawPath(ellipsePath(r.length(el, "cx", 'x'), r.length(el, "cy", 'y'), rad, rad), ctm, st, true)
	case "ellipse":
		r.drawPath(ellipsePath(r.length(el, "cx", 'x'), r.length(el, "cy", 'y'),
			r.length(el, "rx", 'x'), r.length(el, "ry", 'y')), ctm, st, true)
	case "line":
		p := path{
			{op: 'M', pts: []point{{r.length(el, "x1", 'x'), r.length(el, "y1", 'y')}}},
			{op: 'L', pts: []point{{r.length(el, "x2", 'x'), r.length(el, "y2", 'y')}}},
		}
		st.fill = "none" // lines are never filled
		r.drawPath(p, ctm, st, false)
	case "polyline", "polygon":
		r.drawPath(polyPath(el.Attributes["points"], el.Tag == "polygon"), ctm, st, true)
	case "path":
		r.drawPath(parsePath(el.Attributes["d"]), ctm, st, true)
	case "text":
		r.renderText(el, ctm, st)
	}
	// defs, symbol, clipPath, mask, gradients, title, desc, style, use,
	// image, foreignObject and unknown elements are not rendered.
}

// length reads a length attribute in user units. Percentages resolve
// against the viewBox width ('x'), height ('y') or normalized diagonal ('r').
func (r *renderer) length(el *Element, name string, axis byte) float64 {
	return r.lengthOr(el, name, axis, 0)
}

func (r *renderer) lengthOr(el *Element, name string, axis byte, def float64) float64 {
	v, ok := el.Attributes[name]
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	v = strings.TrimSpace(v)
	if strings.HasSuffix(v, "%") {
		pct := parseNumber(strings.TrimSuffix(v, "%")) / 100
		switch axis {
		case 'x':
			return pct * r.vb[2]
		case 'y':
			return pct * r.vb[3]
		default:
			return pct * math.Hypot(r.vb[2], r.vb[3]) / math.Sqrt2
		}
	}
	return parseNumber(v)
}

// drawPath paints p transformed by ctm using the fill and stroke in st.
func (r *renderer) drawPath(p path, ctm matrix, st presentation, fillable bool) {
	if len(p) == 0 {
		return
	}
	fillRGB, hasFill := r.resolvePaint(st.fill, st)
	strokeRGB, hasStroke := r.resolvePaint(st.stroke, st)
	hasFill = hasFill && fillable
	strokeWidth := st.strokeWidth * ctm.scale()
	if strokeWidth <= 0 {
		hasStroke = false
	}
	if !hasFill && !hasStroke {
		return
	}

	mode := ""
	if hasFill {
		mode = "F"
		r.pdf.SetFillColor(fillRGB[0], fillRGB[1], fillRGB[2])
	}
	if hasStroke {
		mode += "D"
		r.pdf.SetDrawColor(strokeRGB[0], strokeRGB[1], strokeRGB[2])
		r.pdf.SetLineWidth(strokeWidth)
		r.pdf.SetLineCapStyle(normalizeCap(st.lineCap))
		r.pdf.SetLineJoinStyle(normalizeJoin(st.lineJoin))
	}
	if hasFill && strings.EqualFold(st.fillRule, "evenodd") {
		mode += "*"
	}

	started := false
	for _, seg := range p {
		pts := make([]point, len(seg.pts))
		for i, pt := range seg.pts {
			pts[i] = ctm.apply(pt)
		}
		switch seg.op {
		case 'M':
			r.pdf.MoveTo(pts[0].x, pts[0].y)
			started = true
		case 'L':
			if started {
				r.pdf.LineTo(pts[0].x, pts[0].y)
			}
		case 'C':
			if started {
				r.pdf.CurveBezierCubicTo(pts[0].x, pts[0].y, pts[1].x, pts[1].y, pts[2].x, pts[2].y)
			}
		case 'Z':
			if started {
				r.pdf.ClosePath()
			}
		}
	}
	if started {
		r.pdf.DrawPath(mode)
	}
}

func normalizeCap(s string) string {
	switch s {
	case "round", "square":
		return s
	}
	return "butt"
}

func normalizeJoin(s string) string {
	switch s {
	case "round", "bevel":
		return s
	}
	return "miter"
}

func (r *renderer) renderText(el *Element, ctm matrix, st presentation) {
	text := getTextContent(el)
	if text == "" {
		return
	}
	fillRGB, ok := r.resolvePaint(st.fill, st)
	if !ok {
		return
	}

	style := ""
	if st.fontWeight == "bold" || st.fontWeight == "bolder" || parseNumber(st.fontWeight) >= 600 {
		style += "B"
	}
	if st.fontStyle == "italic" || st.fontStyle == "oblique" {
		style += "I"
	}
	sizePt := st.fontSize * ctm.scale() * mmToPt
	if sizePt <= 0 {
		return
	}

	text = r.translate(text)
	r.pdf.SetFont("Helvetica", style, sizePt)
	r.pdf.SetTextColor(fillRGB[0], fillRGB[1], fillRGB[2])

	pos := ctm.apply(point{r.length(el, "x", 'x'), r.length(el, "y", 'y')})
	switch st.textAnchor {
	case "middle":
		pos.x -= r.pdf.GetStringWidth(text) / 2
	case "end":
		pos.x -= r.pdf.GetStringWidth(text)
	}
	r.pdf.Text(pos.x, pos.y, text)
}

func getTextContent(el *Element) string {
	return el.Attributes["_text"]
}

// --- geometry ----------------------------------------------------------

type point struct{ x, y float64 }

// matrix is an affine transform [a b c d e f]:
// x' = a*x + c*y + e, y' = b*x + d*y + f.
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[2]*n[1],
		m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3],
		m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4],
		m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func (m matrix) apply(p point) point {
	return point{m[0]*p.x + m[2]*p.y + m[4], m[1]*p.x + m[3]*p.y + m[5]}
}

// scale returns the uniform scale factor used for stroke widths and font sizes.
func (m matrix) scale() float64 {
	return math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2]))
}

// parseTransform parses an SVG transform list. Invalid input yields the
// transforms parsed so far.
func parseTransform(s string) matrix {
	result := identity
	for {
		s = strings.TrimLeft(s, " \t\r\n,")
		open := strings.IndexByte(s, '(')
		end := strings.IndexByte(s, ')')
		if open < 0 || end < open {
			return result
		}
		name := strings.ToLower(strings.TrimSpace(s[:open]))
		args := parseNumberList(s[open+1 : end])
		s = s[end+1:]

		arg := func(i int, def float64) float64 {
			if i < len(args) {
				return args[i]
			}
			return def
		}
		var t matrix
		switch name {
		case "matrix":
			if len(args) != 6 {
				return result
			}
			t = matrix{args[0], args[1], args[2], args[3], args[4], args[5]}
		case "translate":
			t = matrix{1, 0, 0, 1, arg(0, 0), arg(1, 0)}
		case "scale":
			sx := arg(0, 1)
			t = matrix{sx, 0, 0, arg(1, sx), 0, 0}
		case "rotate":
			a := arg(0, 0) * math.Pi / 180
			cos, sin := math.Cos(a), math.Sin(a)
			t = matrix{cos, sin, -sin, cos, 0, 0}
			if len(args) == 3 {
				cx, cy := args[1], args[2]
				t = matrix{1, 0, 0, 1, cx, cy}.mul(t).mul(matrix{1, 0, 0, 1, -cx, -cy})
			}
		case "skewx":
			t = matrix{1, 0, math.Tan(arg(0, 0) * math.Pi / 180), 1, 0, 0}
		case "skewy":
			t = matrix{1, math.Tan(arg(0, 0) * math.Pi / 180), 0, 1, 0, 0}
		default:
			return result
		}
		result = result.mul(t)
	}
}

func parseNumberList(s string) []float64 {
	sc := &pathScanner{s: s}
	var nums []float64
	for {
		v, ok := sc.number()
		if !ok {
			return nums
		}
		nums = append(nums, v)
	}
}

// path is a sequence of absolute drawing operations in user units.
// op is one of 'M', 'L', 'C' (3 points), 'Z'.
type path []pathSeg

type pathSeg struct {
	op  byte
	pts []point
}

// kappa is the control-point distance for approximating a quarter circle
// with a cubic Bézier curve.
const kappa = 0.5522847498307936

func ellipsePath(cx, cy, rx, ry float64) path {
	if rx <= 0 || ry <= 0 {
		return nil
	}
	kx, ky := rx*kappa, ry*kappa
	return path{
		{op: 'M', pts: []point{{cx + rx, cy}}},
		{op: 'C', pts: []point{{cx + rx, cy + ky}, {cx + kx, cy + ry}, {cx, cy + ry}}},
		{op: 'C', pts: []point{{cx - kx, cy + ry}, {cx - rx, cy + ky}, {cx - rx, cy}}},
		{op: 'C', pts: []point{{cx - rx, cy - ky}, {cx - kx, cy - ry}, {cx, cy - ry}}},
		{op: 'C', pts: []point{{cx + kx, cy - ry}, {cx + rx, cy - ky}, {cx + rx, cy}}},
		{op: 'Z'},
	}
}

// rectPath builds a rectangle; rx/ry < 0 means "not specified".
func rectPath(x, y, w, h, rx, ry float64) path {
	if w <= 0 || h <= 0 {
		return nil
	}
	// SVG: a missing rx/ry takes the other's value; both clamp to half size.
	if rx < 0 && ry < 0 {
		rx, ry = 0, 0
	} else if rx < 0 {
		rx = ry
	} else if ry < 0 {
		ry = rx
	}
	rx = math.Min(rx, w/2)
	ry = math.Min(ry, h/2)
	if rx <= 0 || ry <= 0 {
		return path{
			{op: 'M', pts: []point{{x, y}}},
			{op: 'L', pts: []point{{x + w, y}}},
			{op: 'L', pts: []point{{x + w, y + h}}},
			{op: 'L', pts: []point{{x, y + h}}},
			{op: 'Z'},
		}
	}
	kx, ky := rx*kappa, ry*kappa
	return path{
		{op: 'M', pts: []point{{x + rx, y}}},
		{op: 'L', pts: []point{{x + w - rx, y}}},
		{op: 'C', pts: []point{{x + w - rx + kx, y}, {x + w, y + ry - ky}, {x + w, y + ry}}},
		{op: 'L', pts: []point{{x + w, y + h - ry}}},
		{op: 'C', pts: []point{{x + w, y + h - ry + ky}, {x + w - rx + kx, y + h}, {x + w - rx, y + h}}},
		{op: 'L', pts: []point{{x + rx, y + h}}},
		{op: 'C', pts: []point{{x + rx - kx, y + h}, {x, y + h - ry + ky}, {x, y + h - ry}}},
		{op: 'L', pts: []point{{x, y + ry}}},
		{op: 'C', pts: []point{{x, y + ry - ky}, {x + rx - kx, y}, {x + rx, y}}},
		{op: 'Z'},
	}
}

func polyPath(points string, closed bool) path {
	nums := parseNumberList(points)
	if len(nums) < 4 {
		return nil
	}
	p := path{{op: 'M', pts: []point{{nums[0], nums[1]}}}}
	for i := 2; i+1 < len(nums); i += 2 {
		p = append(p, pathSeg{op: 'L', pts: []point{{nums[i], nums[i+1]}}})
	}
	if closed {
		p = append(p, pathSeg{op: 'Z'})
	}
	return p
}

// parsePath parses SVG path data into absolute M/L/C/Z operations.
// All commands are supported. Parsing stops at the first error, rendering
// the path up to that point, as the SVG specification requires.
func parsePath(d string) path {
	sc := &pathScanner{s: d}
	var p path
	var cur, start point
	var lastCtrl point // last control point for S/T reflection
	var prevCmd byte

	var cmd byte
	for {
		sc.skipSeparators()
		if sc.done() {
			break
		}
		if c := sc.s[sc.i]; isPathCommand(c) {
			if prevCmd == 0 && c != 'M' && c != 'm' {
				return nil // path data must begin with a moveto
			}
			cmd = c
			sc.i++
		} else if cmd == 0 || cmd == 'Z' || cmd == 'z' {
			break // numbers without a command
		} else if cmd == 'M' {
			cmd = 'L' // implicit lineto after moveto
		} else if cmd == 'm' {
			cmd = 'l'
		}

		rel := cmd >= 'a'
		upper := cmd &^ 0x20
		abs := func(x, y float64) point {
			if rel {
				return point{cur.x + x, cur.y + y}
			}
			return point{x, y}
		}

		switch upper {
		case 'Z':
			p = append(p, pathSeg{op: 'Z'})
			cur = start
		case 'M', 'L':
			x, ok1 := sc.number()
			y, ok2 := sc.number()
			if !ok1 || !ok2 {
				return p
			}
			cur = abs(x, y)
			if upper == 'M' {
				start = cur
				p = append(p, pathSeg{op: 'M', pts: []point{cur}})
			} else {
				p = append(p, pathSeg{op: 'L', pts: []point{cur}})
			}
		case 'H':
			x, ok := sc.number()
			if !ok {
				return p
			}
			if rel {
				x += cur.x
			}
			cur = point{x, cur.y}
			p = append(p, pathSeg{op: 'L', pts: []point{cur}})
		case 'V':
			y, ok := sc.number()
			if !ok {
				return p
			}
			if rel {
				y += cur.y
			}
			cur = point{cur.x, y}
			p = append(p, pathSeg{op: 'L', pts: []point{cur}})
		case 'C':
			n, ok := sc.numbers(6)
			if !ok {
				return p
			}
			c1, c2, end := abs(n[0], n[1]), abs(n[2], n[3]), abs(n[4], n[5])
			p = append(p, pathSeg{op: 'C', pts: []point{c1, c2, end}})
			lastCtrl, cur = c2, end
		case 'S':
			n, ok := sc.numbers(4)
			if !ok {
				return p
			}
			c1 := cur
			if prev := prevCmd &^ 0x20; prev == 'C' || prev == 'S' {
				c1 = point{2*cur.x - lastCtrl.x, 2*cur.y - lastCtrl.y}
			}
			c2, end := abs(n[0], n[1]), abs(n[2], n[3])
			p = append(p, pathSeg{op: 'C', pts: []point{c1, c2, end}})
			lastCtrl, cur = c2, end
		case 'Q', 'T':
			var q, end point
			if upper == 'Q' {
				n, ok := sc.numbers(4)
				if !ok {
					return p
				}
				q, end = abs(n[0], n[1]), abs(n[2], n[3])
			} else {
				n, ok := sc.numbers(2)
				if !ok {
					return p
				}
				q = cur
				if prev := prevCmd &^ 0x20; prev == 'Q' || prev == 'T' {
					q = point{2*cur.x - lastCtrl.x, 2*cur.y - lastCtrl.y}
				}
				end = abs(n[0], n[1])
			}
			// Elevate the quadratic curve to a cubic one.
			c1 := point{cur.x + 2.0/3*(q.x-cur.x), cur.y + 2.0/3*(q.y-cur.y)}
			c2 := point{end.x + 2.0/3*(q.x-end.x), end.y + 2.0/3*(q.y-end.y)}
			p = append(p, pathSeg{op: 'C', pts: []point{c1, c2, end}})
			lastCtrl, cur = q, end
		case 'A':
			n, ok := sc.numbers(3)
			if !ok {
				return p
			}
			large, ok1 := sc.flag()
			sweep, ok2 := sc.flag()
			xy, ok3 := sc.numbers(2)
			if !ok1 || !ok2 || !ok3 {
				return p
			}
			end := abs(xy[0], xy[1])
			p = append(p, arcToBeziers(cur, end, n[0], n[1], n[2], large, sweep)...)
			cur = end
		}
		prevCmd = cmd
	}
	return p
}

func isPathCommand(c byte) bool {
	return strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", c) >= 0
}

// arcToBeziers converts an SVG elliptical arc to cubic Bézier segments
// (SVG 1.1 implementation notes, F.6.5 and F.6.6).
func arcToBeziers(p0, p1 point, rx, ry, angleDeg float64, largeArc, sweep bool) path {
	if p0 == p1 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return path{{op: 'L', pts: []point{p1}}}
	}
	phi := angleDeg * math.Pi / 180
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)

	dx, dy := (p0.x-p1.x)/2, (p0.y-p1.y)/2
	x1p := cosPhi*dx + sinPhi*dy
	y1p := -sinPhi*dx + cosPhi*dy

	// Scale up radii that are too small.
	if lambda := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); lambda > 1 {
		s := math.Sqrt(lambda)
		rx, ry = rx*s, ry*s
	}

	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den != 0 && num > 0 {
		coef = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := -coef * ry * x1p / rx
	cx := cosPhi*cxp - sinPhi*cyp + (p0.x+p1.x)/2
	cy := sinPhi*cxp + cosPhi*cyp + (p0.y+p1.y)/2

	angle := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	theta1 := angle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	delta := angle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	} else if sweep && delta < 0 {
		delta += 2 * math.Pi
	}

	segments := int(math.Ceil(math.Abs(delta) / (math.Pi / 2)))
	if segments < 1 {
		segments = 1
	}
	step := delta / float64(segments)
	t := 4.0 / 3 * math.Tan(step/4)

	ellipsePoint := func(theta float64) (point, point) {
		cos, sin := math.Cos(theta), math.Sin(theta)
		pt := point{
			cx + rx*cos*cosPhi - ry*sin*sinPhi,
			cy + rx*cos*sinPhi + ry*sin*cosPhi,
		}
		deriv := point{
			-rx*sin*cosPhi - ry*cos*sinPhi,
			-rx*sin*sinPhi + ry*cos*cosPhi,
		}
		return pt, deriv
	}

	var out path
	theta := theta1
	from, dFrom := ellipsePoint(theta)
	for i := 0; i < segments; i++ {
		to, dTo := ellipsePoint(theta + step)
		if i == segments-1 {
			to = p1 // avoid accumulated floating point drift
		}
		out = append(out, pathSeg{op: 'C', pts: []point{
			{from.x + t*dFrom.x, from.y + t*dFrom.y},
			{to.x - t*dTo.x, to.y - t*dTo.y},
			to,
		}})
		theta += step
		from, dFrom = to, dTo
	}
	return out
}

// pathScanner reads numbers and flags from SVG path data and number lists.
type pathScanner struct {
	s string
	i int
}

func (sc *pathScanner) done() bool { return sc.i >= len(sc.s) }

func (sc *pathScanner) skipSeparators() {
	for sc.i < len(sc.s) {
		switch sc.s[sc.i] {
		case ' ', '\t', '\n', '\r', '\f', ',':
			sc.i++
		default:
			return
		}
	}
}

// number reads one number such as "-1.5", ".5", "1e-3". Numbers may follow
// each other without separators ("1.5.5" is 1.5 then .5; "1-2" is 1 then -2).
func (sc *pathScanner) number() (float64, bool) {
	sc.skipSeparators()
	start := sc.i
	j := sc.i
	if j < len(sc.s) && (sc.s[j] == '+' || sc.s[j] == '-') {
		j++
	}
	digits := 0
	for j < len(sc.s) && sc.s[j] >= '0' && sc.s[j] <= '9' {
		j++
		digits++
	}
	if j < len(sc.s) && sc.s[j] == '.' {
		j++
		for j < len(sc.s) && sc.s[j] >= '0' && sc.s[j] <= '9' {
			j++
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	if j < len(sc.s) && (sc.s[j] == 'e' || sc.s[j] == 'E') {
		k := j + 1
		if k < len(sc.s) && (sc.s[k] == '+' || sc.s[k] == '-') {
			k++
		}
		expDigits := 0
		for k < len(sc.s) && sc.s[k] >= '0' && sc.s[k] <= '9' {
			k++
			expDigits++
		}
		if expDigits > 0 {
			j = k
		}
	}
	v, err := strconv.ParseFloat(sc.s[start:j], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	sc.i = j
	return v, true
}

func (sc *pathScanner) numbers(n int) ([]float64, bool) {
	out := make([]float64, n)
	for k := range out {
		v, ok := sc.number()
		if !ok {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

// flag reads an arc flag, which is a single '0' or '1' that may be
// immediately followed by the next value ("a1 1 0 01 1 1").
func (sc *pathScanner) flag() (bool, bool) {
	sc.skipSeparators()
	if sc.i < len(sc.s) && (sc.s[sc.i] == '0' || sc.s[sc.i] == '1') {
		v := sc.s[sc.i] == '1'
		sc.i++
		return v, true
	}
	return false, false
}

// parseNumber parses a number, ignoring a trailing unit (px, pt, mm, ...).
func parseNumber(s string) float64 {
	sc := &pathScanner{s: strings.TrimSpace(s)}
	v, _ := sc.number()
	return v
}

// parseColorRGB parses an SVG paint color. Unrecognized values fall back to black.
func parseColorRGB(color string) (int, int, int) {
	r, g, b, _, ok := parser.ParseColorOK(color)
	if !ok {
		return 0, 0, 0
	}
	return r, g, b
}

// --- XML parsing -------------------------------------------------------

// maxParseDepth bounds element nesting in the hand-written parser.
const maxParseDepth = 256

// svgParser is a simple XML-like parser for SVG content.
type svgParser struct {
	input string
	pos   int
	depth int
}

func (p *svgParser) parseElement() *Element {
	p.skipWhitespace()

	// Skip XML declaration, comments and DOCTYPE
	for p.pos < len(p.input) {
		if p.pos+1 < len(p.input) && p.input[p.pos] == '<' && (p.input[p.pos+1] == '?' || p.input[p.pos+1] == '!') {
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
			el.Attributes[strings.ToLower(name)] = html.UnescapeString(p.readAttrValue())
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
			start := p.pos
			var child *Element
			if p.depth < maxParseDepth {
				p.depth++
				child = p.parseElement()
				p.depth--
			}
			if child != nil {
				el.Children = append(el.Children, child)
			} else if p.pos == start {
				p.pos++ // guarantee progress on malformed input
			}
		} else {
			start := p.pos
			for p.pos < len(p.input) && p.input[p.pos] != '<' {
				p.pos++
			}
			textContent.WriteString(p.input[start:p.pos])
		}
	}

	if text := strings.TrimSpace(html.UnescapeString(textContent.String())); text != "" {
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
