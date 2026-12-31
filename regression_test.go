package htmlpdf

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zlfzx/htmlpdf/font"
)

func convertOK(t *testing.T, c *Converter, html string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := c.ConvertString(html, &buf); err != nil {
		t.Fatalf("ConvertString: %v", err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) {
		t.Fatal("output is not a PDF")
	}
	return buf.Bytes()
}

func TestRegression_MalformedSVGColorDoesNotPanic(t *testing.T) {
	for _, fill := range []string{"rgb(", "rgb()", "rgb(1,2", "hsl(", "#"} {
		convertOK(t, NewDefault(), `<svg width="10" height="10"><rect width="5" height="5" fill="`+fill+`"/></svg><p>after</p>`)
	}
}

func TestRegression_CyclicImportTerminates(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.css"), []byte(`@import "b.css"; p{color:red}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.css"), []byte(`@import "a.css"; p{font-size:14pt}`), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.BasePath = dir

	done := make(chan struct{})
	go func() {
		defer close(done)
		convertOK(t, New(opts), `<link rel="stylesheet" href="a.css"><p>x</p>`)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("conversion with cyclic @import did not finish")
	}
}

func TestRegression_UnknownFontFamily(t *testing.T) {
	c := NewDefault()
	convertOK(t, c, `<p style="font-family: Roboto">unknown family</p>`)
	convertOK(t, c, `<p style="font-family: 'Open Sans', sans-serif">fallback list</p>`)

	// A bad request must not corrupt measurement for later conversions.
	got := c.fontManager.MeasureString("Hello", "Helvetica", font.FontStyle{}, 12)
	want := font.NewManager("Helvetica").MeasureString("Hello", "Helvetica", font.FontStyle{}, 12)
	if got != want || got <= 0 {
		t.Errorf("measurement after unknown font = %v, want %v", got, want)
	}
}

func TestRegression_CustomFontWithFallbackList(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "codeberg.org/go-pdf/fpdf").Output()
	if err != nil {
		t.Skipf("cannot locate fpdf module: %v", err)
	}
	path := filepath.Join(strings.TrimSpace(string(out)), "font", "DejaVuSansCondensed.ttf")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("font not available: %v", err)
	}

	c := NewDefault()
	c.RegisterFont("DejaVu", "normal", path)
	// Bold is requested but only the normal variant is registered.
	convertOK(t, c, `<p style="font-family: 'DejaVu', sans-serif"><b>Привет</b> мир</p>`)
}

func TestRegression_MissingCustomFontFileReturnsError(t *testing.T) {
	c := NewDefault()
	c.RegisterFont("Ghost", "normal", filepath.Join(t.TempDir(), "missing.ttf"))
	var buf bytes.Buffer
	err := c.ConvertString(`<p style="font-family: Ghost">x</p>`, &buf)
	if err == nil || !strings.Contains(err.Error(), "Ghost") {
		t.Errorf("expected error naming the font, got %v", err)
	}
}
