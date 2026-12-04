package parserails

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

// parseHTML decodes the document from its declared charset (html.Parse needs
// UTF-8 and does not do this itself) and parses it. An XHTML document's XML
// declaration wins over the HTML charset heuristic, which otherwise defaults an
// ASCII-headed UTF-8 XHTML page to Windows-1252 and corrupts its text.
func parseHTML(data []byte) (*html.Node, error) {
	// A UTF-8 BOM is authoritative: consume it and parse as UTF-8, ignoring any
	// in-document <meta charset>/<?xml encoding?> (which an upstream transcoder
	// may have left stale after pinning the bytes with a BOM). Left in place the
	// BOM would reach html.Parse as body text and displace the head.
	if rest, ok := stripUTF8BOM(data); ok {
		return html.Parse(bytes.NewReader(rest))
	}
	if enc, isXML := xmlEncoding(data); isXML {
		if enc == "" || strings.EqualFold(enc, "utf-8") {
			return html.Parse(bytes.NewReader(data)) // XML default is UTF-8
		}
		if r, err := charset.NewReaderLabel(enc, bytes.NewReader(data)); err == nil {
			return html.Parse(r)
		}
	}
	r, err := charset.NewReader(bytes.NewReader(data), "")
	if err != nil {
		r = bytes.NewReader(data) // undetectable charset: parse the bytes as-is
	}
	return html.Parse(r)
}

// bomUTF8 is the UTF-8 byte-order mark.
var bomUTF8 = []byte{0xEF, 0xBB, 0xBF}

// stripUTF8BOM removes a leading UTF-8 BOM, reporting whether one was present.
func stripUTF8BOM(data []byte) ([]byte, bool) {
	if bytes.HasPrefix(data, bomUTF8) {
		return data[len(bomUTF8):], true
	}
	return data, false
}

// xmlEncoding reads the encoding from a leading <?xml ...?> declaration. The
// second return is true when the document has such a declaration (it is XHTML);
// a declaration with no encoding means UTF-8.
func xmlEncoding(data []byte) (string, bool) {
	head := data
	if len(head) > 256 {
		head = head[:256]
	}
	head = bytes.TrimPrefix(head, bomUTF8) // UTF-8 BOM
	s := strings.TrimLeft(string(head), " \t\r\n")
	if !strings.HasPrefix(s, "<?xml") {
		return "", false
	}
	decl := s
	if i := strings.Index(decl, "?>"); i >= 0 {
		decl = decl[:i]
	}
	if i := strings.Index(decl, "encoding"); i >= 0 {
		rest := strings.TrimLeft(decl[i+len("encoding"):], " \t\r\n")
		if strings.HasPrefix(rest, "=") { // XML allows whitespace around the '='
			rest = strings.TrimLeft(rest[1:], " \t\r\n")
			if len(rest) > 1 && (rest[0] == '"' || rest[0] == '\'') {
				if j := strings.IndexByte(rest[1:], rest[0]); j >= 0 {
					return rest[1 : 1+j], true
				}
			}
		}
	}
	return "", true
}

// HTMLOptions tunes HTML reading.
type HTMLOptions struct {
	// FullDocument keeps the whole <body>. By default ReadHTMLDocument extracts
	// the main content — the article — and strips navigation, sidebars,
	// headers, footers and similar boilerplate, which is what a RAG pipeline
	// wants from a web page.
	FullDocument bool

	// KeepLinks renders an <a href> as a Markdown link [text](url) instead of
	// just its text. Off by default.
	KeepLinks bool
}

// ReadHTMLDocument parses an HTML (or XHTML) document into structured blocks —
// headings, paragraphs, lists (nested), tables and figures — the same [Block]
// shape a native office read produces, with no geometry. By default it extracts
// the page's main content, dropping boilerplate; pass HTMLOptions.FullDocument
// to keep everything. Metadata comes from <title>, <meta> and <html lang>.
func ReadHTMLDocument(data []byte, opts ...HTMLOptions) (*OfficeDocument, error) {
	var opt HTMLOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	root, err := parseHTML(data)
	if err != nil {
		return nil, fmt.Errorf("parserails: parse html: %w", err)
	}

	meta := htmlMetadata(root)
	content := bodyOf(root)
	strip := false
	if !opt.FullDocument {
		content = pickMainContent(root)
		strip = true
	}

	w := htmlWalker{strip: strip, links: opt.KeepLinks}
	var blocks []Block
	w.walk(content, &blocks)
	return &OfficeDocument{Format: FormatHTML, Blocks: blocks, Metadata: meta}, nil
}

// parseXHTML parses an XHTML document, whose default encoding is UTF-8 (unlike
// HTML's locale heuristic). It honors an XML encoding declaration and a UTF-16
// BOM but does not fall back to Windows-1252, which would corrupt a UTF-8
// chapter with a long ASCII head.
func parseXHTML(data []byte) (*html.Node, error) {
	// A UTF-8 BOM wins over any XML encoding declaration: consume it and parse
	// as UTF-8, so a transcoded chapter is not decoded a second time.
	if rest, ok := stripUTF8BOM(data); ok {
		return html.Parse(bytes.NewReader(rest))
	}
	if enc, isXML := xmlEncoding(data); isXML && enc != "" && !strings.EqualFold(enc, "utf-8") {
		if r, err := charset.NewReaderLabel(enc, bytes.NewReader(data)); err == nil {
			return html.Parse(r)
		}
	}
	if len(data) >= 2 && ((data[0] == 0xFE && data[1] == 0xFF) || (data[0] == 0xFF && data[1] == 0xFE)) {
		if r, err := charset.NewReader(bytes.NewReader(data), ""); err == nil {
			return html.Parse(r)
		}
	}
	return html.Parse(bytes.NewReader(data)) // UTF-8
}

// htmlDocBlocks parses one HTML/XHTML document into blocks (full content, no
// boilerplate stripping). It is what the EPUB reader uses for each content
// document, whose markup is already clean and UTF-8 by default.
func htmlDocBlocks(data []byte) ([]Block, error) {
	root, err := parseXHTML(data)
	if err != nil {
		return nil, fmt.Errorf("parserails: parse html: %w", err)
	}
	w := htmlWalker{}
	var blocks []Block
	w.walk(bodyOf(root), &blocks)
	return blocks, nil
}

func bodyOf(root *html.Node) *html.Node {
	if b := findAtom(root, atom.Body); b != nil {
		return b
	}
	return root
}

// htmlWalker turns a subtree into blocks.
type htmlWalker struct {
	strip bool // drop navigation/sidebar/footer chrome
	links bool // render <a> as a Markdown link
}

// walk emits blocks for an element's children. Phrasing (inline) content
// between block elements is gathered into paragraphs; headings, lists, tables
// and images become their own blocks; other elements are recursed into.
func (w htmlWalker) walk(n *html.Node, blocks *[]Block) {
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
		case html.ElementNode:
			if w.skipElement(c) {
				continue
			}
			switch {
			case isHeadingAtom(c.DataAtom):
				flush()
				if t := normalizeSpace(w.gatherInline(c)); t != "" {
					*blocks = append(*blocks, Block{Kind: BlockHeading, Level: htmlHeadingLevel(c.DataAtom), Text: t})
				}
				w.emitFigures(c, blocks)
			case c.DataAtom == atom.Pre:
				// Preformatted: whitespace is significant (code, ASCII tables),
				// so keep it verbatim instead of collapsing it to a paragraph.
				flush()
				if t := strings.Trim(nodeText(c), "\n"); strings.TrimSpace(t) != "" {
					*blocks = append(*blocks, Block{Kind: BlockCode, Text: t})
				}
				w.emitFigures(c, blocks)
			case c.DataAtom == atom.P:
				flush()
				if t := normalizeSpace(w.gatherInline(c)); t != "" {
					*blocks = append(*blocks, Block{Kind: BlockParagraph, Text: t})
				}
				w.emitFigures(c, blocks)
			case c.DataAtom == atom.Ul || c.DataAtom == atom.Ol:
				flush()
				w.emitList(c, c.DataAtom == atom.Ol, 0, blocks)
			case c.DataAtom == atom.Table:
				flush()
				if tbl, ok := w.htmlTable(c); ok {
					*blocks = append(*blocks, tbl)
				}
			case c.DataAtom == atom.Img:
				flush()
				if fig, ok := imgFigure(c); ok {
					*blocks = append(*blocks, fig)
				}
			case c.DataAtom == atom.Br:
				inline.WriteByte(' ')
			case isInlineElement(c.DataAtom) && !containsImg(c):
				// gatherInlineNode (not gatherInline) so a top-level <a> still
				// renders as a link when KeepLinks is set.
				inline.WriteString(w.gatherInlineNode(c))
			default:
				// A container (div, section, blockquote, dd, …) or an inline
				// element wrapping an image: recurse for nested structure.
				flush()
				w.walk(c, blocks)
			}
		}
	}
	flush()
}

// skipElement reports whether an element is non-content (script/style/head) or,
// when stripping chrome, page furniture (nav/aside/footer/form or an element
// whose class/id reads as boilerplate).
func (w htmlWalker) skipElement(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Head, atom.Template, atom.Noscript:
		return true
	}
	if !w.strip {
		return false
	}
	switch n.DataAtom {
	case atom.Nav, atom.Aside, atom.Footer, atom.Form:
		return true
	}
	// <header> is not stripped: a page-level header sits outside the chosen main
	// content and is excluded by selection, while an <article>'s own <header>
	// (which holds its title) is real content.
	return matchesBoilerplate(n)
}

// emitList turns a <ul>/<ol>'s items into list-item blocks, recursing into
// nested lists with an increasing indent.
func (w htmlWalker) emitList(list *html.Node, ordered bool, depth int, blocks *[]Block) {
	// Ordered lists honor start, reversed and per-item value.
	num, step := 1, 1
	if ordered {
		hasStart := false
		if s := htmlAttr(list, "start"); s != "" {
			if v, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				num, hasStart = v, true
			}
		}
		if hasAttr(list, "reversed") {
			step = -1
			if !hasStart {
				num = countListItems(list) // reversed defaults to the item count
			}
		}
	}
	for li := list.FirstChild; li != nil; li = li.NextSibling {
		if li.Type != html.ElementNode || li.DataAtom != atom.Li {
			continue
		}
		if ordered {
			if v := htmlAttr(li, "value"); v != "" {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					num = n
				}
			}
		}
		text, figures, nested := w.scanListItem(li)
		if t := normalizeSpace(text); t != "" {
			b := Block{Kind: BlockListItem, Text: t, Ordered: ordered, Indent: depth}
			if ordered {
				b.Marker = fmt.Sprintf("%d.", num)
			} else {
				b.Marker = "-"
			}
			*blocks = append(*blocks, b)
		}
		if ordered {
			num += step
		}
		// Mark these as the item's OWN figures (Indent>0) so the Markdown
		// renderer keeps them inside the list item instead of treating them as a
		// standalone figure that ends the list.
		for _, fig := range figures {
			fig.Indent = depth + 1
			*blocks = append(*blocks, fig)
		}
		for _, nl := range nested {
			w.emitList(nl, nl.DataAtom == atom.Ol, depth+1, blocks)
		}
	}
}

// scanListItem gathers a list item's own text, its own figures, and the nested
// lists to recurse into — all in one pass, stopping at a nested <ul>/<ol> (and
// reaching one through intervening containers) so a nested list's text and
// figures are not also attributed to this item.
func (w htmlWalker) scanListItem(li *html.Node) (text string, figures []Block, nested []*html.Node) {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				b.WriteString(c.Data)
			case c.Type != html.ElementNode:
			case w.skipElement(c): // non-content, or stripped boilerplate (share widgets, …)
			case c.DataAtom == atom.Ul || c.DataAtom == atom.Ol:
				nested = append(nested, c) // its own text/figures come from recursion
			case c.DataAtom == atom.Img:
				if fig, ok := imgFigure(c); ok {
					figures = append(figures, fig)
				}
			case c.DataAtom == atom.Br:
				b.WriteByte(' ')
			case isInlineElement(c.DataAtom):
				b.WriteString(w.gatherInlineNode(c))
				w.emitFigures(c, &figures) // e.g. <a><img></a>
			default:
				// A block container inside the item: keep a boundary and descend
				// to find its text, figures and any nested lists.
				b.WriteByte(' ')
				walk(c)
				b.WriteByte(' ')
			}
		}
	}
	walk(li)
	return b.String(), figures, nested
}

// htmlTable builds a table block from a <table>, taking a <th> row (or the
// first row) as the header. It lays cells onto a grid so colspan and rowspan
// keep every value under its correct column.
func (w htmlWalker) htmlTable(table *html.Node) (Block, bool) {
	var rows [][]Cell
	var header []Cell
	haveHeader := false
	carries := map[int]*rowspanCarry{} // column -> cell carried down by a rowspan

	visitRow := func(tr *html.Node) {
		cells := make([]*html.Node, 0)
		for cell := tr.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.Type == html.ElementNode && (cell.DataAtom == atom.Th || cell.DataAtom == atom.Td) {
				cells = append(cells, cell)
			}
		}
		if len(cells) == 0 && len(carries) == 0 {
			return
		}

		var row []Cell
		isHeader := false
		col, ci := 0, 0
		// Keep going while explicit cells remain or a rowspan carry still sits at
		// or beyond the current column — a short row must still advance the
		// carries past it, or later values land under the wrong column.
		for ci < len(cells) || hasCarryFrom(carries, col) {
			if c := carries[col]; c != nil {
				row = append(row, Cell{}) // position occupied by a rowspan above
				c.rowsLeft--
				if c.rowsLeft <= 0 {
					delete(carries, col)
				}
				col++
				continue
			}
			if ci >= len(cells) {
				col++ // a gap before a later carry; leave the column empty
				continue
			}
			cell := cells[ci]
			ci++
			// A <th scope="row"> labels its row, not the table; it must not
			// promote the whole row to the header.
			if cell.DataAtom == atom.Th && !strings.EqualFold(htmlAttr(cell, "scope"), "row") {
				isHeader = true
			}
			text := normalizeSpace(w.gatherInline(cell))
			colspan := clampSpan(attrInt(cell, "colspan", 1))
			rowspan := clampSpan(attrInt(cell, "rowspan", 1))
			if len(row) > maxTableCells { // guard against span-driven blow-up
				break
			}
			for k := 0; k < colspan; k++ {
				c := Cell{}
				if k == 0 {
					c.Text = text
				}
				row = append(row, c)
				if rowspan > 1 {
					carries[col+k] = &rowspanCarry{rowsLeft: rowspan - 1}
				}
			}
			col += colspan
		}

		if isHeader && !haveHeader {
			header = row
			haveHeader = true
			return
		}
		rows = append(rows, row)
	}

	var walkRows func(*html.Node)
	walkRows = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.DataAtom {
			case atom.Tr:
				visitRow(c)
			case atom.Thead, atom.Tbody, atom.Tfoot:
				// A rowspan cannot cross a row-group boundary.
				clear(carries)
				walkRows(c)
				clear(carries)
			default:
				walkRows(c)
			}
		}
	}
	walkRows(table)

	if !haveHeader && len(rows) > 0 {
		header = rows[0]
		rows = rows[1:]
	}
	if len(header) == 0 && len(rows) == 0 {
		return Block{}, false
	}
	return Block{Kind: BlockTable, Header: header, Rows: rows}, true
}

type rowspanCarry struct{ rowsLeft int }

// Table span and size bounds, to keep a hostile colspan/rowspan from exhausting
// memory. 1000 is the HTML colspan maximum; the per-row cap bounds the grid.
const (
	maxSpan       = 1000
	maxTableCells = 4096
)

// attrInt reads an integer attribute, clamped to at least 1, with a default.
func attrInt(n *html.Node, key string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(htmlAttr(n, key))); err == nil && v >= 1 {
		return v
	}
	return def
}

// countListItems counts a list's direct <li> children.
func countListItems(list *html.Node) int {
	n := 0
	for c := list.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.Li {
			n++
		}
	}
	return n
}

// clampSpan bounds a colspan/rowspan to a sane maximum.
func clampSpan(n int) int {
	if n > maxSpan {
		return maxSpan
	}
	return n
}

// hasCarryFrom reports whether any rowspan carry sits at column col or beyond.
func hasCarryFrom(carries map[int]*rowspanCarry, col int) bool {
	for c := range carries {
		if c >= col {
			return true
		}
	}
	return false
}

// emitFigures emits a figure block for each <img> descendant.
func (w htmlWalker) emitFigures(n *html.Node, blocks *[]Block) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || w.skipElement(c) {
				continue
			}
			if c.DataAtom == atom.Img {
				if fig, ok := imgFigure(c); ok {
					*blocks = append(*blocks, fig)
				}
				continue
			}
			walk(c)
		}
	}
	walk(n)
}

// imgFigure makes a figure block from an <img>, using its alt text as the id
// hint, else the src.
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

// gatherInline returns an element's phrasing content as raw text (no
// normalization), rendering <a> as a Markdown link when KeepLinks is set and
// turning <br> into a space. normalizeSpace is applied by the caller once.
func (w htmlWalker) gatherInline(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(w.gatherInlineNode(c))
	}
	return b.String()
}

func (w htmlWalker) gatherInlineNode(c *html.Node) string {
	switch c.Type {
	case html.TextNode:
		return c.Data
	case html.ElementNode:
		if w.skipElement(c) {
			return "" // non-content (script/style/…) or stripped boilerplate
		}
		switch c.DataAtom {
		case atom.Br:
			return " "
		case atom.A:
			text := w.gatherInline(c)
			if href := strings.TrimSpace(htmlAttr(c, "href")); w.links && href != "" {
				if t := strings.TrimSpace(normalizeSpace(text)); t != "" {
					return "[" + t + "](" + href + ")"
				}
			}
			return text
		default:
			// Pad a block-level descendant with spaces so adjacent blocks inside
			// a cell or list item (e.g. <td><p>A</p><p>B</p></td>) do not merge
			// into "AB"; inline markup stays tight.
			if isInlineElement(c.DataAtom) {
				return w.gatherInline(c)
			}
			return " " + w.gatherInline(c) + " "
		}
	}
	return ""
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

func isHeadingAtom(a atom.Atom) bool {
	switch a {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return true
	}
	return false
}

// isInlineElement reports whether an element is phrasing content whose text
// flows into the surrounding paragraph rather than starting a new block.
func isInlineElement(a atom.Atom) bool {
	switch a {
	case atom.A, atom.Span, atom.B, atom.I, atom.Em, atom.Strong, atom.Code,
		atom.Small, atom.Sub, atom.Sup, atom.Mark, atom.Abbr, atom.Time,
		atom.Q, atom.Cite, atom.U, atom.S, atom.Kbd, atom.Samp, atom.Var,
		atom.Label, atom.Big, atom.Tt, atom.Del, atom.Ins, atom.Bdi, atom.Bdo,
		atom.Wbr:
		return true
	}
	return false
}

func containsImg(n *html.Node) bool {
	if n.Type == html.ElementNode && n.DataAtom == atom.Img {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if containsImg(c) {
			return true
		}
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
		meta.Title = normalizeSpace(nodeText(t))
	}
	if head := findAtom(root, atom.Head); head != nil {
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

// htmlAttr returns an element's attribute value, or "".
func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// hasAttr reports whether an element has the attribute (for boolean attributes
// like `reversed` whose value is empty).
func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

// nodeText gathers all descendant text verbatim.
func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				b.WriteString(c.Data)
			case html.ElementNode:
				if c.DataAtom != atom.Script && c.DataAtom != atom.Style {
					walk(c)
				}
			}
		}
	}
	walk(n)
	return b.String()
}
