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
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(chunks))
	}
	// The second chunk should begin with a tail of the first.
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
