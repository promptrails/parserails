# Metadata

Every parsed document carries the descriptive metadata the file declares —
title, author, dates and so on — on `Document.Metadata` (PDF) and
`OfficeDocument.Metadata` (OOXML, HTML, EPUB).

```go
doc, _ := p.ParseFile(ctx, "report.pdf")
m := doc.Metadata
fmt.Println(m.Title, m.Author, m.Created, m.PageCount)
```

```go
type DocumentMetadata struct {
    Title    string
    Author   string
    Subject  string
    Keywords []string
    Creator  string    // the authoring application
    Producer string    // the application that wrote the file (PDF)
    Created  time.Time
    Modified time.Time
    Language string     // the document's declared language tag
    PageCount int       // paged formats
}
```

It is **declared, not inferred**: `Language` is the document's own language tag
(PDF `/Lang`, OOXML/HTML declarations), not a statistical guess, and a field the
format does not provide is left zero.

## Where each field comes from

| Source | How |
|--------|-----|
| PDF | the Info dictionary via PDFium (`Title`, `Author`, `Subject`, `Keywords`, `Creator`, `Producer`, `CreationDate`, `ModDate`) + page count |
| DOCX / XLSX / PPTX | `docProps/core.xml` (Dublin Core) — read with [`ReadOfficeDocument`](office.md) |
| HTML | `<title>`, `<meta name="author"/description/keywords">`, `<html lang>` |
| EPUB | the OPF `<metadata>` (`dc:title`, `dc:creator`, `dc:language`, `dc:date`) |

PDF dates (`D:YYYYMMDD…`) and OOXML/EPUB W3CDTF timestamps are parsed to UTC;
an unparseable date is left zero rather than guessed.
