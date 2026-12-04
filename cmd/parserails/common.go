package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/net/html/charset"

	"github.com/promptrails/parserails"
	"github.com/promptrails/parserails/ocr/httpocr"
	"github.com/promptrails/parserails/ocr/tesseract"
)

// commonFlags are the options every command that opens a document shares.
type commonFlags struct {
	ocr          *string
	ocrURL       *string
	lang         *string
	imageOCR     *bool
	nativeOffice *bool
	password     *string
	timeout      *time.Duration
}

func addCommonFlags(fs *flag.FlagSet) *commonFlags {
	return &commonFlags{
		ocr:          fs.String("ocr", "none", "OCR backend: none|tesseract|http"),
		ocrURL:       fs.String("ocr-url", "", "OCR server URL (with -ocr http)"),
		lang:         fs.String("lang", "eng", "OCR language"),
		imageOCR:     fs.Bool("image-ocr", false, "also OCR figures on pages that have text"),
		nativeOffice: fs.Bool("native-office", false, "read DOCX/XLSX/PPTX without LibreOffice"),
		password:     fs.String("password", "", "password for encrypted documents"),
		timeout:      fs.Duration("timeout", 0, "give up on a document after this long (0 = no limit)"),
	}
}

// options turns the flags into parser options.
func (c *commonFlags) options(extra ...parserails.Option) ([]parserails.Option, error) {
	opts := extra
	switch strings.ToLower(*c.ocr) {
	case "none":
	case "tesseract":
		opts = append(opts, parserails.WithOCR(tesseract.New(tesseract.Config{Lang: *c.lang})))
	case "http":
		if *c.ocrURL == "" {
			return nil, fmt.Errorf("-ocr http needs -ocr-url")
		}
		opts = append(opts, parserails.WithOCR(httpocr.New(httpocr.Config{
			URL: *c.ocrURL, Language: *c.lang,
		})))
	default:
		return nil, fmt.Errorf("invalid -ocr %q (want none|tesseract|http)", *c.ocr)
	}
	if *c.imageOCR {
		opts = append(opts, parserails.WithImageOCR())
	}
	if *c.nativeOffice {
		opts = append(opts, parserails.WithNativeOffice())
	}
	if *c.password != "" {
		opts = append(opts, parserails.WithPassword(*c.password))
	}
	if *c.timeout > 0 {
		opts = append(opts, parserails.WithTimeout(*c.timeout))
	}
	return opts, nil
}

// readInput reads a file, or standard input when the path is "-", so a
// document can be piped in: curl … | parserails parse -
func readInput(path string) ([]byte, error) {
	switch {
	case path == "-":
		return io.ReadAll(os.Stdin)
	case isURL(path):
		return fetchURL(path)
	default:
		// #nosec G304 -- path is what the operator typed on the command line.
		return os.ReadFile(path)
	}
}

// inputName is the name a document is given for format detection. For a URL it
// is the URL's path, so the extension can hint the format.
func inputName(path string) string {
	switch {
	case path == "-":
		return ""
	case isURL(path):
		if u, err := url.Parse(path); err == nil {
			return u.Path
		}
		return ""
	default:
		return path
	}
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// fetchURL downloads a document over HTTP(S) with a timeout, a redirect cap and
// a download-size cap. It sends only a generic User-Agent — no identifying
// information — and refuses non-2xx responses. It is a CLI convenience; the
// library itself never makes network requests.
func fetchURL(rawURL string) ([]byte, error) {
	const (
		timeout     = 30 * time.Second
		maxRedirect = 10
		maxDownload = 64 << 20 // 64 MiB
	)
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirect {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("parserails: fetch %s: %w", rawURL, err)
	}
	req.Header.Set("User-Agent", "parserails (+https://github.com/promptrails/parserails)")
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("parserails: fetch %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("parserails: fetch %s: HTTP %d", rawURL, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("parserails: fetch %s: %w", rawURL, err)
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("parserails: %s is larger than the %d-byte download limit", rawURL, maxDownload)
	}
	return decodeByContentType(data, resp.Header.Get("Content-Type")), nil
}

// decodeByContentType transcodes body to UTF-8 when the HTTP Content-Type
// explicitly names a charset, so a page whose encoding is declared only in the
// response header — not in a <meta> tag or a BOM, and so invisible to the
// format reader's own sniffing past its prescan window — is read correctly.
// A response with no charset parameter (every binary download among them) is
// returned unchanged for the reader to handle as before.
func decodeByContentType(body []byte, contentType string) []byte {
	if contentType == "" {
		return body
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return body
	}
	cs := strings.TrimSpace(params["charset"])
	if cs == "" {
		return body
	}
	r, err := charset.NewReaderLabel(cs, bytes.NewReader(body))
	if err != nil {
		return body // unknown label: leave the bytes for the reader to sniff
	}
	decoded, err := io.ReadAll(r)
	if err != nil {
		return body
	}
	// The decoded bytes are UTF-8, but an HTML/XML document still carries its
	// original <meta charset>/<?xml encoding?> declaration; the format reader
	// would honor that and decode a second time, corrupting the text. A UTF-8
	// BOM, which the reader trusts above any in-document declaration, pins the
	// result as UTF-8. Other text (CSV, plain text) is not re-sniffed and must
	// not gain a BOM, so it is left as-is.
	if isMarkupMediaType(mediaType) {
		decoded = ensureUTF8BOM(decoded)
	}
	return decoded
}

// isMarkupMediaType reports whether a media type is parsed by the charset-
// sniffing HTML/XML reader (and so needs a BOM to pin the decoded charset).
func isMarkupMediaType(mediaType string) bool {
	mediaType = strings.ToLower(mediaType)
	return strings.Contains(mediaType, "html") || strings.Contains(mediaType, "xml")
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// ensureUTF8BOM prepends a UTF-8 BOM unless one is already present.
func ensureUTF8BOM(data []byte) []byte {
	if bytes.HasPrefix(data, utf8BOM) {
		return data
	}
	return append(append([]byte(nil), utf8BOM...), data...)
}

// oneFileArg checks that exactly one input was given.
func oneFileArg(fs *flag.FlagSet) error {
	if fs.NArg() != 1 {
		fs.Usage()
		return fmt.Errorf("expected exactly one input file")
	}
	return nil
}
