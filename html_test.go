package parserails

import (
	"strings"
	"testing"
)

func TestReadHTMLStructure(t *testing.T) {
	src := `<!doctype html>
<html lang="en">
<head><title>My Page</title><meta name="author" content="Ada"><meta name="keywords" content="a, b"></head>
<body>
  <h1>Heading One</h1>
  <p>A paragraph with <b>bold</b> and a <a href="x">link</a>.</p>
  <h2>Sub</h2>
  <ul><li>first</li><li>second</li></ul>
  <ol><li>one</li><li>two</li></ol>
  <div>Loose text in a div.</div>
</body></html>`

	doc, err := ReadHTMLDocument([]byte(src))
	if err != nil {
		t.Fatalf("ReadHTMLDocument: %v", err)
	}
	if doc.Metadata.Title != "My Page" || doc.Metadata.Author != "Ada" || doc.Metadata.Language != "en" {
		t.Errorf("metadata: %+v", doc.Metadata)
	}
	if len(doc.Metadata.Keywords) != 2 {
		t.Errorf("keywords: %v", doc.Metadata.Keywords)
	}

	md := doc.Markdown()
	for _, want := range []string{"# Heading One", "## Sub", "bold and a link", "- first", "1. one", "Loose text in a div"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}

	// Block kinds present.
	kinds := map[BlockKind]int{}
	for _, b := range doc.Blocks {
		kinds[b.Kind]++
	}
	if kinds[BlockHeading] != 2 || kinds[BlockListItem] != 4 {
		t.Errorf("block counts: %+v", kinds)
	}
}

func TestReadHTMLTable(t *testing.T) {
	src := `<html><body><table>
	<tr><th>Name</th><th>Age</th></tr>
	<tr><td>Ada</td><td>36</td></tr>
	<tr><td>Bob</td><td>40</td></tr>
	</table></body></html>`
	doc, err := ReadHTMLDocument([]byte(src))
	if err != nil {
		t.Fatalf("ReadHTMLDocument: %v", err)
	}
	var table *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			table = &doc.Blocks[i]
		}
	}
	if table == nil {
		t.Fatal("no table block")
	}
	if len(table.Header) != 2 || table.Header[0].Text != "Name" {
		t.Errorf("header: %+v", table.Header)
	}
	if len(table.Rows) != 2 || table.Rows[1][0].Text != "Bob" {
		t.Errorf("rows: %+v", table.Rows)
	}
}

func TestHTMLFormatDetection(t *testing.T) {
	if got := Sniff([]byte("<!DOCTYPE html><html></html>")); got != FormatHTML {
		t.Errorf("doctype sniff = %s", got)
	}
	if got := Sniff([]byte("  \n<html lang=\"en\">")); got != FormatHTML {
		t.Errorf("html-tag sniff = %s", got)
	}
	if got := Detect("page.htm", nil); got != FormatHTML {
		t.Errorf("ext detect = %s", got)
	}
	// A plain XML file must not be taken for HTML.
	if got := Sniff([]byte(`<?xml version="1.0"?><root/>`)); got == FormatHTML {
		t.Error("xml should not sniff as html")
	}
}
