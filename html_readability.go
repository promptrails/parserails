package parserails

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// pickMainContent finds the subtree that holds a page's main content, so a RAG
// pipeline is not fed the navigation, sidebars and footers around it. It prefers
// the semantic <main>/<article> elements, then the highest-scoring content
// container by text density, and falls back to the whole <body> when no
// candidate is clearly better — so a clean page or a fragment is never gutted.
func pickMainContent(root *html.Node) *html.Node {
	body := bodyOf(root)

	if m := findAtom(body, atom.Main); m != nil && textLen(m) > 200 {
		return m
	}
	if a := bestOfAtom(body, atom.Article); a != nil && textLen(a) > 200 {
		return a
	}

	best := body
	bestScore := 0.0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || !isContentCandidate(c.DataAtom) {
				continue
			}
			if matchesBoilerplate(c) {
				continue
			}
			if s := scoreNode(c); s > bestScore {
				bestScore = s
				best = c
			}
			walk(c)
		}
	}
	walk(body)

	// Only narrow to a sub-region when little real content sits outside it.
	// A clean page may keep its heading and a closing paragraph as direct body
	// children while the bulk is in a plain <div>; narrowing to that div would
	// silently drop them. So keep the body unless the non-boilerplate text
	// outside the candidate is small next to what the candidate holds.
	if best != body {
		outside := substantiveTextOutside(body, best)
		if outside > textLen(best)/5 {
			return body
		}
	}
	return best
}

// substantiveTextOutside sums the non-boilerplate text in body that is not
// inside keep — the content that narrowing to keep would discard (boilerplate
// is dropped anyway, so it does not count).
func substantiveTextOutside(body, keep *html.Node) int {
	total := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c == keep:
				// the region we would keep; its text is not lost
			case c.Type == html.TextNode:
				total += len(normalizeSpace(c.Data))
			case c.Type == html.ElementNode && !isBoilerplateElement(c):
				walk(c)
			}
		}
	}
	walk(body)
	return total
}

// isBoilerplateElement reports whether an element is page furniture the content
// walker strips, so its text is not counted as content lost by narrowing.
func isBoilerplateElement(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Head, atom.Template, atom.Noscript,
		atom.Nav, atom.Aside, atom.Footer, atom.Form:
		return true
	}
	return matchesBoilerplate(n)
}

func isContentCandidate(a atom.Atom) bool {
	switch a {
	case atom.Div, atom.Section, atom.Article, atom.Main:
		return true
	}
	return false
}

// bestOfAtom returns the element of the given atom with the most text.
func bestOfAtom(root *html.Node, a atom.Atom) *html.Node {
	var best *html.Node
	bestLen := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.DataAtom == a {
			if l := textLen(n); l > bestLen {
				bestLen = l
				best = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return best
}

// scoreNode scores a container as main content: more text is better, a high
// link density (a menu) is worse, and a content-sounding class/id helps.
func scoreNode(n *html.Node) float64 {
	text := textLen(n)
	if text < 100 {
		return 0
	}
	density := float64(linkTextLen(n)) / float64(text+1)
	score := float64(text) * (1 - density)
	if matchesContent(n) {
		score *= 1.5
	}
	return score
}

func textLen(n *html.Node) int {
	return len(normalizeSpace(nodeText(n)))
}

// linkTextLen is the length of text inside <a> descendants.
func linkTextLen(n *html.Node) int {
	total := 0
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.DataAtom == atom.A {
				total += len(normalizeSpace(nodeText(c)))
				continue
			}
			walk(c)
		}
	}
	walk(n)
	return total
}

var boilerplateWords = []string{
	"nav", "navbar", "menu", "sidebar", "side-bar", "footer", "masthead",
	"comment", "share", "social", "related", "promo", "advert", "adsense",
	"sponsor", "banner", "cookie", "popup", "modal", "breadcrumb",
	"pagination", "widget", "subscribe", "newsletter", "skip-link",
}

var contentWords = []string{"article", "content", "post", "entry", "story", "main", "body", "prose"}

// matchesBoilerplate reports whether an element's id/class/role reads as page
// furniture.
func matchesBoilerplate(n *html.Node) bool {
	return containsAny(elementHay(n), boilerplateWords)
}

// matchesContent reports whether an element's id/class reads as main content.
func matchesContent(n *html.Node) bool {
	return containsAny(elementHay(n), contentWords)
}

func elementHay(n *html.Node) string {
	return strings.ToLower(htmlAttr(n, "id") + " " + htmlAttr(n, "class") + " " + htmlAttr(n, "role"))
}

// containsAny reports whether hay contains any of the words at a token
// boundary — bounded on both sides by the start/end of the string or a
// non-letter/digit character. This matches "nav", "main-nav" and "share-button"
// without the false positives of raw substring matching ("navy" is not nav,
// "shared" is not share).
func containsAny(hay string, words []string) bool {
	for _, w := range words {
		for from := 0; ; {
			i := strings.Index(hay[from:], w)
			if i < 0 {
				break
			}
			i += from
			beforeOK := i == 0 || !isWordByte(hay[i-1])
			if beforeOK && endsAtBoundary(hay, i+len(w)) {
				return true
			}
			from = i + 1
		}
	}
	return false
}

// isWordByte reports whether b is an ASCII letter or digit (the class/id tokens
// are lowercased ASCII identifiers).
func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// endsAtBoundary reports whether position i in hay is a token boundary, allowing
// a single trailing "s" so a plural class like "comments" or "sidebars" still
// matches "comment"/"sidebar" while "navy"/"shared" do not match "nav"/"share".
func endsAtBoundary(hay string, i int) bool {
	if i == len(hay) || !isWordByte(hay[i]) {
		return true
	}
	if hay[i] == 's' && (i+1 == len(hay) || !isWordByte(hay[i+1])) {
		return true
	}
	return false
}
