package parserails

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestReadTextDocument(t *testing.T) {
	doc := ReadTextDocument([]byte("First paragraph\nwrapped line.\n\nSecond paragraph."))
	if len(doc.Blocks) != 2 {
		t.Fatalf("expected 2 paragraphs, got %d", len(doc.Blocks))
	}
	if doc.Blocks[0].Text != "First paragraph wrapped line." {
		t.Errorf("paragraph 0 = %q", doc.Blocks[0].Text)
	}
}

func TestReadCSVDocument(t *testing.T) {
	doc, err := ReadDelimitedDocument([]byte("name,age\nAda,36\nBob,40\n"))
	if err != nil {
		t.Fatalf("ReadDelimitedDocument: %v", err)
	}
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != BlockTable {
		t.Fatalf("expected one table block, got %+v", doc.Blocks)
	}
	tbl := doc.Blocks[0]
	if len(tbl.Header) != 2 || tbl.Header[0].Text != "name" {
		t.Errorf("header: %+v", tbl.Header)
	}
	if len(tbl.Rows) != 2 || tbl.Rows[1][0].Text != "Bob" {
		t.Errorf("rows: %+v", tbl.Rows)
	}
}

func TestReadTSVAutodetect(t *testing.T) {
	doc, err := ReadDelimitedDocument([]byte("name\tage\nAda\t36\n"))
	if err != nil {
		t.Fatalf("ReadDelimitedDocument: %v", err)
	}
	tbl := doc.Blocks[0]
	if len(tbl.Header) != 2 || tbl.Header[1].Text != "age" {
		t.Errorf("tab delimiter not detected: %+v", tbl.Header)
	}
}

func buildEPUB(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<?xml version="1.0"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)
	write("OEBPS/content.opf", `<?xml version="1.0"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>A Short Book</dc:title>
    <dc:creator>Ada Lovelace</dc:creator>
    <dc:language>en</dc:language>
    <dc:date>1843</dc:date>
  </metadata>
  <manifest>
    <item id="c1" href="chap1.xhtml" media-type="application/xhtml+xml"/>
    <item id="c2" href="chap2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="c1"/>
    <itemref idref="c2"/>
  </spine>
</package>`)
	write("OEBPS/chap1.xhtml", `<html><body><h1>Chapter One</h1><p>In the beginning.</p></body></html>`)
	write("OEBPS/chap2.xhtml", `<html><body><h1>Chapter Two</h1><p>And then more.</p></body></html>`)
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestReadEPUBDocument(t *testing.T) {
	data := buildEPUB(t)

	if got := Sniff(data); got != FormatEPUB {
		t.Errorf("EPUB sniff = %s", got)
	}

	doc, err := ReadEPUBDocument(data)
	if err != nil {
		t.Fatalf("ReadEPUBDocument: %v", err)
	}
	if doc.Metadata.Title != "A Short Book" || doc.Metadata.Author != "Ada Lovelace" || doc.Metadata.Language != "en" {
		t.Errorf("metadata: %+v", doc.Metadata)
	}
	if doc.Metadata.Created.Year() != 1843 {
		t.Errorf("date not parsed: %v", doc.Metadata.Created)
	}
	md := doc.Markdown()
	// Both chapters, in spine order.
	if !strings.Contains(md, "# Chapter One") || !strings.Contains(md, "# Chapter Two") {
		t.Errorf("chapters missing:\n%s", md)
	}
	if strings.Index(md, "Chapter One") > strings.Index(md, "Chapter Two") {
		t.Error("chapters out of spine order")
	}
}

func TestCSVDelimiterIgnoresQuotedComma(t *testing.T) {
	// A TSV whose quoted header contains a comma must still parse as tab-separated.
	doc, err := ReadDelimitedDocument([]byte("\"Name, surname\"\tAge\nDoe\t42\n"))
	if err != nil {
		t.Fatalf("ReadDelimitedDocument: %v", err)
	}
	tbl := doc.Blocks[0]
	if len(tbl.Header) != 2 || tbl.Header[0].Text != "Name, surname" || tbl.Header[1].Text != "Age" {
		t.Errorf("quoted-comma TSV header wrong: %+v", tbl.Header)
	}
	if len(tbl.Rows) != 1 || tbl.Rows[0][1].Text != "42" {
		t.Errorf("rows wrong: %+v", tbl.Rows)
	}
}

func TestTSVWithCommasInData(t *testing.T) {
	doc, err := ReadDelimitedDocument([]byte("name\tdescription\nAda\tone,two,three,four\n"))
	if err != nil {
		t.Fatalf("ReadDelimitedDocument: %v", err)
	}
	tbl := doc.Blocks[0]
	if len(tbl.Header) != 2 || tbl.Header[1].Text != "description" {
		t.Errorf("header should be 2 tab columns: %+v", tbl.Header)
	}
	if len(tbl.Rows) != 1 || tbl.Rows[0][1].Text != "one,two,three,four" {
		t.Errorf("data row wrong: %+v", tbl.Rows)
	}
}

func TestEPUBExtractionRespectsByteBudget(t *testing.T) {
	// An EPUB whose chapter decompresses to far more than the budget.
	big := "<html><body><p>" + strings.Repeat("word ", 5000) + "</p></body></html>"
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, body string) {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	write("mimetype", "application/epub+zip")
	write("META-INF/container.xml", `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="c.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	write("c.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata/><manifest><item id="c1" href="big.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`)
	write("big.xhtml", big)
	_ = zw.Close()

	p, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	node, err := p.Extract(context.Background(), buf.Bytes(), ExtractOptions{MaxBytes: 4096})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(node.Text) > 8192 { // bounded near the budget, not the full ~25KB
		t.Errorf("EPUB text not bounded by the budget: %d bytes", len(node.Text))
	}
}

func TestEPUBBudgetExhaustedAndTruncation(t *testing.T) {
	big := "<html><body><p>" + strings.Repeat("word ", 5000) + "</p></body></html>"
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	wr := func(n, b string) { w, _ := zw.Create(n); _, _ = w.Write([]byte(b)) }
	wr("mimetype", "application/epub+zip")
	wr("META-INF/container.xml", `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="c.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	wr("c.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata/><manifest><item id="c1" href="big.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`)
	wr("big.xhtml", big)
	_ = zw.Close()

	p, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	// Budget smaller than the decompressed chapter: truncated, and reported.
	node, err := p.Extract(context.Background(), buf.Bytes(), ExtractOptions{MaxBytes: 2048})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if node.Err == nil {
		t.Error("a truncated EPUB should report an error, not silent success")
	}
	if len(node.Text) > 4096 {
		t.Errorf("EPUB text not bounded: %d bytes", len(node.Text))
	}
}

func TestCSVLeadingBlankLine(t *testing.T) {
	doc, err := ReadDelimitedDocument([]byte("\nname\tage\nAda\t36\n"))
	if err != nil {
		t.Fatalf("ReadDelimitedDocument: %v", err)
	}
	if len(doc.Blocks[0].Header) != 2 {
		t.Errorf("leading blank line broke tab detection: %+v", doc.Blocks[0].Header)
	}
}

func TestPlainTextWhitespaceSeparator(t *testing.T) {
	doc := ReadTextDocument([]byte("First\n \nSecond"))
	if len(doc.Blocks) != 2 {
		t.Errorf("whitespace-only separator line should split paragraphs, got %d: %+v", len(doc.Blocks), doc.Blocks)
	}
}

func TestEPUBChapterUTF8WithoutXMLDeclaration(t *testing.T) {
	pad := strings.Repeat("ascii word ", 100)
	chapter := "<html><body><p>" + pad + "café</p></body></html>" // UTF-8, no <?xml?>
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	wr := func(n, b string) { w, _ := zw.Create(n); _, _ = w.Write([]byte(b)) }
	wr("mimetype", "application/epub+zip")
	wr("META-INF/container.xml", `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="c.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	wr("c.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata/><manifest><item id="c1" href="c.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`)
	wr("c.xhtml", chapter)
	_ = zw.Close()

	doc, err := ReadEPUBDocument(buf.Bytes())
	if err != nil {
		t.Fatalf("ReadEPUBDocument: %v", err)
	}
	if !strings.Contains(doc.Text(), "café") {
		t.Errorf("EPUB XHTML UTF-8 corrupted: %q", doc.Text())
	}
}

func TestEPUBMissingChapterReported(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	wr := func(n, b string) { w, _ := zw.Create(n); _, _ = w.Write([]byte(b)) }
	wr("mimetype", "application/epub+zip")
	wr("META-INF/container.xml", `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="c.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	// Manifest references missing.xhtml, which is not in the archive.
	wr("c.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata/><manifest><item id="c1" href="missing.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`)
	_ = zw.Close()

	_, err := ReadEPUBDocument(buf.Bytes())
	if err == nil {
		t.Error("a missing spine chapter should be reported, not silently dropped")
	}
}

func TestEPUBMetadataCharged(t *testing.T) {
	// A small EPUB whose OPF carries a large padded title. With a tiny budget,
	// the metadata read must be bounded (not decompress the whole 200 KB title).
	bigTitle := strings.Repeat("x", 200000)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	wr := func(n, b string) { w, _ := zw.Create(n); _, _ = w.Write([]byte(b)) }
	wr("mimetype", "application/epub+zip")
	wr("META-INF/container.xml", `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="c.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	wr("c.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+bigTitle+`</dc:title></metadata><manifest><item id="c1" href="c.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`)
	wr("c.xhtml", "<html><body><p>hi</p></body></html>")
	_ = zw.Close()

	p, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = p.Close() }()

	node, err := p.Extract(context.Background(), buf.Bytes(), ExtractOptions{MaxBytes: 4096})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	// The oversized OPF is bounded, so it cannot be parsed in full: the node is
	// reported with an error rather than silently decompressing 200 KB.
	if node.Err == nil && len(node.Text) > 8192 {
		t.Errorf("EPUB metadata bypassed the byte budget: textlen=%d err=%v", len(node.Text), node.Err)
	}
}

// TestReadEntryCappedReturnsPartialOnError corrupts a stored entry's bytes so
// the final CRC check fails: readEntryCapped must still return the bytes it
// decompressed (so the caller charges the work against its budget) alongside
// the error, not drop them.
func TestReadEntryCappedReturnsPartialOnError(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "entry.txt", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("ABCDEFGHIJKLMNOP")
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	// Flip a byte of the stored (uncompressed) content so the CRC no longer
	// matches what is read back.
	raw := buf.Bytes()
	i := bytes.Index(raw, content)
	if i < 0 {
		t.Fatal("stored content not found in zip")
	}
	raw[i+2] ^= 0xFF

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := readEntryCapped(zr, "entry.txt", -1)
	if err == nil {
		t.Fatal("expected a checksum error on corrupted content")
	}
	if len(data) != len(content) {
		t.Errorf("partial data not returned on error: got %d bytes, want %d", len(data), len(content))
	}
}

// TestCSVWithUTF8BOMAndQuotedFirstField guards the CSV reader against a leading
// UTF-8 BOM (common in Excel exports): without stripping it, encoding/csv sees
// the BOM before the opening quote and splits the first field, shifting every
// column.
func TestCSVWithUTF8BOMAndQuotedFirstField(t *testing.T) {
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte("\"Last, First\",Age\n\"Smith, Alice\",42\n")...)
	doc, err := ReadDelimitedDocument(data)
	if err != nil {
		t.Fatalf("ReadDelimitedDocument: %v", err)
	}
	tbl := doc.Blocks[0]
	if len(tbl.Header) != 2 || tbl.Header[0].Text != "Last, First" || tbl.Header[1].Text != "Age" {
		t.Errorf("header misaligned by BOM: %+v", tbl.Header)
	}
	if len(tbl.Rows) != 1 || len(tbl.Rows[0]) != 2 || tbl.Rows[0][0].Text != "Smith, Alice" || tbl.Rows[0][1].Text != "42" {
		t.Errorf("row misaligned by BOM: %+v", tbl.Rows)
	}
}
