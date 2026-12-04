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

// detectDelimiter picks tab over comma when the first line has more tabs,
// defaulting to comma.
func detectDelimiter(data []byte) rune {
	line := data
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	if bytes.Count(line, []byte{'\t'}) > bytes.Count(line, []byte{','}) {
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
