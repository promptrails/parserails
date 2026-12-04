package parserails

import (
	"strings"
	"testing"
)

func TestChunkGroupsBlocksWithinLimit(t *testing.T) {
	blocks := []Block{
		{Kind: BlockHeading, Level: 1, Text: "Title", Page: 0},
		{Kind: BlockParagraph, Text: "First paragraph.", Page: 0},
		{Kind: BlockParagraph, Text: "Second paragraph.", Page: 1},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 1000})
	if len(chunks) != 1 {
		t.Fatalf("small blocks should form one chunk, got %d", len(chunks))
	}
	c := chunks[0]
	if !strings.Contains(c.Text, "# Title") || !strings.Contains(c.Text, "Second paragraph") {
		t.Errorf("chunk missing content: %q", c.Text)
	}
	if len(c.Pages) != 2 || c.Pages[0] != 0 || c.Pages[1] != 1 {
		t.Errorf("pages = %v, want [0 1]", c.Pages)
	}
	if c.Chars != len(c.Text) {
		t.Errorf("Chars=%d != len(Text)=%d", c.Chars, len(c.Text))
	}
}

func TestChunkFlushesAtSizeLimit(t *testing.T) {
	blocks := []Block{
		{Kind: BlockParagraph, Text: strings.Repeat("a", 40), Page: 0},
		{Kind: BlockParagraph, Text: strings.Repeat("b", 40), Page: 0},
		{Kind: BlockParagraph, Text: strings.Repeat("c", 40), Page: 0},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 60})
	if len(chunks) != 3 {
		t.Fatalf("each 40-char paragraph should be its own chunk under a 60 limit, got %d", len(chunks))
	}
}

func TestChunkNeverSplitsATable(t *testing.T) {
	big := Block{Kind: BlockTable, Page: 0,
		Header: []Cell{{Text: "A"}, {Text: "B"}},
		Rows:   [][]Cell{{{Text: strings.Repeat("x", 50)}, {Text: strings.Repeat("y", 50)}}},
	}
	chunks := ChunkBlocks([]Block{big}, ChunkOptions{MaxChars: 20})
	if len(chunks) != 1 {
		t.Fatalf("an oversized table must stay one chunk, got %d", len(chunks))
	}
	if !strings.Contains(chunks[0].Text, "| A | B |") {
		t.Errorf("table not rendered: %q", chunks[0].Text)
	}
}

func TestChunkSplitsOversizedParagraph(t *testing.T) {
	words := strings.Fields(strings.TrimSpace(strings.Repeat("word ", 100))) // 100 words
	blocks := []Block{{Kind: BlockParagraph, Text: strings.Join(words, " "), Page: 2}}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 50})
	if len(chunks) < 2 {
		t.Fatalf("an oversized paragraph should split into several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if c.Chars > 50+10 { // small slack for word boundaries
			t.Errorf("chunk %d is %d chars, over the limit", i, c.Chars)
		}
		if len(c.Pages) != 1 || c.Pages[0] != 2 {
			t.Errorf("chunk %d lost its page: %v", i, c.Pages)
		}
	}
}

func TestChunkOverlapRepeatsTail(t *testing.T) {
	blocks := []Block{
		{Kind: BlockParagraph, Text: "alpha bravo charlie", Page: 0},
		{Kind: BlockParagraph, Text: "delta echo foxtrot", Page: 0},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 25, Overlap: 8})
	if len(chunks) < 2 {
		t.Fatalf("expected at least 2 chunks, got %d", len(chunks))
	}
	// A later chunk should begin with the tail ("charlie") of the first.
	if !strings.Contains(chunks[1].Text, "charlie") {
		t.Errorf("overlap not applied; chunk 2 = %q", chunks[1].Text)
	}
}

func TestChunkTokenMode(t *testing.T) {
	// A counter that counts whitespace-separated words.
	words := func(s string) int { return len(strings.Fields(s)) }
	blocks := []Block{
		{Kind: BlockParagraph, Text: "one two three four five", Page: 0},
		{Kind: BlockParagraph, Text: "six seven eight nine ten", Page: 0},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxTokens: 6, TokenCounter: words})
	if len(chunks) != 2 {
		t.Fatalf("6-token limit should split two 5-word paragraphs, got %d", len(chunks))
	}
	if chunks[0].Tokens == 0 {
		t.Error("token-mode chunk should report Tokens")
	}
}

func TestChunkSplitsTableRowsWhenEnabled(t *testing.T) {
	tbl := Block{Kind: BlockTable, Header: []Cell{{Text: "A"}, {Text: "B"}}}
	for i := 0; i < 10; i++ {
		tbl.Rows = append(tbl.Rows, []Cell{{Text: "xxxxx"}, {Text: "yyyyy"}})
	}
	chunks := ChunkBlocks([]Block{tbl}, ChunkOptions{MaxChars: 60, SplitTables: true})
	if len(chunks) < 2 {
		t.Fatalf("an oversized table with SplitTables should split, got %d", len(chunks))
	}
	for i, c := range chunks {
		if !strings.Contains(c.Text, "| A | B |") {
			t.Errorf("chunk %d missing repeated header:\n%s", i, c.Text)
		}
	}
}

func TestChunkOverlapCountsTowardBudget(t *testing.T) {
	words := func(s string) int { return len(strings.Fields(s)) }
	blocks := []Block{
		{Kind: BlockHeading, Level: 1, Text: "Alpha Bravo", Page: 0},        // 2 words
		{Kind: BlockParagraph, Text: "charlie delta echo foxtrot", Page: 0}, // 4 words
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxTokens: 6, TokenCounter: words, Overlap: 20})
	for i, c := range chunks {
		if c.Tokens > 6 {
			t.Errorf("chunk %d has %d tokens, over the 6 budget (overlap not counted)", i, c.Tokens)
		}
	}
}

func TestChunkTokenModeReportsEvenWhenEqualToBytes(t *testing.T) {
	words := func(s string) int { return len(strings.Fields(s)) }
	// A single one-letter word: token count (1) equals neither suppressed.
	chunks := ChunkBlocks([]Block{{Kind: BlockParagraph, Text: "a"}}, ChunkOptions{MaxTokens: 5, TokenCounter: words})
	if len(chunks) != 1 || chunks[0].Tokens != 1 {
		t.Errorf("token-mode chunk should report Tokens=1, got %+v", chunks)
	}
}

func TestChunkOverlapCarriesProvenance(t *testing.T) {
	blocks := []Block{
		{Kind: BlockParagraph, Text: "First paragraph lives on page zero here", Page: 0},
		{Kind: BlockParagraph, Text: "Second paragraph lives on page one now", Page: 1},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 40, Overlap: 12})

	// Some chunk begins with overlap from page 0 while its own content is on
	// page 1; it must cite both pages, not only its own.
	citesBoth := false
	for _, c := range chunks {
		has0, has1 := false, false
		for _, p := range c.Pages {
			has0 = has0 || p == 0
			has1 = has1 || p == 1
		}
		if has0 && has1 {
			citesBoth = true
		}
	}
	if !citesBoth {
		t.Errorf("an overlapped chunk should cite the overlap's source page; chunks=%+v", chunks)
	}
}

func TestChunkSplitPartsRespectLimitWithOverlap(t *testing.T) {
	// 40 copies of "word " as one oversized paragraph.
	para := strings.TrimSpace(strings.Repeat("word ", 40))
	chunks := ChunkBlocks([]Block{{Kind: BlockParagraph, Text: para}}, ChunkOptions{MaxChars: 50, Overlap: 20})
	if len(chunks) < 2 {
		t.Fatalf("expected several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if c.Chars > 50 {
			t.Errorf("split chunk %d is %d chars, over the 50 limit (overlap not reserved)", i, c.Chars)
		}
	}
}

func TestChunkOverlapProvenanceSpansBlocks(t *testing.T) {
	// A short heading (page 0) + short body (page 1); a 40-byte overlap spans
	// both, so the next chunk must cite page 0 and the heading kind too.
	blocks := []Block{
		{Kind: BlockHeading, Level: 1, Text: "H0", Page: 0},
		{Kind: BlockParagraph, Text: "Body one", Page: 1},
		{Kind: BlockParagraph, Text: strings.TrimSpace(strings.Repeat("filler ", 20)), Page: 2},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 30, Overlap: 40})
	found := false
	for _, c := range chunks {
		has0, hasHeading := false, false
		for _, p := range c.Pages {
			has0 = has0 || p == 0
		}
		for _, k := range c.Kinds {
			hasHeading = hasHeading || k == BlockHeading
		}
		if has0 && hasHeading && len(c.Pages) > 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("no chunk carried the multi-block overlap's provenance; chunks=%+v", chunks)
	}
}

func TestChunkOverlapShortBodyReachesPrefix(t *testing.T) {
	// A middle chunk whose own body is shorter than the overlap: its overlap
	// must be taken from the whole emitted chunk (prefix + body), so the page
	// that prefix came from is still cited by the next chunk — not dropped
	// because only the short body was considered.
	blocks := []Block{
		{Kind: BlockParagraph, Text: "AAAAAAAAAA", Page: 0},
		{Kind: BlockParagraph, Text: "cc", Page: 1},
		{Kind: BlockParagraph, Text: "DDDDDDDDDD", Page: 2},
	}
	chunks := ChunkBlocks(blocks, ChunkOptions{MaxChars: 14, Overlap: 9})

	// The chunk that carries the page-2 body must also cite page 0, reached
	// through the short page-1 chunk's overlap.
	found := false
	for _, c := range chunks {
		if !strings.Contains(c.Text, "DDDDDDDDDD") {
			continue
		}
		has0 := false
		for _, p := range c.Pages {
			has0 = has0 || p == 0
		}
		if has0 {
			found = true
		}
	}
	if !found {
		t.Errorf("short-body overlap dropped the prefix provenance; chunks=%+v", chunks)
	}
}

// TestChunkOverlapBoundedToLimit guards against a large Overlap relative to the
// chunk limit: every chunk must still fit the limit, since the carried overlap
// is bounded to it.
func TestChunkOverlapBoundedToLimit(t *testing.T) {
	words := func(s string) int { return len(strings.Fields(s)) }
	para := strings.TrimSpace(strings.Repeat("a ", 30))
	chunks := ChunkBlocks([]Block{{Kind: BlockParagraph, Text: para}},
		ChunkOptions{MaxTokens: 6, Overlap: 20, TokenCounter: words})
	if len(chunks) < 2 {
		t.Fatalf("expected several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if got := words(c.Text); got > 6 {
			t.Errorf("chunk %d has %d tokens, over the 6-token limit:\n%q", i, got, c.Text)
		}
	}
}
