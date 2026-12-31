package font

import (
	"sync"

	"codeberg.org/go-pdf/fpdf"

	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fpdfFontPath locates a TTF shipped with the fpdf module, skipping the test
// when the module directory cannot be found.
func fpdfFontPath(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "codeberg.org/go-pdf/fpdf").Output()
	if err != nil {
		t.Skipf("cannot locate fpdf module: %v", err)
	}
	p := filepath.Join(strings.TrimSpace(string(out)), "font", name)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("font not available: %v", err)
	}
	return p
}

func TestUnknownFontDoesNotPoisonMeasurement(t *testing.T) {
	m := NewManager("Helvetica")
	want := m.MeasureString("Hello", "Helvetica", FontStyle{}, 12)
	if want <= 0 {
		t.Fatalf("baseline width = %v", want)
	}
	unknown := m.MeasureString("Hello", "Roboto", FontStyle{}, 12)
	if unknown != want {
		t.Errorf("unknown family should fall back to Helvetica: got %v, want %v", unknown, want)
	}
	if after := m.MeasureString("Hello", "Helvetica", FontStyle{}, 12); after != want {
		t.Errorf("measurement after unknown font = %v, want %v", after, want)
	}
}

func TestResolve(t *testing.T) {
	m := NewManager("Times")
	m.RegisterFont("Brand", "normal", "/fonts/brand.ttf")
	m.RegisterFont("Brand", "bold", "/fonts/brand-bold.ttf")

	tests := []struct {
		family       string
		bold, italic bool
		name, style  string
		custom       bool
	}{
		{"Roboto, Arial, sans-serif", false, false, "Helvetica", "", false},
		{"'Courier New', monospace", true, false, "Courier", "B", false},
		{"Roboto", false, true, "Times", "I", false}, // falls back to default family
		{"brand, serif", true, false, "brand", "B", true},
		{"Brand", true, true, "Brand", "B", true}, // no bold-italic variant registered
		{"Brand", false, true, "Brand", "", true}, // no italic variant registered
		{"", false, false, "Times", "", false},
	}
	for _, tt := range tests {
		name, style, custom := m.Resolve(tt.family, tt.bold, tt.italic)
		if name != tt.name || style != tt.style || custom != tt.custom {
			t.Errorf("Resolve(%q, %v, %v) = (%q, %q, %v), want (%q, %q, %v)",
				tt.family, tt.bold, tt.italic, name, style, custom, tt.name, tt.style, tt.custom)
		}
	}

	// Unknown default family still resolves to a core font.
	m2 := NewManager("NoSuchFont")
	if name, _, _ := m2.Resolve("AlsoMissing", false, false); name != "Helvetica" {
		t.Errorf("fallback = %q, want Helvetica", name)
	}
}

func TestCustomFontMeasurement(t *testing.T) {
	path := fpdfFontPath(t, "DejaVuSansCondensed.ttf")
	m := NewManager("Helvetica")
	m.RegisterFont("DejaVu", "normal", path)

	w := m.MeasureString("Hello World", "DejaVu", FontStyle{}, 12)
	if w <= 0 {
		t.Fatalf("custom font width = %v, want > 0", w)
	}
	// Unicode text must measure with the custom font too.
	if u := m.MeasureString("Привет", "DejaVu", FontStyle{}, 12); u <= 0 {
		t.Errorf("unicode width = %v, want > 0", u)
	}
}

func TestMissingCustomFontFileFallsBack(t *testing.T) {
	m := NewManager("Helvetica")
	m.RegisterFont("Ghost", "normal", filepath.Join(t.TempDir(), "missing.ttf"))
	want := m.MeasureString("Hello", "Helvetica", FontStyle{}, 12)
	if got := m.MeasureString("Hello", "Ghost", FontStyle{}, 12); got != want {
		t.Errorf("missing font file: got %v, want Helvetica width %v", got, want)
	}
	if got := m.MeasureString("Hello", "Helvetica", FontStyle{}, 12); got != want {
		t.Errorf("measurement after missing font = %v, want %v", got, want)
	}
}

// directWidth measures like the pre-cache implementation: select the font in
// a fresh fpdf document and call GetStringWidth on the whole string.
func directWidth(t *testing.T, name, style, text string, size float64, utf8Path string) float64 {
	t.Helper()
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	if utf8Path != "" {
		pdf.SetFontLocation("")
		pdf.AddUTF8Font(name, style, utf8Path)
	}
	pdf.SetFont(name, style, size)
	if pdf.Err() {
		t.Fatalf("SetFont: %v", pdf.Error())
	}
	return pdf.GetStringWidth(text) * 2.83465
}

func TestCachedMeasurementMatchesFpdf(t *testing.T) {
	m := NewManager("Helvetica")
	texts := []string{"Hello", "The quick brown fox jumps over the lazy dog.", "1234567890 !@#$%^&*()", "W", "iiiii", "a b"}
	sizes := []float64{7, 10.5, 12, 13.333, 36}
	for _, fam := range []string{"Helvetica", "Times", "Courier"} {
		for _, st := range []FontStyle{{}, {Bold: true}, {Italic: true}, {Bold: true, Italic: true}} {
			for _, text := range texts {
				for _, size := range sizes {
					got := m.MeasureString(text, fam, st, size)
					want := directWidth(t, fam, corePDFStyle(st.Bold, st.Italic), text, size, "")
					if got != want {
						t.Errorf("%s %+v %q @%v: got %v, want %v", fam, st, text, size, got, want)
					}
				}
			}
		}
	}
}

func TestCachedMeasurementCustomFontMatchesFpdf(t *testing.T) {
	path := fpdfFontPath(t, "DejaVuSansCondensed.ttf")
	m := NewManager("Helvetica")
	m.RegisterFont("DejaVu", "normal", path)
	for _, text := range []string{"Hello World", "Привет, мир", "Ελληνικά", "€ — “quotes”", "日本"} {
		got := m.MeasureString(text, "DejaVu", FontStyle{}, 11)
		want := directWidth(t, "dejavu", "", text, 11, path)
		if got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

func TestCoreFontMeasuresTranslatedText(t *testing.T) {
	m := NewManager("Helvetica")
	// Rendering translates to cp1252, where the em dash is a single glyph.
	got := m.MeasureString("a—b", "Helvetica", FontStyle{}, 12)
	want := directWidth(t, "Helvetica", "", "a\x97b", 12, "")
	if got != want {
		t.Errorf("em dash: got %v, want %v (cp1252 width)", got, want)
	}
}

func TestRegisterFontInvalidatesCache(t *testing.T) {
	path := fpdfFontPath(t, "DejaVuSansCondensed.ttf")
	m := NewManager("Helvetica")
	before := m.MeasureString("Hello", "Brand", FontStyle{}, 12) // falls back to Helvetica
	m.RegisterFont("Brand", "normal", path)
	after := m.MeasureString("Hello", "Brand", FontStyle{}, 12)
	if before == after {
		t.Errorf("width unchanged after registering font: %v", after)
	}
	if name, _, custom := m.Resolve("Brand", false, false); !custom || name != "Brand" {
		t.Errorf("Resolve after RegisterFont = %q, custom=%v", name, custom)
	}
}

func TestConcurrentMeasurement(t *testing.T) {
	m := NewManager("Helvetica")
	want := m.MeasureString("Hello — world é", "Times", FontStyle{Bold: true}, 12)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				fam := []string{"Times", "Helvetica", "Courier", "Unknown, serif"}[(i+j)%4]
				m.MeasureString("Hello — world é ü ß", fam, FontStyle{Bold: j%2 == 0}, 12)
				m.Resolve(fam, true, false)
			}
		}(i)
	}
	wg.Wait()
	if got := m.MeasureString("Hello — world é", "Times", FontStyle{Bold: true}, 12); got != want {
		t.Errorf("width changed under concurrency: %v vs %v", got, want)
	}
}
