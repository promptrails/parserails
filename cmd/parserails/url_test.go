package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/promptrails/parserails"
)

func TestIsURLAndInputName(t *testing.T) {
	if !isURL("https://x.com/a.html") || isURL("/local/file.pdf") || isURL("-") {
		t.Error("isURL wrong")
	}
	if inputName("https://x.com/dir/page.html?q=1") != "/dir/page.html" {
		t.Errorf("inputName(url) = %q", inputName("https://x.com/dir/page.html?q=1"))
	}
}

func TestFetchURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); !strings.Contains(ua, "parserails") {
			t.Errorf("User-Agent = %q", ua)
		}
		_, _ = w.Write([]byte("<html><body><p>hi</p></body></html>"))
	}))
	defer srv.Close()

	data, err := fetchURL(srv.URL)
	if err != nil {
		t.Fatalf("fetchURL: %v", err)
	}
	if !strings.Contains(string(data), "hi") {
		t.Errorf("body = %q", data)
	}
}

// TestFetchURLDecodesHTTPCharset covers a page whose charset is declared only
// in the HTTP Content-Type header (not a <meta> tag or BOM): fetchURL must
// transcode it to UTF-8 so the format reader, which cannot see the header, is
// not left with mojibake.
func TestFetchURLDecodesHTTPCharset(t *testing.T) {
	// "café" in ISO-8859-1: the é is the single byte 0xE9.
	body := append([]byte("<html><body><p>caf"), 0xE9)
	body = append(body, []byte("</p></body></html>")...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	data, err := fetchURL(srv.URL)
	if err != nil {
		t.Fatalf("fetchURL: %v", err)
	}
	if !utf8.Valid(data) {
		t.Fatalf("body is not valid UTF-8: %q", data)
	}
	if !strings.Contains(string(data), "café") {
		t.Errorf("é was not decoded: %q", data)
	}
}

// TestFetchURLLeavesBinaryUntouched confirms a response with no charset
// parameter — e.g. a PDF download — is returned byte-for-byte, so transcoding
// never corrupts binary content.
func TestFetchURLLeavesBinaryUntouched(t *testing.T) {
	raw := []byte{'%', 'P', 'D', 'F', '-', '1', '.', '7', 0xE9, 0x00, 0xFF}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	data, err := fetchURL(srv.URL)
	if err != nil {
		t.Fatalf("fetchURL: %v", err)
	}
	if string(data) != string(raw) {
		t.Errorf("binary body was altered: got %v want %v", data, raw)
	}
}

func TestDecodeByContentType(t *testing.T) {
	latin1 := append([]byte("caf"), 0xE9)
	// HTML: decoded to UTF-8 and pinned with a BOM so the reader does not
	// re-sniff a stale in-document charset declaration.
	if got := decodeByContentType(latin1, "text/html; charset=iso-8859-1"); string(got) != string(utf8BOM)+"café" {
		t.Errorf("iso-8859-1 html: got %q", got)
	}
	// Non-markup (CSV): decoded but NOT given a BOM — the reader does not sniff.
	if got := decodeByContentType(latin1, "text/csv; charset=iso-8859-1"); string(got) != "café" {
		t.Errorf("iso-8859-1 csv: got %q", got)
	}
	// No charset parameter: returned unchanged.
	if got := decodeByContentType(latin1, "text/html"); string(got) != string(latin1) {
		t.Errorf("no charset should pass through: got %q", got)
	}
	// Empty Content-Type: unchanged.
	if got := decodeByContentType(latin1, ""); string(got) != string(latin1) {
		t.Errorf("empty content-type should pass through: got %q", got)
	}
	// Unknown label: unchanged (left for the reader to sniff).
	if got := decodeByContentType(latin1, "text/html; charset=no-such-charset"); string(got) != string(latin1) {
		t.Errorf("unknown charset should pass through: got %q", got)
	}
}

// TestFetchURLNoDoubleDecodeWithMeta is the end-to-end guard for the charset
// path: a page that declares ISO-8859-1 in BOTH the HTTP header and a <meta>
// tag must be decoded exactly once. Without the BOM pin, the HTML reader would
// re-apply the meta charset to already-UTF-8 bytes and turn café into cafÃ©.
func TestFetchURLNoDoubleDecodeWithMeta(t *testing.T) {
	body := []byte(`<html><head><meta charset="iso-8859-1"></head><body><p>caf`)
	body = append(body, 0xE9) // é in ISO-8859-1
	body = append(body, []byte(`</p></body></html>`)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	data, err := fetchURL(srv.URL)
	if err != nil {
		t.Fatalf("fetchURL: %v", err)
	}
	doc, err := parserails.ReadDocument(data, parserails.FormatHTML)
	if err != nil {
		t.Fatalf("ReadDocument: %v", err)
	}
	txt := doc.Text()
	if !strings.Contains(txt, "café") {
		t.Errorf("text should contain café, got %q", txt)
	}
	if strings.Contains(txt, "Ã") {
		t.Errorf("double-decode mojibake present: %q", txt)
	}
}

func TestFetchURLRejectsNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	if _, err := fetchURL(srv.URL); err == nil {
		t.Error("a 404 should error")
	}
}
