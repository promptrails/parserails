package parserails

import (
	"archive/zip"
	"bytes"
	"testing"
	"time"
)

func TestParsePDFDate(t *testing.T) {
	cases := map[string]time.Time{
		"D:20240102030405Z":       time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
		"D:20240102030405+02'00'": time.Date(2024, 1, 2, 1, 4, 5, 0, time.UTC),
		"D:2024":                  time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		if got := parsePDFDate(in); !got.Equal(want) {
			t.Errorf("parsePDFDate(%q) = %v, want %v", in, got, want)
		}
	}
	if !parsePDFDate("garbage").IsZero() {
		t.Error("unparseable date should be zero")
	}
}

func TestParseW3CDate(t *testing.T) {
	want := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := parseW3CDate("2024-01-02T03:04:05Z"); !got.Equal(want) {
		t.Errorf("parseW3CDate = %v, want %v", got, want)
	}
	if !parseW3CDate("not-a-date").IsZero() {
		t.Error("unparseable date should be zero")
	}
}

func TestSplitKeywords(t *testing.T) {
	got := splitKeywords("alpha, beta; gamma")
	want := []string{"alpha", "beta", "gamma"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("keyword %d = %q, want %q", i, got[i], want[i])
		}
	}
	if splitKeywords("   ") != nil {
		t.Error("blank keywords should be nil")
	}
}

func TestOOXMLCoreMetadata(t *testing.T) {
	core := `<?xml version="1.0"?>
<cp:coreProperties
  xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"
  xmlns:dc="http://purl.org/dc/elements/1.1/"
  xmlns:dcterms="http://purl.org/dc/terms/">
  <dc:title>Quarterly Report</dc:title>
  <dc:creator>Jane Doe</dc:creator>
  <dc:subject>Finance</dc:subject>
  <dc:language>en-US</dc:language>
  <cp:keywords>q3, finance, report</cp:keywords>
  <dcterms:created>2024-01-02T03:04:05Z</dcterms:created>
  <dcterms:modified>2024-02-03T04:05:06Z</dcterms:modified>
</cp:coreProperties>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("docProps/core.xml")
	_, _ = w.Write([]byte(core))
	_ = zw.Close()

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	m := ooxmlCoreMetadata(zr)
	if m.Title != "Quarterly Report" || m.Author != "Jane Doe" || m.Subject != "Finance" || m.Language != "en-US" {
		t.Errorf("unexpected metadata: %+v", m)
	}
	if len(m.Keywords) != 3 || m.Keywords[0] != "q3" {
		t.Errorf("keywords = %v", m.Keywords)
	}
	if m.Created.IsZero() || m.Modified.IsZero() {
		t.Errorf("dates not parsed: %+v", m)
	}
}
