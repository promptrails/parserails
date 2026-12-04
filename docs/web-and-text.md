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

Headings (`<h1>`–`<h6>`), paragraphs, lists (`<ul>`/`<ol>`), tables
(`<th>`/`<td>`) and images become blocks; `<script>`/`<style>` are dropped;
inline markup flows into the surrounding text. Detection is strict — a
`<!doctype html>` or an `<html>` tag — so a plain XML file is not mistaken for
HTML.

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

## Detecting the format

[`Detect`/`Sniff`](formats.md) recognize these formats (`FormatHTML`,
`FormatEPUB`, `FormatCSV`, `FormatText`), so you can route bytes to the right
reader:

```go
switch parserails.Detect(name, data) {
case parserails.FormatHTML:
    doc, _ = parserails.ReadHTMLDocument(data)
case parserails.FormatEPUB:
    doc, _ = parserails.ReadEPUBDocument(data)
case parserails.FormatCSV:
    doc, _ = parserails.ReadDelimitedDocument(data)
}
```
