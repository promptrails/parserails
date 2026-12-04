package parserails

import "fmt"

// ReadDocument reads a non-PDF, non-image document into structured blocks,
// dispatching by format: OOXML (DOCX/XLSX/PPTX), HTML, EPUB, CSV/TSV and plain
// text. It is the native path — no LibreOffice, no geometry — and returns the
// same [OfficeDocument] shape for every format, so a caller can handle them
// uniformly.
//
// For PDF and image input, or office documents rendered through LibreOffice when
// you need word coordinates, use [Parser.ParseData]/[Parser.ParseFile] instead.
func ReadDocument(data []byte, format Format) (*OfficeDocument, error) {
	switch {
	case format.IsOOXML():
		return ReadOfficeDocument(data, format)
	case format == FormatHTML:
		return ReadHTMLDocument(data)
	case format == FormatEPUB:
		return ReadEPUBDocument(data)
	case format == FormatCSV:
		return ReadDelimitedDocument(data)
	case format == FormatText:
		return ReadTextDocument(data), nil
	default:
		return nil, fmt.Errorf("parserails: %s is not a natively-readable document format", format)
	}
}

// NativelyReadable reports whether [ReadDocument] handles the format.
func (f Format) NativelyReadable() bool {
	return f.IsOOXML() || f == FormatHTML || f == FormatEPUB || f == FormatCSV || f == FormatText
}
