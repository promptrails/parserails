package parserails

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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

func TestHTMLMainContentStripsBoilerplate(t *testing.T) {
	src := `<html><body>
	  <nav><a href="/">Home</a> <a href="/about">About</a> <a href="/contact">Contact</a></nav>
	  <header><h1>Site Name</h1></header>
	  <article>
	    <h1>The Real Article</h1>
	    <p>` + strings.Repeat("This is the substantive body of the article. ", 20) + `</p>
	  </article>
	  <aside class="sidebar"><a href="/x">Related 1</a><a href="/y">Related 2</a></aside>
	  <footer>Copyright 2026</footer>
	</body></html>`

	doc, err := ReadHTMLDocument([]byte(src))
	if err != nil {
		t.Fatalf("ReadHTMLDocument: %v", err)
	}
	md := doc.Markdown()
	if !strings.Contains(md, "The Real Article") {
		t.Errorf("main content dropped:\n%s", md)
	}
	for _, chrome := range []string{"Home", "About", "Related 1", "Copyright", "Site Name"} {
		if strings.Contains(md, chrome) {
			t.Errorf("boilerplate %q not stripped:\n%s", chrome, md)
		}
	}
}

func TestHTMLFullDocumentKeepsEverything(t *testing.T) {
	src := `<html><body><nav><a href="/">Home</a></nav><article><p>Body.</p></article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	if !strings.Contains(doc.Text(), "Home") {
		t.Error("FullDocument should keep the nav")
	}
}

func TestHTMLImageInParagraphPreserved(t *testing.T) {
	src := `<html><body><article><p>Text <img src="d.png" alt="A diagram"> after.</p>` + strings.Repeat("<p>filler text here</p>", 10) + `</article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var fig *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockFigure {
			fig = &doc.Blocks[i]
		}
	}
	if fig == nil || fig.ID != "A diagram" {
		t.Errorf("image inside paragraph was lost: %+v", doc.Blocks)
	}
}

func TestHTMLNestedBlocksNotMerged(t *testing.T) {
	src := `<html><body><blockquote><p>First paragraph.</p><p>Second paragraph.</p></blockquote></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	paras := 0
	for _, b := range doc.Blocks {
		if b.Kind == BlockParagraph {
			paras++
			if strings.Contains(b.Text, "FirstSecond") || strings.Contains(b.Text, "First paragraph.Second") {
				t.Errorf("nested paragraphs merged: %q", b.Text)
			}
		}
	}
	if paras != 2 {
		t.Errorf("expected 2 paragraphs from the blockquote, got %d", paras)
	}
}

func TestHTMLInlineWhitespace(t *testing.T) {
	src := `<html><body><div>micro<strong>scope</strong>.</div></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	if len(doc.Blocks) == 0 || doc.Blocks[0].Text != "microscope." {
		t.Errorf("inline whitespace wrong: %+v", doc.Blocks)
	}
}

func TestHTMLNestedLists(t *testing.T) {
	src := `<html><body><ul><li>top<ul><li>nested</li></ul></li></ul></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var depths []int
	for _, b := range doc.Blocks {
		if b.Kind == BlockListItem {
			depths = append(depths, b.Indent)
		}
	}
	if len(depths) != 2 || depths[0] != 0 || depths[1] != 1 {
		t.Errorf("nested list depths = %v, want [0 1]", depths)
	}
}

func TestHTMLKeepLinks(t *testing.T) {
	src := `<html><body><p>See <a href="https://x.com">the site</a>.</p></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true, KeepLinks: true})
	if !strings.Contains(doc.Text(), "[the site](https://x.com)") {
		t.Errorf("link not rendered: %q", doc.Text())
	}
}

func TestHTMLKeepLinksInContainer(t *testing.T) {
	// The anchor is a direct child of the div (not wrapped in a <p>).
	src := `<html><body><div>See <a href="https://x.com">the site</a>.</div></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true, KeepLinks: true})
	if !strings.Contains(doc.Text(), "[the site](https://x.com)") {
		t.Errorf("link in a container not rendered: %q", doc.Text())
	}
}

func TestHTMLCellBlockBoundary(t *testing.T) {
	src := `<html><body><table><tr><td><p>First</p><p>Second</p></td><td>x</td></tr></table></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var tbl *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			tbl = &doc.Blocks[i]
		}
	}
	if tbl == nil {
		t.Fatal("no table")
	}
	cell := tbl.Header[0].Text
	if strings.Contains(cell, "FirstSecond") {
		t.Errorf("adjacent blocks in a cell merged: %q", cell)
	}
	if !strings.Contains(cell, "First") || !strings.Contains(cell, "Second") {
		t.Errorf("cell text lost: %q", cell)
	}
}

func TestHTMLArticleHeaderKept(t *testing.T) {
	src := `<html><body><header><nav>site nav</nav></header><article><header><h1>Article Title</h1></header><p>` + strings.Repeat("body text here. ", 20) + `</p></article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src))
	if !strings.Contains(doc.Markdown(), "Article Title") {
		t.Errorf("article-local header dropped:\n%s", doc.Markdown())
	}
}

func TestHTMLCharsetDecoded(t *testing.T) {
	// Windows-1252: 'é' is byte 0xE9.
	data := append([]byte(`<html><head><meta charset="windows-1252"></head><body><article><p>caf`), 0xE9)
	data = append(data, []byte(`</p></article></body></html>`)...)
	doc, _ := ReadHTMLDocument(data, HTMLOptions{FullDocument: true})
	txt := doc.Text()
	if !strings.Contains(txt, "café") {
		t.Errorf("charset not decoded: %q", txt)
	}
	if !utf8.ValidString(txt) {
		t.Error("output is not valid UTF-8")
	}
}

func TestHTMLNestedListFigureNotDuplicated(t *testing.T) {
	src := `<html><body><ul><li>outer<img src="x.png" alt="pic"><ul><li>inner</li></ul></li></ul></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	figs := 0
	for _, b := range doc.Blocks {
		if b.Kind == BlockFigure {
			figs++
		}
	}
	if figs != 1 {
		t.Errorf("image should appear once, got %d figures: %+v", figs, doc.Blocks)
	}
}

func TestHTMLNestedListThroughContainer(t *testing.T) {
	src := `<html><body><ul><li>outer<div><ul><li>inner</li></ul></div></li></ul></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var items []Block
	for _, b := range doc.Blocks {
		if b.Kind == BlockListItem {
			items = append(items, b)
		}
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items (outer, inner), got %d: %+v", len(items), items)
	}
	if items[0].Indent != 0 || items[1].Indent != 1 {
		t.Errorf("indents = %d,%d want 0,1", items[0].Indent, items[1].Indent)
	}
	if strings.Contains(items[0].Text, "inner") {
		t.Errorf("outer item swallowed the nested list text: %q", items[0].Text)
	}
}

func TestHTMLXMLDeclaredUTF8(t *testing.T) {
	// ASCII head, UTF-8 body, declared only via the XML declaration (no HTML
	// meta charset). Without honoring it, charset heuristics corrupt "café".
	pad := strings.Repeat("ascii padding word ", 80)
	src := `<?xml version="1.0" encoding="UTF-8"?><html><body><article><p>` + pad + `café</p></article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	if !strings.Contains(doc.Text(), "café") {
		t.Errorf("XML-declared UTF-8 corrupted: %q", doc.Text())
	}
}

func TestHTMLNestedListMarkdownIndent(t *testing.T) {
	src := `<html><body><ol><li>outer<ul><li>inner</li></ul></li></ol></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	md := doc.Markdown()
	// The ordered parent "1. " is 3 columns wide; the nested item must indent to
	// it (>= 3 spaces) so CommonMark reads it as nested.
	if !strings.Contains(md, "\n   - inner") {
		t.Errorf("nested list not indented to the parent marker:\n%q", md)
	}
}

func TestHTMLListItemInlineWrappedImage(t *testing.T) {
	src := `<html><body><ul><li>outer <a href="x"><img src="x.png" alt="pic"></a></li></ul></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	figs := 0
	for _, b := range doc.Blocks {
		if b.Kind == BlockFigure && b.ID == "pic" {
			figs++
		}
	}
	if figs != 1 {
		t.Errorf("inline-wrapped image in a list item lost (figs=%d): %+v", figs, doc.Blocks)
	}
}

func TestHTMLInlineBoilerplateStripped(t *testing.T) {
	src := `<html><body><article><p>` + strings.Repeat("real body text. ", 20) + `Main text <span class="share">Share on Facebook</span><template>hidden template</template></p></article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src))
	txt := doc.Text()
	if strings.Contains(txt, "Share on Facebook") || strings.Contains(txt, "hidden template") {
		t.Errorf("inline boilerplate not stripped: %q", txt)
	}
	if !strings.Contains(txt, "Main text") {
		t.Errorf("real text lost: %q", txt)
	}
}

func TestHTMLTableColspan(t *testing.T) {
	src := `<html><body><table>
	<tr><th>Item</th><th>Qty</th><th>Price</th></tr>
	<tr><td colspan="2">Total</td><td>100</td></tr>
	</table></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var tbl *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			tbl = &doc.Blocks[i]
		}
	}
	if tbl == nil || len(tbl.Rows) != 1 || len(tbl.Rows[0]) != 3 {
		t.Fatalf("colspan row shape wrong: %+v", tbl)
	}
	if tbl.Rows[0][0].Text != "Total" || tbl.Rows[0][1].Text != "" || tbl.Rows[0][2].Text != "100" {
		t.Errorf("colspan placed values wrong: %+v", tbl.Rows[0])
	}
}

func TestHTMLTableRowspan(t *testing.T) {
	src := `<html><body><table><tr><td rowspan="2">A</td><td>B</td></tr><tr><td>C</td></tr></table></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var tbl *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			tbl = &doc.Blocks[i]
		}
	}
	// header = first row [A, B]; second row should be ["", C] (col 0 held by rowspan).
	if tbl == nil || len(tbl.Rows) != 1 || len(tbl.Rows[0]) != 2 || tbl.Rows[0][0].Text != "" || tbl.Rows[0][1].Text != "C" {
		t.Errorf("rowspan placed values wrong: %+v", tbl)
	}
}

func TestHTMLOrderedListNumbering(t *testing.T) {
	src := `<html><body><ol start="4"><li>four</li><li value="8">eight</li><li>nine</li></ol></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var markers []string
	for _, b := range doc.Blocks {
		if b.Kind == BlockListItem {
			markers = append(markers, b.Marker)
		}
	}
	want := []string{"4.", "8.", "9."}
	if len(markers) != 3 || markers[0] != want[0] || markers[1] != want[1] || markers[2] != want[2] {
		t.Errorf("ordered markers = %v, want %v", markers, want)
	}
}

func TestHTMLListItemBoilerplateStripped(t *testing.T) {
	src := `<html><body><article><ul><li>` + strings.Repeat("real item text. ", 10) + `visible<template>hidden template</template><div class="share">Share this</div></li></ul></article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src))
	txt := doc.Text()
	if strings.Contains(txt, "hidden template") || strings.Contains(txt, "Share this") {
		t.Errorf("list-item boilerplate not stripped: %q", txt)
	}
}

func TestHTMLTableColspanBounded(t *testing.T) {
	// A hostile colspan must not allocate a billion cells.
	src := `<html><body><table><tr><td colspan="1000000000">x</td></tr></table></body></html>`
	done := make(chan int, 1)
	go func() {
		doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
		n := 0
		for _, b := range doc.Blocks {
			if b.Kind == BlockTable {
				n = len(b.Header) + len(b.Rows)
			}
		}
		done <- n
	}()
	select {
	case n := <-done:
		if n > maxSpan+10 {
			t.Errorf("colspan not bounded: %d cells", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("colspan expansion did not terminate (unbounded allocation)")
	}
}

func TestHTMLTableRowspanShortRow(t *testing.T) {
	src := `<html><body><table>
	<tr><td>A</td><td>B</td><td rowspan="2">C</td></tr>
	<tr><td>D</td></tr>
	<tr><td>E</td><td>F</td><td>G</td></tr>
	</table></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var tbl *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			tbl = &doc.Blocks[i]
		}
	}
	// Header=[A,B,C]; row0=[D,"",""(carry)]; row1=[E,F,G].
	if tbl == nil || len(tbl.Rows) != 2 {
		t.Fatalf("rows: %+v", tbl)
	}
	last := tbl.Rows[1]
	if len(last) != 3 || last[0].Text != "E" || last[1].Text != "F" || last[2].Text != "G" {
		t.Errorf("rowspan short-row misaligned: %+v", last)
	}
}

func TestHTMLTableRowHeaderNotPromoted(t *testing.T) {
	// A <th scope="row"> labels its row; it must not be swallowed into the
	// table header. Here the real column header is the second row, so the
	// leading scope="row" row must survive as data, not become the header.
	src := `<html><body><table>
	<tr><th scope="row">Alice</th><td>90</td></tr>
	<tr><th>Name</th><th>Score</th></tr>
	</table></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var tbl *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			tbl = &doc.Blocks[i]
		}
	}
	if tbl == nil {
		t.Fatal("no table block")
	}
	if len(tbl.Header) != 2 || tbl.Header[0].Text != "Name" || tbl.Header[1].Text != "Score" {
		t.Errorf("header should be the plain-th row: %+v", tbl.Header)
	}
	if len(tbl.Rows) != 1 || tbl.Rows[0][0].Text != "Alice" {
		t.Errorf("scope=row row was not kept as data: %+v", tbl.Rows)
	}
}

func TestHTMLTableRowspanStopsAtRowGroup(t *testing.T) {
	// A rowspan declared in <thead> must not bleed into <tbody>; the first body
	// cell belongs in column 0, not shifted right by a phantom carry.
	src := `<html><body><table>
	<thead><tr><th rowspan="2">H</th><th>X</th></tr></thead>
	<tbody><tr><td>A</td></tr><tr><td>B</td></tr></tbody>
	</table></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var tbl *Block
	for i := range doc.Blocks {
		if doc.Blocks[i].Kind == BlockTable {
			tbl = &doc.Blocks[i]
		}
	}
	if tbl == nil || len(tbl.Rows) != 2 {
		t.Fatalf("rows: %+v", tbl)
	}
	if tbl.Rows[0][0].Text != "A" {
		t.Errorf("rowspan bled across the thead/tbody boundary: %+v", tbl.Rows[0])
	}
}

func TestMarkdownFigureBetweenListItemsKeepsIndent(t *testing.T) {
	// An item's own image sits between its nested items; it must not reset the
	// list indentation, or the following nested item drops to the top level.
	blocks := []Block{
		{Kind: BlockListItem, Indent: 0, Text: "First"},
		{Kind: BlockListItem, Indent: 1, Text: "Nested"},
		{Kind: BlockFigure, ID: "img1"},
		{Kind: BlockListItem, Indent: 1, Text: "Nested2"},
	}
	md := renderMarkdown(blocks)
	if !strings.Contains(md, "  - Nested2") {
		t.Errorf("nested item lost its indent after a figure:\n%s", md)
	}
}

func TestHTMLBOMConsumedHeadPreserved(t *testing.T) {
	// A UTF-8 BOM (as prepended by the CLI when it transcodes a page) must be
	// consumed, not parsed as body text: the head stays the head (title/author
	// metadata survive) and no U+FEFF leaks into the content.
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte(
		`<html lang="en"><head><title>My Page</title>`+
			`<meta name="author" content="Ada"></head>`+
			`<body><article><h1>Heading</h1><p>café résumé</p></article></body></html>`)...)
	doc, err := ReadHTMLDocument(data, HTMLOptions{FullDocument: true})
	if err != nil {
		t.Fatalf("ReadHTMLDocument: %v", err)
	}
	if doc.Metadata.Title != "My Page" || doc.Metadata.Author != "Ada" {
		t.Errorf("head metadata lost to a mis-parsed BOM: %+v", doc.Metadata)
	}
	txt := doc.Text()
	if !strings.Contains(txt, "café résumé") {
		t.Errorf("content corrupted: %q", txt)
	}
	if strings.Contains(txt, string([]byte{0xEF, 0xBB, 0xBF})) {
		t.Errorf("BOM leaked into text: %q", txt)
	}
}

func TestXHTMLBOMWinsOverXMLDeclaration(t *testing.T) {
	// A BOM-pinned XHTML chapter that still declares iso-8859-1 in its XML
	// declaration must be read as UTF-8 (BOM wins), not decoded a second time.
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte(
		`<?xml version="1.0" encoding="iso-8859-1"?>`+
			`<html><body><p>café</p></body></html>`)...)
	blocks, err := htmlDocBlocks(data)
	if err != nil {
		t.Fatalf("htmlDocBlocks: %v", err)
	}
	var joined string
	for _, b := range blocks {
		joined += b.Text
	}
	if !strings.Contains(joined, "café") {
		t.Errorf("XHTML double-decoded: %q", joined)
	}
}

func TestHTMLKeepsBodyLevelContentOutsideCandidate(t *testing.T) {
	// A heading and a closing paragraph as direct body children, with the bulk
	// in a plain <div>: narrowing to the div would drop the heading and the
	// conclusion, so the whole body must be kept.
	src := `<html><body>` +
		`<h1>The Title</h1>` +
		`<div><p>` + strings.Repeat("the main body paragraph. ", 8) + `</p></div>` +
		`<p>And this is the concluding paragraph that matters too.</p>` +
		`</body></html>`
	doc, _ := ReadHTMLDocument([]byte(src))
	txt := doc.Text()
	if !strings.Contains(txt, "The Title") {
		t.Errorf("heading dropped: %q", txt)
	}
	if !strings.Contains(txt, "concluding paragraph") {
		t.Errorf("conclusion dropped: %q", txt)
	}
}

func TestHTMLBoilerplateMatchesAtTokenBoundary(t *testing.T) {
	// "navy" must not match "nav"; "comments" (plural) must still be stripped.
	src := `<html><body><article>` +
		`<p class="navy">Important report text that should be kept.</p>` +
		`<div class="comments">user comment spam to drop</div>` +
		`</article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src))
	txt := doc.Text()
	if !strings.Contains(txt, "Important report text") {
		t.Errorf(`"navy" wrongly matched "nav": %q`, txt)
	}
	if strings.Contains(txt, "comment spam") {
		t.Errorf(`plural "comments" not stripped: %q`, txt)
	}
}

func TestHTMLPreservesPreformatted(t *testing.T) {
	code := "if ok:\n    run()\nfinish()"
	src := `<html><body><article><pre>` + code + `</pre><p>after</p></article></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	if !strings.Contains(doc.Text(), code) {
		t.Errorf("pre whitespace collapsed in text: %q", doc.Text())
	}
	md := doc.Markdown()
	if !strings.Contains(md, "```") || !strings.Contains(md, "    run()") {
		t.Errorf("pre not fenced with indentation preserved:\n%s", md)
	}
}

func TestXHTMLEncodingWithSpacesAroundEquals(t *testing.T) {
	data := append([]byte(`<?xml version="1.0" encoding = "iso-8859-1"?><html><body><p>caf`), 0xE9)
	data = append(data, []byte(`</p></body></html>`)...)
	blocks, err := htmlDocBlocks(data)
	if err != nil {
		t.Fatalf("htmlDocBlocks: %v", err)
	}
	var joined string
	for _, b := range blocks {
		joined += b.Text
	}
	if !strings.Contains(joined, "café") {
		t.Errorf("encoding with spaces around = not honored: %q", joined)
	}
}

func TestMarkdownFigureStaysInsideWideMarkerItem(t *testing.T) {
	// An ordered item numbered 100. (content column 5), its image, then a nested
	// child: the figure and child must indent to column 5 so the child nests
	// rather than being read as an indented code block after a terminated list.
	blocks := []Block{
		{Kind: BlockListItem, Indent: 0, Ordered: true, Marker: "100.", Text: "Parent"},
		{Kind: BlockFigure, ID: "x", Indent: 1}, // the item's own image (Indent>0)
		{Kind: BlockListItem, Indent: 1, Text: "Child"},
	}
	md := renderMarkdown(blocks)
	if !strings.Contains(md, "     ![](x.png)") {
		t.Errorf("figure not indented inside the item:\n%s", md)
	}
	if !strings.Contains(md, "     - Child") {
		t.Errorf("nested child not indented under the wide marker:\n%s", md)
	}
}

func TestMarkdownStandaloneFigureAfterListNotIndented(t *testing.T) {
	// A figure that follows a completed list (Indent 0 = not owned) must render
	// at the left margin, not inherit the list's indentation.
	blocks := []Block{
		{Kind: BlockListItem, Indent: 0, Ordered: true, Marker: "100.", Text: "end"},
		{Kind: BlockFigure, ID: "figure"},
	}
	md := renderMarkdown(blocks)
	if !strings.Contains(md, "\n![](figure.png)") {
		t.Errorf("standalone figure should be at the left margin:\n%s", md)
	}
}

func TestMarkdownCodeFenceAvoidsBacktickCollision(t *testing.T) {
	// A code sample that itself contains a ``` line must be fenced with a longer
	// fence so it does not close early.
	blocks := []Block{{Kind: BlockCode, Text: "```\nnested fence\n```"}}
	md := renderMarkdown(blocks)
	if !strings.Contains(md, "````") {
		t.Errorf("fence not extended past inner backticks:\n%s", md)
	}
	if !strings.Contains(md, "nested fence") {
		t.Errorf("code content lost:\n%s", md)
	}
}

func TestChunkCodePreservesLineBreaks(t *testing.T) {
	// An oversized code block must split on line boundaries with whitespace
	// intact, never collapse to one line like prose.
	code := strings.TrimRight(strings.Repeat("    indented_line()\n", 20), "\n")
	chunks := ChunkBlocks([]Block{{Kind: BlockCode, Text: code}}, ChunkOptions{MaxChars: 80})
	if len(chunks) < 2 {
		t.Fatalf("expected the code to split, got %d chunk(s)", len(chunks))
	}
	for i, c := range chunks {
		if !strings.Contains(c.Text, "    indented_line()") {
			t.Errorf("chunk %d lost code indentation/line breaks:\n%q", i, c.Text)
		}
	}
}

func TestMarkdownSiblingDepthConsistentAtChunkStart(t *testing.T) {
	// A chunk can begin part-way into a nested list, its Indent:0 parent having
	// been emitted in an earlier chunk. Two Indent:1 siblings must render at the
	// same depth, not with the second nested under the first.
	blocks := []Block{
		{Kind: BlockListItem, Indent: 1, Text: "A"},
		{Kind: BlockListItem, Indent: 1, Text: "B"},
	}
	md := renderMarkdown(blocks)
	if strings.Contains(md, "  - B") {
		t.Errorf("sibling B was reparented under A:\n%s", md)
	}
	if !strings.Contains(md, "- A") || !strings.Contains(md, "- B") {
		t.Errorf("both items should render:\n%s", md)
	}
}

func TestHTMLReversedOrderedList(t *testing.T) {
	src := `<html><body><ol reversed><li>a</li><li>b</li><li>c</li></ol></body></html>`
	doc, _ := ReadHTMLDocument([]byte(src), HTMLOptions{FullDocument: true})
	var markers []string
	for _, b := range doc.Blocks {
		if b.Kind == BlockListItem {
			markers = append(markers, b.Marker)
		}
	}
	if len(markers) != 3 || markers[0] != "3." || markers[1] != "2." || markers[2] != "1." {
		t.Errorf("reversed markers = %v, want [3. 2. 1.]", markers)
	}
}
