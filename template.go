package htmlpdf

import (
	"bytes"
	"html/template"
	"io"
	"path/filepath"
)

// Template wraps Go's html/template with PDF conversion.
// This allows you to use Go templates to generate HTML and then convert to PDF.
type Template struct {
	converter *Converter
	tmpl      *template.Template
}

// NewTemplate creates a new template with the given converter and template string.
//
// Functions used by the template must be passed in funcs: html/template
// resolves function names while parsing, so they cannot be added afterwards.
func NewTemplate(converter *Converter, name, tmplStr string, funcs ...template.FuncMap) (*Template, error) {
	tmpl := template.New(name)
	for _, fm := range funcs {
		tmpl = tmpl.Funcs(fm)
	}
	tmpl, err := tmpl.Parse(tmplStr)
	if err != nil {
		return nil, err
	}
	return &Template{converter: converter, tmpl: tmpl}, nil
}

// NewTemplateFromFile creates a template from one or more HTML template files.
// The template is named after the first file. Use NewTemplateFromFileWithFuncs
// if the templates call custom functions.
func NewTemplateFromFile(converter *Converter, filePaths ...string) (*Template, error) {
	return NewTemplateFromFileWithFuncs(converter, nil, filePaths...)
}

// NewTemplateFromFileWithFuncs is like NewTemplateFromFile, making funcs
// available to the templates.
func NewTemplateFromFileWithFuncs(converter *Converter, funcs template.FuncMap, filePaths ...string) (*Template, error) {
	if len(funcs) == 0 {
		tmpl, err := template.ParseFiles(filePaths...)
		if err != nil {
			return nil, err
		}
		return &Template{converter: converter, tmpl: tmpl}, nil
	}
	if len(filePaths) == 0 {
		// Same error template.ParseFiles reports.
		_, err := template.ParseFiles()
		return nil, err
	}
	tmpl, err := template.New(filepath.Base(filePaths[0])).Funcs(funcs).ParseFiles(filePaths...)
	if err != nil {
		return nil, err
	}
	return &Template{converter: converter, tmpl: tmpl}, nil
}

// AddFunc replaces the implementation of a template function.
//
// Because html/template resolves function names at parse time, the name must
// already have been provided to NewTemplate or NewTemplateFromFileWithFuncs;
// AddFunc cannot introduce a new function into an already parsed template.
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
