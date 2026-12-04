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
	var ov carry // overlap carried from the previous chunk

	flush := func() {
		if len(group) == 0 {
			return
		}
		emit(&chunks, group, &ov, cfg)
		group = nil
	}

	for _, b := range blocks {
		// Skip empty non-structural blocks.
		if strings.TrimSpace(b.Text) == "" && b.Kind != BlockTable && b.Kind != BlockFigure {
			continue
		}

		// Adding this block to the group would (with the overlap that gets
		// prepended) exceed the limit: flush the group first. This runs before
		// the single-block check so the overlap it leaves is accounted for.
		if len(group) > 0 && cfg.size(withOverlap(ov.text, renderMarkdown(append(group, b)))) > cfg.limit {
			flush()
		}

		// A single block that, with the overlap now pending, is itself too big:
		// split it (text or table rows) or, for a figure / an un-splittable
		// table, emit it whole.
		if cfg.size(withOverlap(ov.text, renderMarkdown([]Block{b}))) > cfg.limit {
			flush()
			budget := cfg.splitBudget()
			var parts []Block
			switch {
			case b.Kind == BlockTable && cfg.splitTables:
				parts = splitTable(b, cfg, budget)
			case b.Kind == BlockTable || b.Kind == BlockFigure:
				parts = []Block{b}
			case b.Kind == BlockCode:
				// Code's whitespace is significant: split on line boundaries, never
				// word boundaries, so indentation and line breaks survive.
				parts = splitCode(b, cfg, budget)
			default:
				parts = splitBlock(b, cfg, budget)
			}
			for _, part := range parts {
				emit(&chunks, []Block{part}, &ov, cfg)
			}
			continue
		}

		group = append(group, b)
	}
	flush()
	return chunks
}

// carry is the overlap text from the previous chunk and the pages/kinds of
// every block it spans, so a chunk that begins with overlap still reports where
// that text came from.
type carry struct {
	text  string
	pages []int
	kinds []BlockKind
	has   bool
}

// withOverlap prepends overlap text to a chunk body.
func withOverlap(tail, body string) string {
	if tail == "" {
		return body
	}
	return tail + "\n\n" + body
}

// splitBudget is the size a split part targets, leaving room for the overlap
// prepended to every part (not just the first). cfg.overlap is a byte count and
// an upper bound on its size in tokens, so reserving it is safe in token mode.
func (cfg chunkConfig) splitBudget() int {
	budget := cfg.limit
	if cfg.overlap > 0 {
		budget -= cfg.overlap + cfg.size("\n\n")
	}
	if budget < 1 {
		budget = 1
	}
	return budget
}

type chunkConfig struct {
	limit       int
	overlap     int
	splitTables bool
	tokenMode   bool
	size        func(string) int
}

func resolveChunkOptions(opt ChunkOptions) chunkConfig {
	useTokens := opt.TokenCounter != nil && opt.MaxTokens > 0
	cfg := chunkConfig{overlap: opt.Overlap, splitTables: opt.SplitTables, tokenMode: useTokens}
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

// emit renders a block group into a chunk, prepending the previous chunk's
// overlap (and its provenance), appends it to chunks, and updates the overlap.
func emit(chunks *[]Chunk, group []Block, ov *carry, cfg chunkConfig) {
	body := strings.TrimRight(renderMarkdown(group), "\n")
	if body == "" {
		return
	}
	text := withOverlap(ov.text, body)

	pages := pagesOf(group)
	kinds := kindsOf(group)
	if ov.has {
		// The overlap repeats the previous chunk's tail; credit the pages and
		// kinds it spans so the chunk can still be cited to its real sources.
		pages = mergeInts(ov.pages, pages)
		kinds = mergeKinds(ov.kinds, kinds)
	}

	c := Chunk{Text: text, Chars: len(text), Pages: pages, Kinds: kinds}
	if cfg.tokenMode {
		c.Tokens = cfg.size(text)
	}
	*chunks = append(*chunks, c)

	if cfg.overlap > 0 {
		// Take the overlap from the whole emitted chunk, so a short body still
		// carries a full overlap (reaching back into the prefix when needed),
		// then bound it to the chunk limit so a large overlap cannot by itself
		// push the next chunk over budget.
		nextPages, nextKinds := overlapProvenance(group, cfg.overlap)
		if len(body) < cfg.overlap {
			nextPages, nextKinds = pages, kinds // the tail reaches into the carried-in text
		}
		if ovText := cfg.boundOverlap(tail(text, cfg.overlap)); ovText != "" {
			*ov = carry{text: ovText, pages: nextPages, kinds: nextKinds, has: true}
		} else {
			*ov = carry{}
		}
	} else {
		*ov = carry{}
	}
}

// boundOverlap trims an overlap from the front (keeping the most recent words)
// until it fits within the chunk limit measured by the configured counter,
// leaving room for the separator and at least a little body. Without this a
// large Overlap relative to the limit would make every chunk exceed it.
func (cfg chunkConfig) boundOverlap(s string) string {
	budget := cfg.limit - cfg.size("\n\n") - 1
	if budget < 0 {
		budget = 0
	}
	for s != "" && cfg.size(s) > budget {
		i := strings.IndexByte(s, ' ')
		if i < 0 {
			return "" // a single oversized token: drop the overlap entirely
		}
		s = strings.TrimLeft(s[i+1:], " ")
	}
	return s
}

// overlapProvenance returns the pages and kinds of the trailing blocks whose
// rendered text makes up (at least) the last overlapBytes of the group — i.e.
// the blocks the overlap is drawn from — in document order.
func overlapProvenance(group []Block, overlapBytes int) ([]int, []BlockKind) {
	sum := 0
	cut := len(group)
	for i := len(group) - 1; i >= 0; i-- {
		cut = i
		sum += len(renderMarkdown([]Block{group[i]}))
		if sum >= overlapBytes {
			break
		}
	}
	return pagesOf(group[cut:]), kindsOf(group[cut:])
}

// mergeInts prepends the items of a to b, dropping duplicates, preserving order.
func mergeInts(a, b []int) []int {
	seen := make(map[int]bool, len(b))
	for _, v := range b {
		seen[v] = true
	}
	out := make([]int, 0, len(a)+len(b))
	for _, v := range a {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return append(out, b...)
}

// mergeKinds prepends the items of a to b, dropping duplicates, preserving order.
func mergeKinds(a, b []BlockKind) []BlockKind {
	seen := make(map[BlockKind]bool, len(b))
	for _, v := range b {
		seen[v] = true
	}
	out := make([]BlockKind, 0, len(a)+len(b))
	for _, v := range a {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return append(out, b...)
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

// splitBlock splits one oversized text block into blocks each within budget,
// breaking on word boundaries.
func splitBlock(b Block, cfg chunkConfig, budget int) []Block {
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
		if len(cur) > 0 && cfg.size(renderMarkdown([]Block{withText(b, candidate)})) > budget {
			flush()
		}
		cur = append(cur, w)
	}
	flush()
	return out
}

// splitTable splits an oversized table into tables each within budget, repeating
// the header on every part so each chunk is a well-formed table.
func splitTable(b Block, cfg chunkConfig, budget int) []Block {
	if len(b.Rows) == 0 {
		return []Block{b}
	}
	var out []Block
	var cur [][]Cell
	flush := func() {
		if len(cur) == 0 {
			return
		}
		part := b
		part.Rows = append([][]Cell(nil), cur...)
		out = append(out, part)
		cur = nil
	}
	for _, row := range b.Rows {
		if len(cur) > 0 {
			trial := b
			trial.Rows = append(append([][]Cell(nil), cur...), row)
			if cfg.size(renderMarkdown([]Block{trial})) > budget {
				flush()
			}
		}
		cur = append(cur, row)
	}
	flush()
	if len(out) == 0 {
		return []Block{b}
	}
	return out
}

// splitCode splits an oversized code block on line boundaries, each part within
// budget, preserving whitespace. A single line longer than the budget is kept
// whole rather than broken mid-line, since breaking code changes its meaning.
func splitCode(b Block, cfg chunkConfig, budget int) []Block {
	lines := strings.Split(b.Text, "\n")
	var out []Block
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		out = append(out, withText(b, strings.Join(cur, "\n")))
		cur = nil
	}
	for _, ln := range lines {
		if len(cur) > 0 {
			trial := strings.Join(append(append([]string(nil), cur...), ln), "\n")
			if cfg.size(renderMarkdown([]Block{withText(b, trial)})) > budget {
				flush()
			}
		}
		cur = append(cur, ln)
	}
	flush()
	if len(out) == 0 {
		return []Block{b}
	}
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
