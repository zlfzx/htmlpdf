package htmlpdf

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateWithFuncs(t *testing.T) {
	funcs := template.FuncMap{"upper": strings.ToUpper}
	tmpl, err := NewTemplate(NewDefault(), "inv", `<p>{{upper .Name}}</p>`, funcs)
	if err != nil {
		t.Fatalf("NewTemplate: %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Render(map[string]string{"Name": "acme"}, &buf); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) {
		t.Error("output is not a PDF")
	}

	// AddFunc replaces the implementation of a declared function.
	var got string
	tmpl.AddFunc("upper", func(s string) string { got = s; return s })
	buf.Reset()
	if err := tmpl.Render(map[string]string{"Name": "replaced"}, &buf); err != nil {
		t.Fatalf("Render after AddFunc: %v", err)
	}
	if got != "replaced" {
		t.Errorf("replacement function not called, got %q", got)
	}
}

func TestTemplateWithoutFuncsStillWorks(t *testing.T) {
	if _, err := NewTemplate(NewDefault(), "x", `<p>{{.}}</p>`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewTemplate(NewDefault(), "x", `{{undefinedFunc .}}`); err == nil {
		t.Error("expected parse error for undefined function")
	}
}

func TestTemplateFromFileWithFuncs(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.html")
	part := filepath.Join(dir, "part.html")
	os.WriteFile(main, []byte(`<p>{{shout .}}</p>{{template "part.html" .}}`), 0o644)
	os.WriteFile(part, []byte(`<p>{{shout "part"}}</p>`), 0o644)

	tmpl, err := NewTemplateFromFileWithFuncs(NewDefault(), template.FuncMap{"shout": strings.ToUpper}, main, part)
	if err != nil {
		t.Fatalf("NewTemplateFromFileWithFuncs: %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Render("hi", &buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	if _, err := NewTemplateFromFile(NewDefault(), main); err == nil {
		t.Error("expected error parsing a template that uses an undefined function")
	}
	if _, err := NewTemplateFromFileWithFuncs(NewDefault(), template.FuncMap{"shout": strings.ToUpper}); err == nil {
		t.Error("expected error with no files")
	}
}
