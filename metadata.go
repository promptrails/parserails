package parserails

import (
	"strings"
	"time"
)

// DocumentMetadata is a document's descriptive metadata, as declared by the
// file (not inferred). Fields a format does not provide are left zero.
type DocumentMetadata struct {
	Title    string   `json:"title,omitempty"`
	Author   string   `json:"author,omitempty"`
	Subject  string   `json:"subject,omitempty"`
	Keywords []string `json:"keywords,omitempty"`

	// Creator is the application that authored the content; Producer is the one
	// that wrote the file (PDF distinguishes them).
	Creator  string `json:"creator,omitempty"`
	Producer string `json:"producer,omitempty"`

	// Created and Modified are the declared timestamps, when present and
	// parseable.
	Created  time.Time `json:"created,omitempty"`
	Modified time.Time `json:"modified,omitempty"`

	// Language is the document's declared language tag (PDF /Lang, OOXML
	// settings), when present — not a statistical guess.
	Language string `json:"language,omitempty"`

	// PageCount is the number of pages, for paged formats.
	PageCount int `json:"page_count,omitempty"`
}

// splitKeywords splits a keywords string on the common separators (comma,
// semicolon, or whitespace runs) and trims the parts.
func splitKeywords(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';'
	})
	var out []string
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// parsePDFDate parses a PDF date string, "D:YYYYMMDDHHmmSSOHH'mm'" (most parts
// optional), into a time. A value it cannot parse yields the zero time.
func parsePDFDate(s string) time.Time {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "D:")
	if len(s) < 4 {
		return time.Time{}
	}
	// Normalize the timezone part: PDF uses "+HH'mm'" or "Z"; Go wants "+HHmm".
	tz := ""
	if i := strings.IndexAny(s, "+-Z"); i >= 0 {
		tzRaw := s[i:]
		s = s[:i]
		tzRaw = strings.ReplaceAll(tzRaw, "'", "")
		switch {
		case strings.HasPrefix(tzRaw, "Z"):
			tz = "+0000"
		case len(tzRaw) >= 5: // +HHmm
			tz = tzRaw[:5]
		case len(tzRaw) == 3: // +HH
			tz = tzRaw + "00"
		}
	}
	// Pad the datetime part to YYYYMMDDHHMMSS with sensible defaults.
	for len(s) < 14 {
		switch len(s) {
		case 4: // year only -> January
			s += "01"
		case 6: // + day
			s += "01"
		default:
			s += "0"
		}
	}
	s = s[:14]
	layout := "20060102150405"
	if tz != "" {
		s += tz
		layout += "-0700"
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
