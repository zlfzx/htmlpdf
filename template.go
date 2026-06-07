package htmlpdf

import (
	"bytes"
	"html/template"
	"io"
)

// Template wraps Go's html/template with PDF conversion.
// This allows you to use Go templates to generate HTML and then convert to PDF.
type Template struct {
	converter *Converter
	tmpl      *template.Template
}

// NewTemplate creates a new template with the given converter and template string.
func NewTemplate(converter *Converter, name, tmplStr string) (*Template, error) {
	tmpl, err := template.New(name).Parse(tmplStr)
	if err != nil {
		return nil, err
	}
	return &Template{converter: converter, tmpl: tmpl}, nil
}

// NewTemplateFromFile creates a template from an HTML template file.
func NewTemplateFromFile(converter *Converter, filePaths ...string) (*Template, error) {
	tmpl, err := template.ParseFiles(filePaths...)
	if err != nil {
		return nil, err
	}
	return &Template{converter: converter, tmpl: tmpl}, nil
}

// AddFunc adds a template function that can be used in the template.
func (t *Template) AddFunc(name string, fn interface{}) *Template {
	t.tmpl = t.tmpl.Funcs(template.FuncMap{name: fn})
	return t
}

// Render executes the template with data and converts the result to PDF.
func (t *Template) Render(data interface{}, w io.Writer) error {
	var htmlBuf bytes.Buffer
	if err := t.tmpl.Execute(&htmlBuf, data); err != nil {
		return err
	}
	return t.converter.ConvertString(htmlBuf.String(), w)
}

// RenderToFile executes the template with data and writes PDF to a file.
func (t *Template) RenderToFile(data interface{}, outputPath string) error {
	var htmlBuf bytes.Buffer
	if err := t.tmpl.Execute(&htmlBuf, data); err != nil {
		return err
	}
	return t.converter.ConvertStringToFile(htmlBuf.String(), outputPath)
}
