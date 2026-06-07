package main

import (
	"fmt"
	"os"

	"github.com/zlfzx/htmlpdf"
)

func main() {
	// Example 1: Feature Showcase
	generatePDF("showcase.html", "showcase.pdf", htmlpdf.Options{
		PageSize: htmlpdf.A4,
		Margin: htmlpdf.Margin{
			Top: 60, Right: 60, Bottom: 60, Left: 60,
		},
		DefaultFontFamily: "Helvetica",
		DefaultFontSize:   11,
		DPI:               96,
		EnableImages:      true,
	})

	// Example 2: Invoice
	generatePDF("invoice.html", "invoice.pdf", htmlpdf.Options{
		PageSize: htmlpdf.A4,
		Margin: htmlpdf.Margin{
			Top: 40, Right: 50, Bottom: 40, Left: 50,
		},
		DefaultFontFamily: "Helvetica",
		DefaultFontSize:   10,
		DPI:               96,
		EnableImages:      true,
	})

	// Example 3: Report
	generatePDF("report.html", "report.pdf", htmlpdf.Options{
		PageSize: htmlpdf.A4,
		Margin: htmlpdf.Margin{
			Top: 50, Right: 50, Bottom: 50, Left: 50,
		},
		DefaultFontFamily: "Helvetica",
		DefaultFontSize:   10,
		DPI:               96,
		EnableImages:      true,
	})

	// Example 4: Certificate (Landscape)
	generatePDF("certificate.html", "certificate.pdf", htmlpdf.Options{
		PageSize:    htmlpdf.A4,
		Orientation: htmlpdf.Landscape,
		Margin: htmlpdf.Margin{
			Top: 30, Right: 30, Bottom: 30, Left: 30,
		},
		DefaultFontFamily: "Times",
		DefaultFontSize:   12,
		DPI:               96,
		EnableImages:      true,
	})
}

func generatePDF(htmlFile, pdfFile string, opts htmlpdf.Options) {
	converter := htmlpdf.New(opts)

	err := converter.ConvertFile(htmlFile, pdfFile)
	if err != nil {
		fmt.Printf("Error generating %s: %v\n", pdfFile, err)
		os.Exit(1)
	}

	info, _ := os.Stat(pdfFile)
	fmt.Printf("%s generated (%d bytes)\n", pdfFile, info.Size())
}
