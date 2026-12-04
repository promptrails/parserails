package parserails

import (
	"strings"
)

// Markdown renders the document as Markdown with the default options.
func (d *Document) Markdown() string { return d.MarkdownWith(BlockOptions{}) }

// MarkdownWith renders the document's reconstructed structure as Markdown:
// headings, paragraphs, lists, tables and image placeholders, in reading
// order.
//
// This is the shape LLM and RAG pipelines want — structure a plain-text dump
// throws away — and it is produced from geometry alone: no model, no network,
// no layout engine. Complex documents render imperfectly; the
// [Blocks] decomposition it is built from is available as data when you need
// to handle those cases yourself.
func (d *Document) MarkdownWith(opt BlockOptions) string {
	return renderMarkdown(d.BlocksWith(opt))
}

// renderMarkdown writes a block sequence as Markdown. It is shared by the
// spatial reconstruction and by documents read natively out of an office
// package, which produce the same blocks by other means.
func renderMarkdown(blocks []Block) string {
	var (
		b          strings.Builder
		last       BlockKind
		listWidths []int // marker width (incl. trailing space) at each list depth
	)
	for _, block := range blocks {
		text := strings.TrimSpace(block.Text)
		if text == "" && block.Kind != BlockTable && block.Kind != BlockFigure {
			continue
		}
		// A figure between list items (an item's own image) must not reset the
		// list indentation context, or the next item drops to the top level.
		if block.Kind != BlockListItem && block.Kind != BlockFigure {
			listWidths = listWidths[:0]
		}
		// Consecutive list items form one list; everything else is separated
		// by a blank line.
		if b.Len() > 0 {
			if block.Kind == BlockListItem && last == BlockListItem {
				b.WriteString("\n")
			} else {
				b.WriteString("\n\n")
			}
		}

		switch block.Kind {
		case BlockHeading:
			b.WriteString(strings.Repeat("#", clampLevel(block.Level)))
			b.WriteByte(' ')
			b.WriteString(text)
		case BlockListItem:
			// Indent to the content column of the ancestor markers, so a nested
			// list sits inside its parent item (CommonMark needs the indent to
			// reach the parent's content, which "- " and "1. " differ on).
			d := block.Indent
			indent := 0
			for i := 0; i < d && i < len(listWidths); i++ {
				indent += listWidths[i]
			}
			b.WriteString(strings.Repeat(" ", indent))
			marker := "-"
			if block.Ordered {
				marker = block.Marker
			}
			b.WriteString(marker + " " + text)
			if d > len(listWidths) {
				d = len(listWidths)
			}
			listWidths = append(listWidths[:d], len(marker)+1)
		case BlockTable:
			b.WriteString(markdownTable(block))
		case BlockFigure:
			b.WriteString("![](" + block.ID + ".png)")
		default:
			b.WriteString(text)
		}
		last = block.Kind
	}
	b.WriteString("\n")
	return b.String()
}

func clampLevel(level int) int {
	switch {
	case level < 1:
		return 1
	case level > 6:
		return 6
	}
	return level
}

// markdownTable renders a GitHub-flavoured pipe table. A table without a
// detected header row still needs one to be valid Markdown, so it gets an
// empty one.
func markdownTable(block Block) string {
	header := block.Header
	rows := block.Rows
	width := len(header)
	for _, row := range rows {
		width = max(width, len(row))
	}
	if width == 0 {
		return ""
	}
	if len(header) == 0 {
		header = make([]Cell, width)
	}

	// Built as lines and joined: a stray blank line between two rows ends the
	// table, so every renderer would drop everything after the first one.
	lines := make([]string, 0, len(rows)+2)
	lines = append(lines, renderRow(header, width), separatorRow(width))
	for _, row := range rows {
		// Rendered at its own width, not padded out to the widest row.
		// GitHub-flavoured Markdown allows a short row, and padding one
		// rebuilds exactly the rectangle a ragged table exists to avoid:
		// one wide row among thousands of narrow ones would cost a cell for
		// every column of every row.
		lines = append(lines, renderRow(row, len(row)))
	}
	return strings.Join(lines, "\n")
}

func renderRow(row []Cell, width int) string {
	var b strings.Builder
	b.WriteString("|")
	for i := 0; i < width; i++ {
		text := ""
		if i < len(row) {
			text = escapeCell(strings.TrimSpace(row[i].Text))
		}
		b.WriteString(" " + text + " |")
	}
	return b.String()
}

func separatorRow(width int) string {
	var b strings.Builder
	b.WriteString("|")
	for i := 0; i < width; i++ {
		b.WriteString(" --- |")
	}
	return b.String()
}

// escapeCell makes a cell safe for a pipe table: a literal pipe would end the
// cell, and a newline would end the row. Multi-paragraph cells keep their
// break as <br>, which GitHub-flavoured Markdown renders.
func escapeCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\n", "<br>")
}
