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
	// Render depths relative to the shallowest list item in this sequence, so a
	// chunk that begins part-way into a nested list (its parent emitted in an
	// earlier chunk) does not reparent sibling items under one another.
	baseIndent := minListIndent(blocks)
	for _, block := range blocks {
		text := strings.TrimSpace(block.Text)
		if text == "" && block.Kind != BlockTable && block.Kind != BlockFigure {
			continue
		}
		// An item's OWN image (a figure the list walker marked with Indent>0)
		// must not reset the list indentation, or the next item drops to the top
		// level. A standalone figure after a list resets it like any other block.
		ownedFigure := block.Kind == BlockFigure && block.Indent > 0
		if block.Kind != BlockListItem && !ownedFigure {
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
			d := block.Indent - baseIndent
			if d < 0 {
				d = 0
			}
			if d > maxListDepth {
				d = maxListDepth
			}
			// Pad any ancestor depth not yet seen with a default marker width, so
			// items at the same depth indent equally even when the first one in
			// this sequence is itself nested.
			for len(listWidths) < d {
				listWidths = append(listWidths, len("- "))
			}
			indent := 0
			for i := 0; i < d; i++ {
				indent += listWidths[i]
			}
			b.WriteString(strings.Repeat(" ", indent))
			marker := "-"
			if block.Ordered {
				marker = block.Marker
			}
			b.WriteString(marker + " " + text)
			listWidths = append(listWidths[:d], len(marker)+1)
		case BlockCode:
			// Preformatted: emit a fenced block with the text verbatim, so its
			// line breaks and indentation survive. The fence is longer than any
			// backtick run in the content, so a code sample that itself contains
			// ``` cannot close the block early.
			fence := codeFence(block.Text)
			b.WriteString(fence + "\n")
			b.WriteString(block.Text)
			if !strings.HasSuffix(block.Text, "\n") {
				b.WriteByte('\n')
			}
			b.WriteString(fence)
		case BlockTable:
			b.WriteString(markdownTable(block))
		case BlockFigure:
			// An item's own image: indent it to the current list content column
			// so it stays inside the item instead of ending the list (and, under
			// a wide marker like "100.", being read as an indented code block).
			indent := 0
			for _, w := range listWidths {
				indent += w
			}
			b.WriteString(strings.Repeat(" ", indent))
			b.WriteString("![](" + block.ID + ".png)")
		default:
			b.WriteString(text)
		}
		last = block.Kind
	}
	b.WriteString("\n")
	return b.String()
}

// maxListDepth bounds how deeply a list item is indented, so a pathologically
// nested document cannot drive unbounded indentation and padding.
const maxListDepth = 32

// minListIndent is the smallest Indent among the renderable list items in a
// sequence (0 when there are none). renderMarkdown subtracts it so a sequence
// that starts part-way into a nested list is rendered from a consistent base.
func minListIndent(blocks []Block) int {
	min := -1
	for _, block := range blocks {
		if block.Kind != BlockListItem {
			continue
		}
		if strings.TrimSpace(block.Text) == "" {
			continue
		}
		if min < 0 || block.Indent < min {
			min = block.Indent
		}
	}
	if min < 0 {
		return 0
	}
	return min
}

// codeFence returns a backtick fence at least three long and longer than any
// run of backticks inside s, so the content cannot close the fence early.
func codeFence(s string) string {
	longest, run := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	n := 3
	if longest+1 > n {
		n = longest + 1
	}
	return strings.Repeat("`", n)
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
