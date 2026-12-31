package parser

import (
	"strings"
	"testing"
)

func TestParseColorOK(t *testing.T) {
	tests := []struct {
		input      string
		r, g, b, a int
		ok         bool
	}{
		{"transparent", 0, 0, 0, 0, true},
		{"rebeccapurple", 102, 51, 153, 255, true},
		{"LightGray", 211, 211, 211, 255, true},
		{"#abcd", 170, 187, 204, 221, true},
		{"#11223380", 17, 34, 51, 128, true},
		{"rgb(255 0 0)", 255, 0, 0, 255, true},
		{"rgb(255 0 0 / 50%)", 255, 0, 0, 127, true},
		{"rgb(100%, 0%, 0%)", 255, 0, 0, 255, true},
		{"rgb(300, -5, 0)", 255, 0, 0, 255, true},
		{"hsl(0, 100%, 50%)", 255, 0, 0, 255, true},
		{"hsl(120deg 100% 25%)", 0, 128, 0, 255, true},
		{"hsla(240, 100%, 50%, 0.5)", 0, 0, 255, 127, true},
		{"none", 0, 0, 0, 0, false},
		{"url(x.png)", 0, 0, 0, 0, false},
		{"#ggg", 0, 0, 0, 0, false},
		{"#12345", 0, 0, 0, 0, false},
		{"rgb(", 0, 0, 0, 0, false},
		{"rgb()", 0, 0, 0, 0, false},
		{"rgb(1,2)", 0, 0, 0, 0, false},
		{"hsl(0, 50, 50)", 0, 0, 0, 0, false},
		{"", 0, 0, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			r, g, b, a, ok := ParseColorOK(tt.input)
			if ok != tt.ok || r != tt.r || g != tt.g || b != tt.b || a != tt.a {
				t.Errorf("ParseColorOK(%q) = (%d,%d,%d,%d,%v), want (%d,%d,%d,%d,%v)",
					tt.input, r, g, b, a, ok, tt.r, tt.g, tt.b, tt.a, tt.ok)
			}
		})
	}
}

func TestSplitTopLevel(t *testing.T) {
	got := SplitTopLevel("1px  solid rgb(0, 0, 0) url(a b.png)")
	want := []string{"1px", "solid", "rgb(0, 0, 0)", "url(a b.png)"}
	if len(got) != len(want) {
		t.Fatalf("SplitTopLevel = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SplitTopLevel = %q, want %q", got, want)
		}
	}
}

func TestResolveImports_Cycle(t *testing.T) {
	calls := 0
	loader := func(url string) (string, error) {
		calls++
		return `@import "a.css"; p { color: red; }`, nil
	}
	doc, err := ParseHTML(strings.NewReader(`<link rel="stylesheet" href="a.css"><p>x</p>`))
	if err != nil {
		t.Fatal(err)
	}
	sheets := ExtractStylesWithLoader(doc, loader, "")
	if calls != 1 {
		t.Errorf("self-importing stylesheet loaded %d times, want 1", calls)
	}
	if len(sheets) != 1 {
		t.Errorf("got %d sheets, want 1", len(sheets))
	}
}

func TestResolveImports_Bounded(t *testing.T) {
	// Every stylesheet imports two new, distinct URLs: without limits this
	// grows exponentially and never terminates.
	calls := 0
	loader := func(url string) (string, error) {
		calls++
		return `@import "./` + url + `"; @import ".//` + url + `";`, nil
	}
	doc, err := ParseHTML(strings.NewReader(`<style>@import "a.css";</style><p>x</p>`))
	if err != nil {
		t.Fatal(err)
	}
	ExtractStylesWithLoader(doc, loader, "")
	if calls > maxImports {
		t.Errorf("loader called %d times, want <= %d", calls, maxImports)
	}
}
