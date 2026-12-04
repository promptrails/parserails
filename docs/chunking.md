# Chunking

Retrieval and LLM pipelines need a document split into pieces small enough to
embed or fit a context window. A blind text split loses structure — it cuts
tables in half and drops the heading a passage belongs to. ParseRails chunks the
**reconstructed structure** instead: whole [blocks](markdown.md) in reading
order, never splitting a table, with the pages each chunk came from.

```go
doc, _ := p.ParseFile(ctx, "report.pdf")

chunks := doc.Chunk(parserails.ChunkOptions{
    MaxChars: 1500, // target size (bytes)
    Overlap:  200,  // repeat this many trailing bytes in the next chunk
})

for _, c := range chunks {
    embed(c.Text)          // Markdown for the chunk's blocks
    fmt.Println(c.Pages)   // pages it spans
}
```

## Options

```go
type ChunkOptions struct {
    MaxChars     int                 // target max size in bytes (default 1500)
    MaxTokens    int                 // with TokenCounter, size by tokens instead
    TokenCounter func(string) int    // measure size (e.g. your tokenizer)
    Overlap      int                 // bytes repeated between consecutive chunks
    SplitTables  bool                // allow splitting an oversized table (default: keep whole)
}
```

- **Size by tokens**: set `TokenCounter` and `MaxTokens` to size to a specific
  tokenizer — ParseRails does not depend on one.
- **Tables stay whole** by default; a table larger than the limit becomes a
  single oversized chunk rather than being cut. An oversized *paragraph* is
  split on word boundaries.
- **Overlap** repeats the tail of each chunk at the start of the next so context
  is not lost at a boundary.

## The Chunk

```go
type Chunk struct {
    Text   string      // the chunk's blocks rendered as Markdown
    Pages  []int       // pages the chunk spans
    Kinds  []BlockKind // distinct block kinds it contains
    Chars  int         // len(Text)
    Tokens int         // size per TokenCounter, when one was set
}
```

`Pages` lets a retrieved chunk be traced back to the page it came from — useful
for citations and for rendering the source with [`RenderPage`](screenshots.md).

## Chunking blocks directly

`ChunkBlocks(blocks, opts)` chunks any `[]Block`, so blocks from a native office
read, an [HTML](web-and-text.md) document or your own assembly chunk the same
way:

```go
office, _ := parserails.ReadOfficeDocument(data, parserails.FormatDOCX)
chunks := parserails.ChunkBlocks(office.Blocks, parserails.ChunkOptions{MaxChars: 1000})
```
