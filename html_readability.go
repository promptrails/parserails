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

	// Only trust a sub-region when it holds most of the body's text; otherwise
	// keep the whole body (a clean page has no boilerplate to strip).
	if best != body && textLen(best)*2 < textLen(body) {
		return body
	}
	return best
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

func containsAny(hay string, words []string) bool {
	for _, w := range words {
		if strings.Contains(hay, w) {
			return true
		}
	}
	return false
}
