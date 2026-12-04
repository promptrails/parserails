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

// splitParagraphs splits text on blank lines and collapses interior whitespace,
// so a hard-wrapped paragraph becomes one block.
func splitParagraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, para := range strings.Split(text, "\n\n") {
		if p := strings.Join(strings.Fields(para), " "); p != "" {
			out = append(out, p)
		}
	}
	return out
}
