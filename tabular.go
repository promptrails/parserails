package parserails

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// ReadDelimitedDocument reads CSV or TSV data into a single table block. The
// delimiter (comma or tab) is detected from the first line, so both .csv and
// .tsv work without being told which. The first record becomes the table
// header.
func ReadDelimitedDocument(data []byte) (*OfficeDocument, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = detectDelimiter(data)
	r.FieldsPerRecord = -1 // allow ragged rows
	r.LazyQuotes = true

	var records [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parserails: read delimited: %w", err)
		}
		records = append(records, rec)
	}

	block := Block{Kind: BlockTable}
	if len(records) > 0 {
		block.Header = toCells(records[0])
		for _, rec := range records[1:] {
			block.Rows = append(block.Rows, toCells(rec))
		}
	}
	return &OfficeDocument{Format: FormatCSV, Blocks: []Block{block}}, nil
}

// detectDelimiter picks tab over comma when there are more tabs than commas
// outside quoted fields, defaulting to comma. Counting outside quotes keeps a
// quoted header like "Name, surname"\tAge from being read as comma-separated.
func detectDelimiter(data []byte) rune {
	const limit = 1 << 16
	if len(data) > limit {
		data = data[:limit]
	}
	var commas, tabs int
	inQuote := false
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case c == '"':
			inQuote = !inQuote
		case inQuote:
			// delimiters (and newlines) inside a quoted field don't count
		case c == '\n':
			// Decide from the first record only, like the header row.
			return pick(commas, tabs)
		case c == ',':
			commas++
		case c == '\t':
			tabs++
		}
	}
	return pick(commas, tabs)
}

func pick(commas, tabs int) rune {
	if tabs > commas {
		return '\t'
	}
	return ','
}

func toCells(record []string) []Cell {
	cells := make([]Cell, len(record))
	for i, v := range record {
		cells[i] = Cell{Text: strings.TrimSpace(v)}
	}
	return cells
}
