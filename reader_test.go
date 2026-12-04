package parserails

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestReadDocumentDispatch(t *testing.T) {
	html := []byte(`<html><body><article><p>hello world</p></article></body></html>`)
	if doc, err := ReadDocument(html, FormatHTML); err != nil || !strings.Contains(doc.Text(), "hello world") {
		t.Errorf("html: %v %q", err, text(doc))
	}
	csv := []byte("a,b\n1,2\n")
	if doc, err := ReadDocument(csv, FormatCSV); err != nil || len(doc.Blocks) != 1 {
		t.Errorf("csv: %v", err)
	}
	if doc, err := ReadDocument([]byte("just text"), FormatText); err != nil || doc.Blocks[0].Text != "just text" {
		t.Errorf("txt: %v", err)
	}
	if _, err := ReadDocument(nil, FormatPDF); err == nil {
		t.Error("PDF is not natively readable; should error")
	}
}

func text(d *OfficeDocument) string {
	if d == nil {
		return ""
	}
	return d.Text()
}

// TestExtractReadsNewFormats guards the regression where adding FormatCSV/HTML
// made Extract return empty text for files it used to read as plain text.
func TestExtractReadsNewFormats(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("report.csv")
	_, _ = w.Write([]byte("name,score\nAda,99\n"))
	w, _ = zw.Create("page.html")
	_, _ = w.Write([]byte("<html><body><article><p>inside the archive</p></article></body></html>"))
	_ = zw.Close()

	p, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	node, err := p.Extract(context.Background(), buf.Bytes(), ExtractOptions{})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	got := map[string]string{}
	for _, c := range node.Children {
		got[c.Name] = c.Text
	}
	if !strings.Contains(got["report.csv"], "Ada") {
		t.Errorf("csv not extracted: %q", got["report.csv"])
	}
	if !strings.Contains(got["page.html"], "inside the archive") {
		t.Errorf("html not extracted: %q", got["page.html"])
	}
}
