package parserails

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"time"
)

// ReadEPUBDocument reads an EPUB (a ZIP of XHTML content described by an OPF
// package) into structured blocks, concatenating its spine documents in reading
// order. Each content document is parsed with the same HTML reader, so the
// result has the usual Blocks/Markdown/Text plus metadata from the OPF.
func ReadEPUBDocument(data []byte) (*OfficeDocument, error) {
	doc, _, err := readEPUB(data, -1)
	return doc, err
}

// readEPUB reads an EPUB, bounding the total decompressed content to maxBytes
// (negative = unbounded). The bound guards against a small EPUB whose spine
// decompresses to far more than its file size, which matters when it is read
// inside Extract's byte budget. When content is dropped because the bound was
// reached, it returns the partial document together with errLimitReached, so a
// caller can tell a truncated book from a complete one.
func readEPUB(data []byte, maxBytes int64) (*OfficeDocument, int64, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, 0, fmt.Errorf("parserails: read epub: %w", err)
	}

	// Metadata (container.xml, OPF) is decompressed and charged against the same
	// budget as the chapters, so it cannot bypass the limit. The metadata cap is
	// the smaller of the remaining budget and a defensive ceiling.
	var read int64
	metaCap := func() int64 {
		const ceiling = 4 << 20
		if maxBytes < 0 {
			return ceiling
		}
		if rem := maxBytes - read; rem < ceiling {
			return rem
		}
		return ceiling
	}

	containerData, _, err := readEntryCapped(zr, "META-INF/container.xml", metaCap())
	read += int64(len(containerData))
	if err != nil {
		return nil, read, fmt.Errorf("parserails: epub has no container.xml: %w", err)
	}
	opfPath, err := parseContainer(containerData)
	if err != nil {
		return nil, read, err
	}

	opfData, _, err := readEntryCapped(zr, opfPath, metaCap())
	read += int64(len(opfData))
	if err != nil {
		return nil, read, fmt.Errorf("parserails: read epub package: %w", err)
	}

	var pkg opfPackage
	if err := xml.Unmarshal(opfData, &pkg); err != nil {
		return nil, read, fmt.Errorf("parserails: parse epub package: %w", err)
	}

	href := make(map[string]opfItem, len(pkg.Manifest.Items))
	for _, it := range pkg.Manifest.Items {
		href[it.ID] = it
	}
	opfDir := path.Dir(opfPath)

	var blocks []Block
	truncated := false
	var spineErr error
	for _, ref := range pkg.Spine.ItemRefs {
		it, ok := href[ref.IDRef]
		if !ok || !isXHTMLMedia(it.MediaType) {
			continue
		}
		cap := int64(-1) // unbounded
		if maxBytes >= 0 {
			if read >= maxBytes {
				truncated = true // spine content remains but the budget is spent
				break
			}
			cap = maxBytes - read
		}
		content, cut, err := readEntryCapped(zr, resolveHref(opfDir, it.Href), cap)
		read += int64(len(content)) // charge even a failed/partial read
		if err != nil {
			if spineErr == nil {
				spineErr = fmt.Errorf("parserails: epub chapter %q: %w", it.Href, err)
			}
			continue
		}
		if cut {
			truncated = true
		}
		bl, err := htmlDocBlocks(content)
		if err != nil {
			if spineErr == nil {
				spineErr = fmt.Errorf("parserails: parse epub chapter %q: %w", it.Href, err)
			}
			continue
		}
		blocks = append(blocks, bl...)
	}

	doc := &OfficeDocument{Format: FormatEPUB, Blocks: blocks, Metadata: pkg.metadata()}
	switch {
	case truncated:
		return doc, read, fmt.Errorf("%w: EPUB content exceeded the byte budget", errLimitReached)
	case spineErr != nil:
		return doc, read, spineErr
	default:
		return doc, read, nil
	}
}

// readEntryCapped reads a zip entry, decompressing at most cap bytes (negative
// = maxChildBytes). It reports whether the entry was cut short by the cap.
func readEntryCapped(zr *zip.Reader, name string, cap int64) (data []byte, truncated bool, err error) {
	if cap < 0 {
		cap = maxChildBytes
	}
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, false, err
		}
		defer func() { _ = rc.Close() }()
		// io.ReadAll returns the bytes decompressed so far alongside an error
		// (e.g. a checksum failure); keep them so the caller charges the work.
		data, err = io.ReadAll(io.LimitReader(rc, cap+1))
		if err != nil {
			return data, false, err
		}
		if int64(len(data)) > cap {
			return data[:cap], true, nil
		}
		return data, false, nil
	}
	return nil, false, fmt.Errorf("parserails: %s missing from package", name)
}

type opfItem struct {
	ID        string `xml:"id,attr"`
	Href      string `xml:"href,attr"`
	MediaType string `xml:"media-type,attr"`
}

type opfPackage struct {
	Metadata struct {
		Title    string `xml:"http://purl.org/dc/elements/1.1/ title"`
		Creator  string `xml:"http://purl.org/dc/elements/1.1/ creator"`
		Subject  string `xml:"http://purl.org/dc/elements/1.1/ subject"`
		Language string `xml:"http://purl.org/dc/elements/1.1/ language"`
		Date     string `xml:"http://purl.org/dc/elements/1.1/ date"`
	} `xml:"metadata"`
	Manifest struct {
		Items []opfItem `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		ItemRefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func (p opfPackage) metadata() DocumentMetadata {
	return DocumentMetadata{
		Title:    strings.TrimSpace(p.Metadata.Title),
		Author:   strings.TrimSpace(p.Metadata.Creator),
		Subject:  strings.TrimSpace(p.Metadata.Subject),
		Language: strings.TrimSpace(p.Metadata.Language),
		Created:  parseEPUBDate(p.Metadata.Date),
	}
}

// parseContainer reads the OPF package path from META-INF/container.xml.
func parseContainer(data []byte) (string, error) {
	var container struct {
		Rootfiles []struct {
			FullPath string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(data, &container); err != nil {
		return "", fmt.Errorf("parserails: parse epub container: %w", err)
	}
	if len(container.Rootfiles) == 0 || container.Rootfiles[0].FullPath == "" {
		return "", fmt.Errorf("parserails: epub container names no package")
	}
	return container.Rootfiles[0].FullPath, nil
}

// resolveHref resolves a manifest href (relative to the OPF directory,
// possibly URL-encoded and with a fragment) to a ZIP entry path.
func resolveHref(opfDir, href string) string {
	if i := strings.IndexByte(href, '#'); i >= 0 {
		href = href[:i]
	}
	if decoded, err := url.PathUnescape(href); err == nil {
		href = decoded
	}
	if opfDir == "." || opfDir == "" {
		return path.Clean(href)
	}
	return path.Clean(opfDir + "/" + href)
}

func isXHTMLMedia(mt string) bool {
	mt = strings.ToLower(strings.TrimSpace(mt))
	return strings.Contains(mt, "xhtml") || mt == "text/html"
}

// parseEPUBDate parses an OPF dc:date, which may be a full RFC 3339 timestamp,
// a date, or just a year.
func parseEPUBDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, "2006-01-02", "2006-01", "2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
