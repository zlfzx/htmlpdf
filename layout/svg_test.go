package layout

import (
	"math"
	"strings"
	"testing"

	"github.com/zlfzx/htmlpdf/parser"
	"github.com/zlfzx/htmlpdf/style"
)

func layoutHTML(t *testing.T, html string) *Box {
	t.Helper()
	doc, err := parser.ParseHTML(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	tree := style.ComputeStyles(doc, parser.ExtractStyles(doc), style.Config{DefaultFontFamily: "Helvetica", DefaultFontSize: 12})
	return BuildLayoutTree(tree, Config{ContainerWidth: 400, ContainerHeight: 700})
}

func findBox(b *Box, typ BoxType) *Box {
	if b.Type == typ {
		return b
	}
	for _, c := range b.Children {
		if f := findBox(c, typ); f != nil {
			return f
		}
	}
	return nil
}

func TestSVGSizing(t *testing.T) {
	tests := []struct {
		name string
		html string
		w, h float64 // points
	}{
		{"width and height attributes are CSS px", `<svg width="100" height="50"></svg>`, 75, 37.5},
		{"height from viewBox ratio", `<svg width="48" viewBox="0 0 24 12"></svg>`, 36, 18},
		{"width from viewBox ratio", `<svg height="24" viewBox="0 0 48 24"></svg>`, 36, 18},
		{"viewBox only", `<svg viewBox="0 0 24 24"></svg>`, 18, 18},
		{"no size information", `<svg></svg>`, 225, 112.5},
		{"units", `<svg width="1in" height="36pt"></svg>`, 72, 36},
		{"percentage width", `<svg width="50%" viewBox="0 0 2 1"></svg>`, 200, 100},
		{"CSS width wins, ratio kept", `<svg style="width: 60pt" width="10" viewBox="0 0 2 1"></svg>`, 60, 30},
		{"CSS width and height", `<svg style="width: 60pt; height: 10pt" viewBox="0 0 2 1"></svg>`, 60, 10},
		{"constrained to container", `<svg width="1000" height="100"></svg>`, 400, 40},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := findBox(layoutHTML(t, tt.html), SVGBox)
			if box == nil {
				t.Fatal("no SVG box")
			}
			if math.Abs(box.Width-tt.w) > 0.01 || math.Abs(box.Height-tt.h) > 0.01 {
				t.Errorf("size = %.2fx%.2f, want %.2fx%.2f", box.Width, box.Height, tt.w, tt.h)
			}
		})
	}
}

func TestReconstructSVGEscapes(t *testing.T) {
	box := findBox(layoutHTML(t, `<svg viewBox="0 0 10 10"><text data-q='a"b'>1 &lt; 2 &amp; 3</text></svg>`), SVGBox)
	if box == nil {
		t.Fatal("no SVG box")
	}
	for _, want := range []string{`viewBox="0 0 10 10"`, `data-q="a&#34;b"`, `1 &lt; 2 &amp; 3`} {
		if !strings.Contains(box.SVGContent, want) {
			t.Errorf("SVGContent %q missing %q", box.SVGContent, want)
		}
	}
}
