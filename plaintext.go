package parserails

import "strings"

// ReadTextDocument reads plain text into paragraph blocks, splitting on blank
// lines. It is the trivial end of the parsing spectrum — no structure to
// recover — but it gives .txt/.md the same [OfficeDocument] shape (Blocks,
// Markdown, Text) as every other format, so a pipeline handles it uniformly.
func ReadTextDocument(data []byte) *OfficeDocument {
	var blocks []Block
	for _, para := range splitParagraphs(string(data)) {
		blocks = append(blocks, Block{Kind: BlockParagraph, Text: para})
	}
	return &OfficeDocument{Format: FormatText, Blocks: blocks}
}

// splitParagraphs splits text on blank lines — including lines that are only
// whitespace — and collapses interior whitespace, so a hard-wrapped paragraph
// becomes one block.
func splitParagraphs(text string) []string {
	var out []string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if p := strings.Join(strings.Fields(strings.Join(cur, " ")), " "); p != "" {
			out = append(out, p)
		}
		cur = nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
		} else {
			cur = append(cur, line)
		}
	}
	flush()
	return out
}
