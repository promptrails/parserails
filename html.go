package parserails

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ReadHTMLDocument parses an HTML (or XHTML) document into structured blocks —
// headings, paragraphs, lists, tables and figures — the same [Block] shape a
// native office read produces, with no geometry. Use it for web pages and HTML
// exports; the result's Markdown/Text/Blocks and Metadata work as they do for
// an [OfficeDocument].
func ReadHTMLDocument(data []byte) (*OfficeDocument, error) {
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parserails: parse html: %w", err)
	}
	meta := htmlMetadata(root)
	body := findAtom(root, atom.Body)
	if body == nil {
		body = root
	}
	var blocks []Block
	walkHTML(body, &blocks)
	return &OfficeDocument{Format: FormatHTML, Blocks: blocks, Metadata: meta}, nil
}

// htmlDocBlocks parses one HTML/XHTML document into blocks, without metadata.
// It is what the EPUB reader uses for each content document.
func htmlDocBlocks(data []byte) ([]Block, error) {
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parserails: parse html: %w", err)
	}
	body := findAtom(root, atom.Body)
	if body == nil {
		body = root
	}
	var blocks []Block
	walkHTML(body, &blocks)
	return blocks, nil
}

// walkHTML turns an element's children into blocks. Block-level elements emit a
// block; inline content between them is gathered into paragraphs; other
// containers are recursed into.
func walkHTML(n *html.Node, blocks *[]Block) {
	var inline strings.Builder
	flush := func() {
		if t := normalizeSpace(inline.String()); t != "" {
			*blocks = append(*blocks, Block{Kind: BlockParagraph, Text: t})
		}
		inline.Reset()
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			inline.WriteString(c.Data)
			inline.WriteByte(' ')
		case html.ElementNode:
			switch c.DataAtom {
			case atom.Script, atom.Style, atom.Head, atom.Template, atom.Noscript:
				// non-content
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				flush()
				if t := inlineText(c); t != "" {
					*blocks = append(*blocks, Block{Kind: BlockHeading, Level: htmlHeadingLevel(c.DataAtom), Text: t})
				}
			case atom.P, atom.Blockquote, atom.Pre, atom.Figcaption, atom.Dd, atom.Dt:
				flush()
				if t := inlineText(c); t != "" {
					*blocks = append(*blocks, Block{Kind: BlockParagraph, Text: t})
				}
			case atom.Ul, atom.Ol:
				flush()
				emitList(c, c.DataAtom == atom.Ol, blocks)
			case atom.Table:
				flush()
				if tbl, ok := htmlTable(c); ok {
					*blocks = append(*blocks, tbl)
				}
			case atom.Img:
				flush()
				if fig, ok := imgFigure(c); ok {
					*blocks = append(*blocks, fig)
				}
			case atom.Br:
				inline.WriteByte(' ')
			default:
				if isInlineElement(c.DataAtom) {
					inline.WriteString(inlineText(c))
					inline.WriteByte(' ')
				} else {
					flush()
					walkHTML(c, blocks)
				}
			}
		}
	}
	flush()
}

// emitList turns a <ul>/<ol>'s items into list-item blocks.
func emitList(list *html.Node, ordered bool, blocks *[]Block) {
	n := 0
	for li := list.FirstChild; li != nil; li = li.NextSibling {
		if li.Type != html.ElementNode || li.DataAtom != atom.Li {
			continue
		}
		n++
		text := inlineText(li)
		if text == "" {
			continue
		}
		b := Block{Kind: BlockListItem, Text: text, Ordered: ordered}
		if ordered {
			b.Marker = fmt.Sprintf("%d.", n)
		} else {
			b.Marker = "-"
		}
		*blocks = append(*blocks, b)
	}
}

// htmlTable builds a table block from a <table>, taking a <th> row (or the
// first row) as the header.
func htmlTable(table *html.Node) (Block, bool) {
	var rows [][]Cell
	var header []Cell
	haveHeader := false

	visitRow := func(tr *html.Node) {
		var cells []Cell
		isHeader := false
		for cell := tr.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.Type != html.ElementNode {
				continue
			}
			if cell.DataAtom == atom.Th {
				isHeader = true
			}
			if cell.DataAtom == atom.Th || cell.DataAtom == atom.Td {
				cells = append(cells, Cell{Text: inlineText(cell)})
			}
		}
		if len(cells) == 0 {
			return
		}
		if isHeader && !haveHeader {
			header = cells
			haveHeader = true
			return
		}
		rows = append(rows, cells)
	}

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.DataAtom == atom.Tr {
				visitRow(c)
			} else if c.Type == html.ElementNode {
				walk(c)
			}
		}
	}
	walk(table)

	// With no <th> header, promote the first row so the table is well-formed.
	if !haveHeader && len(rows) > 0 {
		header = rows[0]
		rows = rows[1:]
	}
	if len(header) == 0 && len(rows) == 0 {
		return Block{}, false
	}
	return Block{Kind: BlockTable, Header: header, Rows: rows}, true
}

// imgFigure makes a figure block from an <img>, using its alt text as the id
// hint, else the src's base.
func imgFigure(img *html.Node) (Block, bool) {
	alt := strings.TrimSpace(htmlAttr(img, "alt"))
	src := strings.TrimSpace(htmlAttr(img, "src"))
	id := alt
	if id == "" {
		id = src
	}
	if id == "" {
		return Block{}, false
	}
	return Block{Kind: BlockFigure, ID: id}, true
}

// inlineText gathers an element's text, turning <br> into a space and skipping
// script/style, then normalizes whitespace.
func inlineText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				b.WriteString(c.Data)
			case html.ElementNode:
				switch c.DataAtom {
				case atom.Script, atom.Style:
					// skip
				case atom.Br:
					b.WriteByte(' ')
				default:
					walk(c)
				}
			}
		}
	}
	walk(n)
	return normalizeSpace(b.String())
}

// normalizeSpace collapses runs of whitespace to single spaces and trims.
func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func htmlHeadingLevel(a atom.Atom) int {
	switch a {
	case atom.H1:
		return 1
	case atom.H2:
		return 2
	case atom.H3:
		return 3
	case atom.H4:
		return 4
	case atom.H5:
		return 5
	default:
		return 6
	}
}

// isInlineElement reports whether an element is phrasing content whose text
// should flow into the surrounding paragraph rather than start a new block.
func isInlineElement(a atom.Atom) bool {
	switch a {
	case atom.A, atom.Span, atom.B, atom.I, atom.Em, atom.Strong, atom.Code,
		atom.Small, atom.Sub, atom.Sup, atom.Mark, atom.Abbr, atom.Time,
		atom.Q, atom.Cite, atom.U, atom.S, atom.Kbd, atom.Samp, atom.Var,
		atom.Label, atom.Big, atom.Tt, atom.Del, atom.Ins:
		return true
	}
	return false
}

// htmlMetadata reads <title>, relevant <meta> tags and the <html lang>.
func htmlMetadata(root *html.Node) DocumentMetadata {
	meta := DocumentMetadata{}
	if h := findAtom(root, atom.Html); h != nil {
		meta.Language = strings.TrimSpace(htmlAttr(h, "lang"))
	}
	if t := findAtom(root, atom.Title); t != nil {
		meta.Title = inlineText(t)
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.DataAtom == atom.Meta {
				switch strings.ToLower(htmlAttr(c, "name")) {
				case "author":
					meta.Author = strings.TrimSpace(htmlAttr(c, "content"))
				case "description":
					meta.Subject = strings.TrimSpace(htmlAttr(c, "content"))
				case "keywords":
					meta.Keywords = splitKeywords(htmlAttr(c, "content"))
				}
			}
			walk(c)
		}
	}
	if head := findAtom(root, atom.Head); head != nil {
		walk(head)
	}
	return meta
}

// findAtom returns the first element with the given atom in document order.
func findAtom(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findAtom(c, a); found != nil {
			return found
		}
	}
	return nil
}

// attr returns an element's attribute value, or "".
func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
