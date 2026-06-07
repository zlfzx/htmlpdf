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
