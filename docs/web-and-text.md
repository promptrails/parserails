# HTML, EPUB & plain formats

Alongside PDF and office documents, ParseRails reads the formats RAG inputs
actually arrive in — web pages, e-books, exports and dumps — natively, with no
LibreOffice and no geometry. They all return an
[`OfficeDocument`](office.md): the same `Blocks`, `Markdown()`, `Text()` and
[`Metadata`](metadata.md), so a pipeline handles every format the same way, and
their blocks [chunk](chunking.md) like any other.

## HTML / XHTML

```go
doc, err := parserails.ReadHTMLDocument(htmlBytes)
fmt.Println(doc.Markdown())      // headings, lists, tables reconstructed
fmt.Println(doc.Metadata.Title)  // <title>, <meta>, <html lang>
```

Headings (`<h1>`–`<h6>`), paragraphs, nested lists (`<ul>`/`<ol>`), tables
(`<th>`/`<td>`) and images become blocks; `<script>`/`<style>` are dropped;
inline markup flows into the surrounding text. Detection is strict — a
`<!doctype html>` or an `<html>` tag — so a plain XML file is not mistaken for
HTML.

### Main-content extraction

By default `ReadHTMLDocument` extracts the page's **main content** — the article
— and drops the navigation, sidebars, headers, footers and ad/share widgets
around it, which is what a RAG pipeline wants from a real web page. It prefers
the semantic `<main>`/`<article>`, then the densest content container, and falls
back to the whole `<body>` when nothing is clearly better (so a clean page or a
fragment is never gutted).

```go
// Keep the whole document (navigation and all):
doc, _ := parserails.ReadHTMLDocument(htmlBytes, parserails.HTMLOptions{FullDocument: true})

// Render links as Markdown [text](url) instead of just their text:
doc, _ = parserails.ReadHTMLDocument(htmlBytes, parserails.HTMLOptions{KeepLinks: true})
```

## EPUB

```go
doc, err := parserails.ReadEPUBDocument(epubBytes)
```

ParseRails reads the OPF package, walks the **spine** in reading order, parses
each XHTML content document with the HTML reader, and concatenates the blocks.
Metadata (title, author, language, date) comes from the OPF.

## CSV / TSV

```go
doc, err := parserails.ReadDelimitedDocument(csvBytes) // comma or tab, auto-detected
table := doc.Blocks[0]                                  // one table block
```

The delimiter is detected from the first line, and the first record becomes the
table header.

## Plain text

```go
doc := parserails.ReadTextDocument(textBytes) // paragraphs split on blank lines
```

## One call for all of them

`ReadDocument(data, format)` dispatches to the right reader — OOXML, HTML, EPUB,
CSV/TSV or plain text — so you do not have to switch yourself:

```go
format := parserails.Detect(name, data)
if format.NativelyReadable() {
    doc, err := parserails.ReadDocument(data, format)
    // doc.Markdown() / doc.Text() / doc.Blocks / doc.Metadata
}
```

The CLI parses these formats too:

```bash
parserails parse --format markdown page.html
parserails parse --format json     book.epub
parserails parse                   data.csv
```

[`Detect`/`Sniff`](formats.md) recognize them as `FormatHTML`, `FormatEPUB`,
`FormatCSV` and `FormatText`, and `Extract` reads them inside archives and
e-mail attachments.

## Known limitations

The native HTML/EPUB/CSV readers cover the common shapes a RAG pipeline meets.
A few edge cases are handled approximately — none loses content, but the result
can differ from a full HTML5/spec-perfect parse:

- **Text after a nested list.** In `<li>…text…<ul>…</ul>…more text…</li>`, the
  item's text is emitted before its nested list, so trailing text after a
  sub-list is reordered ahead of it. All content is kept; only the order of that
  trailing fragment changes.
- **`rowspan="0"`.** The HTML rule "span the rest of the row group" is not
  implemented; a `rowspan="0"` cell is treated as `rowspan="1"`.
- **Ambiguous CSV/TSV delimiter.** The delimiter is sniffed from the first
  record. When a line has an equal number of commas and tabs (e.g. a quoted
  `"Last, First"` beside a tab), comma wins. Name the file `.tsv`, or feed the
  bytes to `ReadDelimitedDocument` after choosing, when the content is genuinely
  ambiguous.
- **Extensionless CSV from a URL.** CSV has no reliable magic bytes, so an
  extensionless URL serving CSV is read as plain text. Give the URL a `.csv`
  path, or pipe the download to `parserails parse -` with a known name.
- **XHTML without an XML declaration.** A standalone `.xhtml` file with no
  `<?xml …?>` declaration and a long ASCII head is sniffed as HTML and may fall
  back to the HTML locale encoding. XHTML inside EPUB is read with the UTF-8
  default and is unaffected.
