package parser

import (
	"testing"
)

func TestParseColor(t *testing.T) {
	tests := []struct {
		input   string
		r, g, b int
		a       int
	}{
		{"red", 255, 0, 0, 255},
		{"blue", 0, 0, 255, 255},
		{"green", 0, 128, 0, 255},
		{"black", 0, 0, 0, 255},
		{"white", 255, 255, 255, 255},
		{"#fff", 255, 255, 255, 255},
		{"#000", 0, 0, 0, 255},
		{"#f00", 255, 0, 0, 255},
		{"#ff0000", 255, 0, 0, 255},
		{"#00ff00", 0, 255, 0, 255},
		{"#336699", 51, 102, 153, 255},
		{"rgb(255, 0, 0)", 255, 0, 0, 255},
		{"rgb(0, 128, 255)", 0, 128, 255, 255},
		{"rgba(255, 0, 0, 0.5)", 255, 0, 0, 127},
		{"rgba(0,0,0,1)", 0, 0, 0, 255},
		{"unknown", 0, 0, 0, 255}, // defaults to black
		{"", 0, 0, 0, 255},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			r, g, b, a := ParseColor(tt.input)
			if r != tt.r || g != tt.g || b != tt.b || a != tt.a {
				t.Errorf("ParseColor(%q) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
					tt.input, r, g, b, a, tt.r, tt.g, tt.b, tt.a)
			}
		})
	}
}

func TestParseCSS_BasicRule(t *testing.T) {
	css := `p { color: red; font-size: 14px; }`
	sheet := ParseCSS(css)

	if len(sheet.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(sheet.Rules))
	}

	rule := sheet.Rules[0]
	if len(rule.Selectors) != 1 {
		t.Fatalf("expected 1 selector, got %d", len(rule.Selectors))
	}
	if rule.Selectors[0].Text != "p" {
		t.Errorf("expected selector 'p', got %q", rule.Selectors[0].Text)
	}

	if len(rule.Declarations) != 2 {
		t.Fatalf("expected 2 declarations, got %d", len(rule.Declarations))
	}
	if rule.Declarations[0].Property != "color" || rule.Declarations[0].Value != "red" {
		t.Errorf("unexpected declaration: %+v", rule.Declarations[0])
	}
	if rule.Declarations[1].Property != "font-size" || rule.Declarations[1].Value != "14px" {
		t.Errorf("unexpected declaration: %+v", rule.Declarations[1])
	}
}

func TestParseCSS_MultipleSelectors(t *testing.T) {
	css := `h1, h2, h3 { font-weight: bold; }`
	sheet := ParseCSS(css)

	if len(sheet.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(sheet.Rules))
	}
	if len(sheet.Rules[0].Selectors) != 3 {
		t.Fatalf("expected 3 selectors, got %d", len(sheet.Rules[0].Selectors))
	}
}

func TestParseCSS_Important(t *testing.T) {
	css := `p { color: red !important; }`
	sheet := ParseCSS(css)

	if len(sheet.Rules) != 1 || len(sheet.Rules[0].Declarations) != 1 {
		t.Fatal("unexpected parse result")
	}

	decl := sheet.Rules[0].Declarations[0]
	if !decl.Important {
		t.Error("expected !important to be true")
	}
	if decl.Value != "red" {
		t.Errorf("expected value 'red', got %q", decl.Value)
	}
}

func TestParseCSS_Comments(t *testing.T) {
	css := `/* comment */ p { /* inline */ color: blue; } /* end */`
	sheet := ParseCSS(css)

	if len(sheet.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(sheet.Rules))
	}
	if sheet.Rules[0].Declarations[0].Value != "blue" {
		t.Error("comment interfered with parsing")
	}
}

func TestParseCSS_AtImport(t *testing.T) {
	css := `@import "base.css"; @import url("theme.css"); p { color: red; }`
	sheet := ParseCSS(css)

	if len(sheet.Imports) != 2 {
		t.Fatalf("expected 2 imports, got %d", len(sheet.Imports))
	}
	if sheet.Imports[0] != "base.css" {
		t.Errorf("expected import 'base.css', got %q", sheet.Imports[0])
	}
	if sheet.Imports[1] != "theme.css" {
		t.Errorf("expected import 'theme.css', got %q", sheet.Imports[1])
	}
	if len(sheet.Rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(sheet.Rules))
	}
}

func TestParseCSS_AtMedia(t *testing.T) {
	css := `@media print { .no-print { display: none; } } p { color: black; }`
	sheet := ParseCSS(css)

	// @media print rules should be included
	if len(sheet.Rules) != 2 {
		t.Fatalf("expected 2 rules (1 from @media print + 1 regular), got %d", len(sheet.Rules))
	}
}

func TestParseCSS_AtMediaScreen(t *testing.T) {
	css := `@media screen { .screen-only { display: block; } } p { color: black; }`
	sheet := ParseCSS(css)

	// @media screen rules should be excluded
	if len(sheet.Rules) != 1 {
		t.Fatalf("expected 1 rule (screen ignored), got %d", len(sheet.Rules))
	}
}

func TestParseCSS_AtPage(t *testing.T) {
	css := `@page { margin: 2cm; size: A4; } p { color: red; }`
	sheet := ParseCSS(css)

	if len(sheet.PageRules) != 1 {
		t.Fatalf("expected 1 page rule, got %d", len(sheet.PageRules))
	}
	if len(sheet.PageRules[0].Declarations) != 2 {
		t.Fatalf("expected 2 declarations in @page, got %d", len(sheet.PageRules[0].Declarations))
	}
}

func TestParseInlineStyle(t *testing.T) {
	style := "color: red; font-size: 14px; margin: 10px"
	decls := ParseInlineStyle(style)

	if len(decls) != 3 {
		t.Fatalf("expected 3 declarations, got %d", len(decls))
	}
	if decls[0].Property != "color" || decls[0].Value != "red" {
		t.Errorf("unexpected first decl: %+v", decls[0])
	}
}

func TestSelectorSpecificity(t *testing.T) {
	tests := []struct {
		selector string
		spec     [3]int
	}{
		{"p", [3]int{0, 0, 1}},
		{".class", [3]int{0, 1, 0}},
		{"#id", [3]int{1, 0, 0}},
		{"div p", [3]int{0, 0, 2}},
		{"div.class", [3]int{0, 1, 1}},
		{"#id .class p", [3]int{1, 1, 1}},
		{"*", [3]int{0, 0, 0}},
	}

	for _, tt := range tests {
		t.Run(tt.selector, func(t *testing.T) {
			css := tt.selector + " { color: red; }"
			sheet := ParseCSS(css)
			if len(sheet.Rules) == 0 || len(sheet.Rules[0].Selectors) == 0 {
				t.Fatal("failed to parse selector")
			}
			spec := sheet.Rules[0].Selectors[0].Specificity
			if spec != tt.spec {
				t.Errorf("specificity of %q = %v, want %v", tt.selector, spec, tt.spec)
			}
		})
	}
}
