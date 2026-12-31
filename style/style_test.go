package style

import (
	"strings"
	"testing"

	"github.com/zlfzx/htmlpdf/parser"
)

func TestParseValue(t *testing.T) {
	tests := []struct {
		input  string
		number float64
		unit   string
	}{
		{"10px", 10, "px"},
		{"12pt", 12, "pt"},
		{"1.5em", 1.5, "em"},
		{"50%", 50, "%"},
		{"2cm", 2, "cm"},
		{"10mm", 10, "mm"},
		{"0.5in", 0.5, "in"},
		{"0", 0, "px"},
		{"auto", 0, "auto"},
		{"none", 0, "px"},
		{"-5px", -5, "px"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			v := ParseValue(tt.input)
			if v.Number != tt.number {
				t.Errorf("ParseValue(%q).Number = %f, want %f", tt.input, v.Number, tt.number)
			}
			if v.Unit != tt.unit {
				t.Errorf("ParseValue(%q).Unit = %q, want %q", tt.input, v.Unit, tt.unit)
			}
		})
	}
}

func TestValueToPoints(t *testing.T) {
	tests := []struct {
		value     Value
		fontSize  float64
		container float64
		expected  float64
	}{
		{Value{Number: 12, Unit: "pt"}, 12, 500, 12},
		{Value{Number: 16, Unit: "px"}, 12, 500, 12},     // 16px * 0.75 = 12pt
		{Value{Number: 2, Unit: "em"}, 12, 500, 24},      // 2 * 12 = 24
		{Value{Number: 1, Unit: "in"}, 12, 500, 72},      // 1in = 72pt
		{Value{Number: 50, Unit: "%"}, 12, 500, 250},     // 50% of 500
		{Value{Number: 1, Unit: "cm"}, 12, 500, 28.3465}, // 1cm
		{Value{Number: 0, Unit: "auto"}, 12, 500, 0},
	}

	for _, tt := range tests {
		t.Run(tt.value.Unit, func(t *testing.T) {
			result := tt.value.ToPoints(tt.fontSize, tt.container)
			diff := result - tt.expected
			if diff < -0.01 || diff > 0.01 {
				t.Errorf("Value{%f, %q}.ToPoints(%f, %f) = %f, want %f",
					tt.value.Number, tt.value.Unit, tt.fontSize, tt.container, result, tt.expected)
			}
		})
	}
}

func TestParseFontWeight(t *testing.T) {
	tests := []struct {
		input    string
		expected int
	}{
		{"normal", 400},
		{"bold", 700},
		{"lighter", 300},
		{"bolder", 800},
		{"400", 400},
		{"700", 700},
		{"100", 100},
		{"invalid", 400},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := ParseFontWeight(tt.input)
			if result != tt.expected {
				t.Errorf("ParseFontWeight(%q) = %d, want %d", tt.input, result, tt.expected)
			}
		})
	}
}

func TestParseLineHeight(t *testing.T) {
	tests := []struct {
		input  string
		number float64
		unit   string
	}{
		{"1.5", 1.5, "em"},    // unitless = em multiplier
		{"normal", 1.4, "em"}, // default
		{"20px", 20, "px"},
		{"1.2em", 1.2, "em"},
		{"", 1.4, "em"}, // empty = default
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			v := ParseLineHeight(tt.input)
			if v.Number != tt.number || v.Unit != tt.unit {
				t.Errorf("ParseLineHeight(%q) = {%f, %q}, want {%f, %q}",
					tt.input, v.Number, v.Unit, tt.number, tt.unit)
			}
		})
	}
}

func TestComputeStyles_Inheritance(t *testing.T) {
	html := `<html><head><style>body { color: red; font-size: 14pt; }</style></head><body><p>Hello</p></body></html>`
	doc, _ := parser.ParseHTML(strings.NewReader(html))
	sheets := parser.ExtractStyles(doc)
	tree := ComputeStyles(doc, sheets, Config{DefaultFontFamily: "Helvetica", DefaultFontSize: 12})

	// Find the <p> node
	var pNode *StyledNode
	for _, child := range tree.Children {
		if child.Element != nil && child.Element.Tag == "p" {
			pNode = child
			break
		}
	}

	if pNode == nil {
		t.Fatal("could not find <p> node")
	}

	// Color should be inherited from body
	if pNode.Style.Color.R != 255 || pNode.Style.Color.G != 0 || pNode.Style.Color.B != 0 {
		t.Errorf("expected red color inherited, got %+v", pNode.Style.Color)
	}
}

func TestComputeStyles_Specificity(t *testing.T) {
	html := `<html><head><style>
		p { color: red; }
		.blue { color: blue; }
	</style></head><body><p class="blue">Hello</p></body></html>`
	doc, _ := parser.ParseHTML(strings.NewReader(html))
	sheets := parser.ExtractStyles(doc)
	tree := ComputeStyles(doc, sheets, Config{DefaultFontFamily: "Helvetica", DefaultFontSize: 12})

	// Find the <p> node
	var pNode *StyledNode
	for _, child := range tree.Children {
		if child.Element != nil && child.Element.Tag == "p" {
			pNode = child
			break
		}
	}

	if pNode == nil {
		t.Fatal("could not find <p> node")
	}

	// .blue has higher specificity than p, so color should be blue
	if pNode.Style.Color.B != 255 {
		t.Errorf("expected blue color (higher specificity), got %+v", pNode.Style.Color)
	}
}

func TestComputeStyles_DisplayNone(t *testing.T) {
	html := `<html><head><style>.hidden { display: none; }</style></head><body><p>Visible</p><p class="hidden">Hidden</p></body></html>`
	doc, _ := parser.ParseHTML(strings.NewReader(html))
	sheets := parser.ExtractStyles(doc)
	tree := ComputeStyles(doc, sheets, Config{DefaultFontFamily: "Helvetica", DefaultFontSize: 12})

	// Only visible <p> should be in the tree
	pCount := 0
	for _, child := range tree.Children {
		if child.Element != nil && child.Element.Tag == "p" {
			pCount++
		}
	}

	if pCount != 1 {
		t.Errorf("expected 1 visible <p>, got %d", pCount)
	}
}

func TestComputeStyles_InlineStyleOverride(t *testing.T) {
	html := `<html><head><style>p { color: red; }</style></head><body><p style="color: green;">Hello</p></body></html>`
	doc, _ := parser.ParseHTML(strings.NewReader(html))
	sheets := parser.ExtractStyles(doc)
	tree := ComputeStyles(doc, sheets, Config{DefaultFontFamily: "Helvetica", DefaultFontSize: 12})

	var pNode *StyledNode
	for _, child := range tree.Children {
		if child.Element != nil && child.Element.Tag == "p" {
			pNode = child
			break
		}
	}

	if pNode == nil {
		t.Fatal("could not find <p> node")
	}

	// Inline style should override stylesheet
	if pNode.Style.Color.G != 128 { // green = (0, 128, 0)
		t.Errorf("expected green color from inline style, got %+v", pNode.Style.Color)
	}
}

func findFirst(n *StyledNode, tag string) *StyledNode {
	if n.Element != nil && n.Element.Tag == tag {
		return n
	}
	for _, c := range n.Children {
		if f := findFirst(c, tag); f != nil {
			return f
		}
	}
	return nil
}

func styleOf(t *testing.T, html, tag string) ComputedStyle {
	t.Helper()
	doc, err := parser.ParseHTML(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	tree := ComputeStyles(doc, parser.ExtractStyles(doc), Config{DefaultFontFamily: "Helvetica", DefaultFontSize: 12})
	n := findFirst(tree, tag)
	if n == nil {
		t.Fatalf("no <%s> in tree", tag)
	}
	return n.Style
}

func TestBackgroundShorthandAndKeywords(t *testing.T) {
	tests := []struct {
		css  string
		want Color
	}{
		{"background: transparent", Color{0, 0, 0, 0}},
		{"background: none", Color{255, 255, 255, 0}},
		{"background: url(x.png) no-repeat", Color{255, 255, 255, 0}},
		{"background: #fff url(x.png)", Color{255, 255, 255, 255}},
		{"background: url(x.png) rgb(0, 128, 0)", Color{0, 128, 0, 255}},
		{"background-color: transparent", Color{0, 0, 0, 0}},
		{"background-color: hsl(0, 100%, 50%)", Color{255, 0, 0, 255}},
		// Invalid value is ignored, keeping the initial transparent background.
		{"background-color: bogus", Color{255, 255, 255, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.css, func(t *testing.T) {
			s := styleOf(t, `<div style="`+tt.css+`">x</div>`, "div")
			if s.BackgroundColor != tt.want {
				t.Errorf("BackgroundColor = %+v, want %+v", s.BackgroundColor, tt.want)
			}
		})
	}
}

func TestInvalidColorIsIgnored(t *testing.T) {
	s := styleOf(t, `<div style="color: red"><p style="color: notacolor">x</p></div>`, "p")
	if s.Color != (Color{255, 0, 0, 255}) {
		t.Errorf("invalid color should keep inherited red, got %+v", s.Color)
	}
}

func TestBorderShorthandColors(t *testing.T) {
	s := styleOf(t, `<div style="border: 2px dashed rgb(0, 0, 255)">x</div>`, "div")
	if s.BorderLeftColor != (Color{0, 0, 255, 255}) || s.BorderTopStyle != "dashed" || s.BorderTopWidth.Number != 2 {
		t.Errorf("unexpected border: color=%+v style=%q width=%+v", s.BorderLeftColor, s.BorderTopStyle, s.BorderTopWidth)
	}
	s = styleOf(t, `<div style="border-top: 1px solid rebeccapurple">x</div>`, "div")
	if s.BorderTopColor != (Color{102, 51, 153, 255}) || s.BorderTopWidth.Number != 1 {
		t.Errorf("unexpected border-top: color=%+v width=%+v", s.BorderTopColor, s.BorderTopWidth)
	}
}

func TestFontFamilyKeepsFallbackList(t *testing.T) {
	s := styleOf(t, `<p style="font-family: 'Open Sans', Arial ,sans-serif">x</p>`, "p")
	if s.FontFamily != "Open Sans, Arial, sans-serif" {
		t.Errorf("FontFamily = %q", s.FontFamily)
	}
}

func TestCascadeImportantOrder(t *testing.T) {
	tests := []struct {
		name string
		html string
		want Color
	}{
		{"inline beats normal sheet",
			`<style>p { color: red }</style><p style="color: blue">x</p>`, Color{0, 0, 255, 255}},
		{"important sheet beats inline",
			`<style>p { color: red !important }</style><p style="color: blue">x</p>`, Color{255, 0, 0, 255}},
		{"important inline beats important sheet",
			`<style>#a { color: red !important }</style><p id="a" style="color: blue !important">x</p>`, Color{0, 0, 255, 255}},
		{"important low specificity beats normal high specificity",
			`<style>p { color: red !important } #a.b { color: blue }</style><p id="a" class="b">x</p>`, Color{255, 0, 0, 255}},
		{"among important, specificity wins",
			`<style>#a { color: blue !important } p { color: red !important }</style><p id="a">x</p>`, Color{0, 0, 255, 255}},
		{"same specificity, later wins",
			`<style>p { color: red } p { color: blue }</style><p>x</p>`, Color{0, 0, 255, 255}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := styleOf(t, tt.html, "p").Color; got != tt.want {
				t.Errorf("Color = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPresentationalAttributesRankBelowCSS(t *testing.T) {
	s := styleOf(t, `<style>td { background-color: blue }</style><table><tr><td bgcolor="red">x</td></tr></table>`, "td")
	if s.BackgroundColor != (Color{0, 0, 255, 255}) {
		t.Errorf("stylesheet should beat bgcolor, got %+v", s.BackgroundColor)
	}
	s = styleOf(t, `<table><tr><td bgcolor="red">x</td></tr></table>`, "td")
	if s.BackgroundColor != (Color{255, 0, 0, 255}) {
		t.Errorf("bgcolor alone should apply, got %+v", s.BackgroundColor)
	}
}

func TestFontSizeResolution(t *testing.T) {
	tests := []struct {
		name string
		html string
		tag  string
		want float64
	}{
		{"em relative to parent", `<div style="font-size: 20pt"><span style="font-size: 1.5em">x</span></div>`, "span", 30},
		{"nested em compounds", `<div style="font-size: 2em"><div style="font-size: 2em"><span>x</span></div></div>`, "span", 48},
		{"UA h1 relative to parent", `<div style="font-size: 10pt"><h1>x</h1></div>`, "h1", 20},
		{"percent", `<div style="font-size: 20pt"><span style="font-size: 50%">x</span></div>`, "span", 10},
		{"rem uses html font size", `<style>html { font-size: 10pt }</style><div style="font-size: 30pt"><span style="font-size: 2rem">x</span></div>`, "span", 20},
		{"rem default root", `<span style="font-size: 2rem">x</span>`, "span", 24},
		{"larger", `<div style="font-size: 10pt"><span style="font-size: larger">x</span></div>`, "span", 12},
		{"invalid keeps parent", `<div style="font-size: 15pt"><span style="font-size: -4px">x</span></div>`, "span", 15},
		{"html font size inherited by body", `<style>html { font-size: 9pt }</style><p>x</p>`, "p", 9},
		{"px", `<p style="font-size: 16px">x</p>`, "p", 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := styleOf(t, tt.html, tt.tag)
			if s.FontSize.Unit != "pt" || s.FontSize.Number != tt.want {
				t.Errorf("FontSize = %+v, want %vpt", s.FontSize, tt.want)
			}
		})
	}
}

func TestRemLengths(t *testing.T) {
	s := styleOf(t, `<style>html { font-size: 10pt }</style><div style="font-size: 40pt; margin-left: 2rem; padding-top: 1em">x</div>`, "div")
	if s.MarginLeft != (Value{Number: 20, Unit: "pt"}) {
		t.Errorf("MarginLeft = %+v, want 20pt", s.MarginLeft)
	}
	// em lengths stay relative and are resolved against the element's own
	// font size during layout.
	if s.PaddingTop != (Value{Number: 1, Unit: "em"}) {
		t.Errorf("PaddingTop = %+v, want 1em", s.PaddingTop)
	}
}

func TestHTMLElementStylesInherit(t *testing.T) {
	s := styleOf(t, `<style>html { color: green; font-family: Times }</style><p>x</p>`, "p")
	if s.Color != (Color{0, 128, 0, 255}) || s.FontFamily != "Times" {
		t.Errorf("Color = %+v, FontFamily = %q", s.Color, s.FontFamily)
	}
}
