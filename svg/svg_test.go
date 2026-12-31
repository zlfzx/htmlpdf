package svg

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"codeberg.org/go-pdf/fpdf"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func endPoint(t *testing.T, p path) point {
	t.Helper()
	for i := len(p) - 1; i >= 0; i-- {
		if n := len(p[i].pts); n > 0 {
			return p[i].pts[n-1]
		}
	}
	t.Fatal("path has no points")
	return point{}
}

func TestPathScannerNumbers(t *testing.T) {
	tests := []struct {
		in   string
		want []float64
	}{
		{"1.5.5", []float64{1.5, 0.5}},
		{"1-2-3", []float64{1, -2, -3}},
		{"1e-5 2E+2 3e2", []float64{1e-5, 200, 300}},
		{"10,20 , 30", []float64{10, 20, 30}},
		{"-.5.5", []float64{-0.5, 0.5}},
		{"5e", []float64{5}}, // dangling exponent is not part of the number
	}
	for _, tt := range tests {
		got := parseNumberList(tt.in)
		if len(got) != len(tt.want) {
			t.Errorf("parseNumberList(%q) = %v, want %v", tt.in, got, tt.want)
			continue
		}
		for i := range got {
			if !near(got[i], tt.want[i]) {
				t.Errorf("parseNumberList(%q) = %v, want %v", tt.in, got, tt.want)
			}
		}
	}
}

func TestParsePathCommands(t *testing.T) {
	tests := []struct {
		d   string
		ops string
		end point
	}{
		{"M10 10 20 20 30 10", "MLL", point{30, 10}},         // implicit lineto after M
		{"m10 10 5 5", "ML", point{15, 15}},                  // implicit relative lineto
		{"M0 0H10V10h-5v-5Z", "MLLLLZ", point{5, 5}},         // Z returns to start below
		{"M0 0C1 1 2 2 3 3S5 5 6 6", "MCC", point{6, 6}},     // smooth cubic
		{"M0 0Q5 5 10 0T20 0", "MCC", point{20, 0}},          // quadratic -> cubic
		{"M0 0c1 1 2 2 3 3 1 1 2 2 3 3", "MCC", point{6, 6}}, // repeated relative
		{"M1e1 1e1L2e1 2e1", "ML", point{20, 20}},            // exponent notation
		{"M0 0L10 10 L", "ML", point{10, 10}},                // error stops parsing
		{"M0,0L10,10z m5,5 l1,1", "MLZML", point{6, 6}},      // m after Z is relative to the subpath start
		{"M 0 0 A 10 10 0 0 1 20 0", "MCC", point{20, 0}},    // half circle = 2 quarters
		{"M0 0a10 10 0 1010 0", "MCCCC", point{10, 0}},       // compact flags "1010", large arc of ~300 degrees
		{"M0 0a5 5 0 0 0 0 0", "M", point{0, 0}},             // zero-length arc is dropped
		{"M0 0A0 5 0 0 1 10 0", "ML", point{10, 0}},          // zero radius -> line
		{"L10 10", "", point{}},                              // must start with moveto
	}
	for _, tt := range tests {
		p := parsePath(tt.d)
		var ops strings.Builder
		for _, seg := range p {
			ops.WriteByte(seg.op)
		}
		if ops.String() != tt.ops {
			t.Errorf("parsePath(%q) ops = %q, want %q", tt.d, ops.String(), tt.ops)
			continue
		}
		if tt.ops == "" || p[len(p)-1].op == 'Z' {
			continue
		}
		if got := endPoint(t, p); !near(got.x, tt.end.x) || !near(got.y, tt.end.y) {
			t.Errorf("parsePath(%q) end = %v, want %v", tt.d, got, tt.end)
		}
	}
}

func TestArcGeometry(t *testing.T) {
	// Half circle of radius 10 from (0,0) to (20,0), sweeping clockwise
	// (positive angle in SVG's y-down space) passes through (10, 10).
	p := arcToBeziers(point{0, 0}, point{20, 0}, 10, 10, 0, false, true)
	mid := p[0].pts[2]
	if !near(mid.x, 10) || !near(math.Abs(mid.y), 10) {
		t.Errorf("arc midpoint = %v, want (10, ±10)", mid)
	}
	// Radii too small for the endpoints are scaled up instead of failing.
	p = arcToBeziers(point{0, 0}, point{100, 0}, 1, 1, 0, false, true)
	if end := p[len(p)-1].pts[2]; !near(end.x, 100) || !near(end.y, 0) {
		t.Errorf("scaled arc end = %v", end)
	}
}

func TestParseTransform(t *testing.T) {
	tests := []struct {
		in       string
		from, to point
	}{
		{"translate(10, 20)", point{1, 1}, point{11, 21}},
		{"translate(10)", point{1, 1}, point{11, 1}},
		{"scale(2)", point{3, 4}, point{6, 8}},
		{"scale(2 3)", point{3, 4}, point{6, 12}},
		{"rotate(90)", point{1, 0}, point{0, 1}},
		{"rotate(180 5 5)", point{0, 0}, point{10, 10}},
		{"translate(10,0) scale(2)", point{1, 1}, point{12, 2}}, // applied right to left
		{"matrix(1 0 0 1 5 6)", point{0, 0}, point{5, 6}},
		{"skewX(45)", point{0, 1}, point{1, 1}},
		{"bogus(1) translate(5)", point{0, 0}, point{0, 0}},
	}
	for _, tt := range tests {
		got := parseTransform(tt.in).apply(tt.from)
		if !near(got.x, tt.to.x) || !near(got.y, tt.to.y) {
			t.Errorf("parseTransform(%q) maps %v to %v, want %v", tt.in, tt.from, got, tt.to)
		}
	}
}

func TestViewBoxTransform(t *testing.T) {
	vb := [4]float64{0, 0, 24, 24}
	tests := []struct {
		par              string
		w, h             float64
		topLeft, botRght point
	}{
		// Square viewBox in a 48x24 box: scale 1, centered horizontally.
		{"", 48, 24, point{12, 0}, point{36, 24}},
		{"xMinYMin meet", 48, 24, point{0, 0}, point{24, 24}},
		{"xMaxYMax", 48, 24, point{24, 0}, point{48, 24}},
		{"none", 48, 24, point{0, 0}, point{48, 24}},
		{"xMidYMid slice", 48, 24, point{0, -12}, point{48, 36}},
	}
	for _, tt := range tests {
		m := viewBoxTransform(vb, tt.par, 0, 0, tt.w, tt.h)
		tl, br := m.apply(point{0, 0}), m.apply(point{24, 24})
		if !near(tl.x, tt.topLeft.x) || !near(tl.y, tt.topLeft.y) || !near(br.x, tt.botRght.x) || !near(br.y, tt.botRght.y) {
			t.Errorf("%q: maps viewBox to %v-%v, want %v-%v", tt.par, tl, br, tt.topLeft, tt.botRght)
		}
	}
	// Non-zero viewBox origin is honored.
	m := viewBoxTransform([4]float64{10, 10, 10, 10}, "", 0, 0, 10, 10)
	if p := m.apply(point{10, 10}); !near(p.x, 0) || !near(p.y, 0) {
		t.Errorf("viewBox origin maps to %v, want (0,0)", p)
	}
}

func TestParseViewBox(t *testing.T) {
	if vb, ok := ParseViewBox("0 0 24 24"); !ok || vb[2] != 24 {
		t.Errorf("ParseViewBox = %v, %v", vb, ok)
	}
	if vb, ok := ParseViewBox("-5,-5,10,10"); !ok || vb[0] != -5 {
		t.Errorf("ParseViewBox comma form = %v, %v", vb, ok)
	}
	for _, bad := range []string{"", "0 0 24", "0 0 0 24", "0 0 -1 1", "a b c d"} {
		if _, ok := ParseViewBox(bad); ok {
			t.Errorf("ParseViewBox(%q) should fail", bad)
		}
	}
}

func TestResolvePaint(t *testing.T) {
	doc, err := Parse(`<svg><defs><linearGradient id="g"><stop offset="0" style="stop-color:#ff0000"/><stop offset="1" stop-color="blue"/></linearGradient>
		<linearGradient id="h" href="#g"/></defs></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	r := &renderer{svg: doc}
	st := defaultPresentation([3]int{1, 2, 3})
	tests := []struct {
		paint string
		want  [3]int
		ok    bool
	}{
		{"none", [3]int{}, false},
		{"transparent", [3]int{}, false},
		{"currentColor", [3]int{1, 2, 3}, true},
		{"url(#g)", [3]int{255, 0, 0}, true},
		{"url(#h)", [3]int{255, 0, 0}, true},
		{"url(#missing) green", [3]int{0, 128, 0}, true},
		{"url(#missing)", [3]int{}, false},
		{"rgba(0,0,0,0)", [3]int{}, false},
		{"hsl(120, 100%, 25%)", [3]int{0, 128, 0}, true},
		{"rgb(", [3]int{0, 0, 0}, true}, // malformed: historical black, no panic
	}
	for _, tt := range tests {
		got, ok := r.resolvePaint(tt.paint, st)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("resolvePaint(%q) = %v, %v; want %v, %v", tt.paint, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPresentationInheritance(t *testing.T) {
	doc, err := Parse(`<svg><g fill="red" stroke-width="3" style="stroke: blue"><rect fill="inherit"/><circle style="fill: green"/><g display="none"/></g></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	root := defaultPresentation([3]int{})
	g, _ := root.inherit(doc.Elements[0])
	if g.fill != "red" || g.stroke != "blue" || g.strokeWidth != 3 {
		t.Errorf("group presentation = %+v", g)
	}
	rect, _ := g.inherit(doc.Elements[0].Children[0])
	circle, _ := g.inherit(doc.Elements[0].Children[1])
	if rect.fill != "red" || circle.fill != "green" || circle.stroke != "blue" {
		t.Errorf("rect fill %q, circle fill %q stroke %q", rect.fill, circle.fill, circle.stroke)
	}
	if _, visible := g.inherit(doc.Elements[0].Children[2]); visible {
		t.Error("display=none element should not be visible")
	}
}

func TestParseUnescapesEntities(t *testing.T) {
	doc, err := Parse(`<svg><text x="1" data-x="a &quot;b&quot;">1 &lt; 2 &amp; 3</text></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	el := doc.Elements[0]
	if got := getTextContent(el); got != "1 < 2 & 3" {
		t.Errorf("text = %q", got)
	}
	if got := el.Attributes["data-x"]; got != `a "b"` {
		t.Errorf("attribute = %q", got)
	}
}

func TestParseDeepNestingAndGarbage(t *testing.T) {
	deep := "<svg>" + strings.Repeat("<g>", 10000) + strings.Repeat("</g>", 10000) + "</svg>"
	for _, in := range []string{deep, "<svg><<<>>></svg>", "<svg><rect", "<svg>&#xffffffff;</svg>"} {
		if _, err := Parse(in); err != nil {
			t.Logf("Parse error (acceptable): %v", err)
		}
	}
}

// renderToStream renders an SVG and returns the uncompressed page content.
func renderToStream(t *testing.T, markup string) string {
	t.Helper()
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	doc, err := Parse(markup)
	if err != nil {
		t.Fatal(err)
	}
	Render(pdf, doc, 10, 10, 50, 50)
	if pdf.Err() {
		t.Fatalf("fpdf error: %v", pdf.Error())
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestRenderEmitsCurves(t *testing.T) {
	out := renderToStream(t, `<svg viewBox="0 0 24 24"><path d="M2 12 C2 6 6 2 12 2 A10 10 0 0 1 22 12" fill="none" stroke="black"/></svg>`)
	if strings.Count(out, " c\n") < 2 {
		t.Errorf("expected Bézier curve operators in output, got:\n%s", out)
	}
	if !strings.Contains(out, " re W n") {
		t.Error("expected SVG content to be clipped to its box")
	}
}

func TestRenderTextSize(t *testing.T) {
	// 50mm box for a 100-unit viewBox: font-size 20 units = 10mm = 28.35pt.
	out := renderToStream(t, `<svg viewBox="0 0 100 100"><text x="0" y="50" font-size="20">Hi</text></svg>`)
	if !strings.Contains(out, " 28.35 Tf") {
		t.Errorf("expected 28.35pt font, got:\n%s", out)
	}
}

func TestRenderFillRuleAndTransformedStroke(t *testing.T) {
	out := renderToStream(t, `<svg viewBox="0 0 50 50"><g transform="scale(2)"><path d="M0 0L10 0L10 10Z" fill="red" fill-rule="evenodd" stroke="blue" stroke-width="1"/></g></svg>`)
	if !strings.Contains(out, "B*") {
		t.Errorf("expected even-odd fill+stroke operator, got:\n%s", out)
	}
	// 1 unit × scale(2) × 1mm/unit = 2mm = 5.67pt line width.
	if !strings.Contains(out, "5.67 w") {
		t.Errorf("expected transformed stroke width 5.67, got:\n%s", out)
	}
}

func TestRootPresentationIsInherited(t *testing.T) {
	doc, err := Parse(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"/></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	doc.Color = [3]int{255, 0, 0}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.AddPage()
	Render(pdf, doc, 0, 0, 24, 24)
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	// Stroke only, in currentColor (red).
	if !strings.Contains(out, "1.000 0.000 0.000 RG") || !strings.Contains(out, "\nS\n") || strings.Contains(out, "\nB\n") || strings.Contains(out, "\nf\n") {
		t.Errorf("expected red stroke-only circle, got:\n%s", out)
	}
}
