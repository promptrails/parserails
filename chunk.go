package parserails

import (
	"strings"
	"unicode/utf8"
)

// Chunk is a slice of a document sized for embedding or an LLM context window.
// Unlike a blind text split, a chunk respects the document's structure: it is
// built from whole [Block]s in reading order, never splits a table, and records
// which pages and block kinds it came from so a retrieved chunk can be traced
// back to the page.
type Chunk struct {
	// Text is the chunk's content as Markdown (the same rendering as
	// [Document.Markdown], for the blocks in this chunk).
	Text string `json:"text"`

	// Pages are the page indexes the chunk spans, in order, deduplicated.
	Pages []int `json:"pages,omitempty"`

	// Kinds are the distinct block kinds the chunk contains, in first-seen
	// order (heading, paragraph, table, ...).
	Kinds []BlockKind `json:"kinds,omitempty"`

	// Chars is the length of Text in bytes.
	Chars int `json:"chars"`

	// Tokens is the chunk size per the configured TokenCounter, when one was
	// set; otherwise zero.
	Tokens int `json:"tokens,omitempty"`
}

// ChunkOptions tunes chunking.
type ChunkOptions struct {
	// MaxChars is the target maximum chunk size in bytes. Default 1500. It is
	// ignored when TokenCounter and MaxTokens are both set.
	MaxChars int

	// MaxTokens, with TokenCounter, sizes chunks by tokens instead of bytes.
	MaxTokens int

	// TokenCounter, when set with MaxTokens, measures a chunk's size. It lets
	// you size to a specific tokenizer without ParseRails depending on one.
	TokenCounter func(string) int

	// Overlap repeats this many trailing bytes of each chunk at the start of
	// the next, so context is not lost at a boundary. Default 0.
	Overlap int

	// SplitTables allows a table larger than the size limit to be split across
	// chunks. By default a table is kept whole even when oversized.
	SplitTables bool
}

// Chunk splits the document's reconstructed structure into [Chunk]s with the
// given options (or defaults). It is the step between parsing and embedding:
// parse a file, chunk it, embed the chunks.
func (d *Document) Chunk(opts ...ChunkOptions) []Chunk {
	var opt ChunkOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	return ChunkBlocks(d.Blocks(), opt)
}

// ChunkBlocks chunks an already-reconstructed block sequence. It is what
// [Document.Chunk] calls, exported so a caller holding blocks (from
// [Document.Blocks], a native office read, or HTML) can chunk them directly.
func ChunkBlocks(blocks []Block, opt ChunkOptions) []Chunk {
	cfg := resolveChunkOptions(opt)

	var chunks []Chunk
	var group []Block
	var prevTail string

	flush := func() {
		if len(group) == 0 {
			return
		}
		emit(&chunks, group, &prevTail, cfg)
		group = nil
	}

	for _, b := range blocks {
		// Skip empty non-structural blocks.
		if strings.TrimSpace(b.Text) == "" && b.Kind != BlockTable && b.Kind != BlockFigure {
			continue
		}

		// A single block that is itself too big: flush what we have, then split
		// it (text) or emit it whole (table/figure).
		if cfg.size(renderMarkdown([]Block{b})) > cfg.limit {
			flush()
			if (b.Kind == BlockTable || b.Kind == BlockFigure) && !cfg.splitTables {
				emit(&chunks, []Block{b}, &prevTail, cfg)
				continue
			}
			for _, part := range splitBlock(b, cfg) {
				emit(&chunks, []Block{part}, &prevTail, cfg)
			}
			continue
		}

		// Would adding this block push the group over the limit? Flush first.
		if len(group) > 0 && cfg.size(renderMarkdown(append(group, b))) > cfg.limit {
			flush()
		}
		group = append(group, b)
	}
	flush()
	return chunks
}

type chunkConfig struct {
	limit       int
	overlap     int
	splitTables bool
	size        func(string) int
}

func resolveChunkOptions(opt ChunkOptions) chunkConfig {
	useTokens := opt.TokenCounter != nil && opt.MaxTokens > 0
	cfg := chunkConfig{overlap: opt.Overlap, splitTables: opt.SplitTables}
	if useTokens {
		cfg.limit = opt.MaxTokens
		cfg.size = opt.TokenCounter
	} else {
		cfg.limit = opt.MaxChars
		if cfg.limit <= 0 {
			cfg.limit = 1500
		}
		cfg.size = func(s string) int { return len(s) }
	}
	if cfg.overlap < 0 {
		cfg.overlap = 0
	}
	return cfg
}

// emit renders a block group into a chunk, prepends the overlap tail of the
// previous chunk, appends it to chunks, and updates the tail.
func emit(chunks *[]Chunk, group []Block, prevTail *string, cfg chunkConfig) {
	body := strings.TrimRight(renderMarkdown(group), "\n")
	if body == "" {
		return
	}
	text := body
	if *prevTail != "" {
		text = *prevTail + "\n\n" + body
	}

	c := Chunk{Text: text, Chars: len(text), Pages: pagesOf(group), Kinds: kindsOf(group)}
	if cfg.size != nil {
		if n := cfg.size(text); n != len(text) {
			c.Tokens = n
		}
	}
	*chunks = append(*chunks, c)

	if cfg.overlap > 0 {
		*prevTail = tail(body, cfg.overlap)
	}
}

// tail returns the last n bytes of s, trimmed to a rune boundary and, when
// possible, to the start of a word.
func tail(s string, n int) string {
	if n >= len(s) {
		return s
	}
	t := s[len(s)-n:]
	// Align to a rune start.
	for len(t) > 0 && !utf8.RuneStart(t[0]) {
		t = t[1:]
	}
	// Prefer to start at a word boundary.
	if i := strings.IndexByte(t, ' '); i >= 0 && i < len(t)-1 {
		t = t[i+1:]
	}
	return strings.TrimSpace(t)
}

// splitBlock splits one oversized text block into blocks each within the limit,
// breaking on word boundaries.
func splitBlock(b Block, cfg chunkConfig) []Block {
	words := strings.Fields(b.Text)
	if len(words) == 0 {
		return []Block{b}
	}
	var out []Block
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		part := b
		part.Text = strings.Join(cur, " ")
		out = append(out, part)
		cur = nil
	}
	for _, w := range words {
		candidate := w
		if len(cur) > 0 {
			candidate = strings.Join(cur, " ") + " " + w
		}
		if len(cur) > 0 && cfg.size(renderMarkdown([]Block{withText(b, candidate)})) > cfg.limit {
			flush()
		}
		cur = append(cur, w)
	}
	flush()
	return out
}

func withText(b Block, text string) Block { b.Text = text; return b }

func pagesOf(group []Block) []int {
	seen := map[int]bool{}
	var pages []int
	for _, b := range group {
		if !seen[b.Page] {
			seen[b.Page] = true
			pages = append(pages, b.Page)
		}
	}
	return pages
}

func kindsOf(group []Block) []BlockKind {
	seen := map[BlockKind]bool{}
	var kinds []BlockKind
	for _, b := range group {
		if !seen[b.Kind] {
			seen[b.Kind] = true
			kinds = append(kinds, b.Kind)
		}
	}
	return kinds
}
