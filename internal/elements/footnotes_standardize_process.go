package elements

import (
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// StandardizeFootnotes rewrites all inline references and footnote definitions
// into the canonical form: <sup id="fnref:N"><a href="#fn:N">N</a></sup> for
// references and <div id="footnotes"><ol><li id="fn:N">…</li></ol></div> for
// definitions. It is the Go port of the TypeScript standardizeFootnotes method.
// TypeScript original code:
//
//	standardizeFootnotes(element: any) {
//	  const footnotes = this.collectFootnotes(element);
//	  const refs = element.querySelectorAll(FOOTNOTE_INLINE_REFERENCES);
//	  const supGroups = new Map();
//	  refs.forEach(el => { ... supGroups / replaceWith ... });
//	  supGroups.forEach((refs, container) => { ... });
//	  // rebuild list, remove originals, append new div#footnotes
//	}
func (p *FootnoteProcessor) StandardizeFootnotes(scope *goquery.Selection) {
	footnotes := p.collectFootnoteDefinitions(scope)
	nextNum := 1
	for num := range footnotes {
		if num >= nextNum {
			nextNum = num + 1
		}
	}

	processedNodes := make(map[*html.Node]bool)

	var scopeNode *html.Node
	if scope.Length() > 0 {
		scopeNode = scope.Get(0)
	}

	p.processLaTeXMLFootnotes(scope, scopeNode, footnotes, &nextNum, processedNodes)

	if len(footnotes) == 0 {
		return
	}

	// supGroups maps a *html.Node (shared <sup> container) to grouped refs.
	// We store the Selection alongside to avoid needing a FindNodes API.
	type supRef struct {
		number int
		refID  string
	}
	type supGroup struct {
		sel  *goquery.Selection
		refs []supRef
	}
	supGroups := make(map[*html.Node]*supGroup)
	supOrder := make([]*html.Node, 0) // preserve insertion order

	scope.Find(FootnoteInlineReferences).Each(func(_ int, el *goquery.Selection) {
		node := el.Get(0)
		if node == nil {
			return
		}

		// Skip nodes already handled (or descendants of an already-handled ref)
		// and nodes detached by an earlier replacement in this pass.
		connected := scopeNode == nil
		for cur := node; cur != nil; cur = cur.Parent {
			if processedNodes[cur] {
				return
			}
			if cur == scopeNode {
				connected = true
			}
		}
		if !connected {
			return
		}

		footnoteID := p.extractInlineFootnoteID(el)
		if footnoteID == "" {
			return
		}

		// Find matching collected footnote by originalID
		matchNum, matchEntry := p.findMatchingFootnote(el, footnotes, nextNum-1, footnoteID)
		if matchEntry == nil {
			return
		}

		processedNodes[node] = true

		// Assign ref ID (e.g. fnref:1 or fnref:1-2 for multi-reference)
		var refID string
		if len(matchEntry.refs) > 0 {
			refID = fmt.Sprintf("fnref:%d-%d", matchNum, len(matchEntry.refs)+1)
		} else {
			refID = fmt.Sprintf("fnref:%d", matchNum)
		}
		matchEntry.refs = append(matchEntry.refs, refID)

		container := p.findOuterFootnoteContainer(el)
		containerNode := container.Get(0)

		if goquery.NodeName(container) == "sup" {
			// Group under the shared sup node
			if _, exists := supGroups[containerNode]; !exists {
				supOrder = append(supOrder, containerNode)
				supGroups[containerNode] = &supGroup{sel: container}
			}
			supGroups[containerNode].refs = append(supGroups[containerNode].refs, supRef{matchNum, refID})
		} else {
			// Replace container directly
			processedNodes[containerNode] = true
			container.ReplaceWithHtml(p.createFootnoteRefHTML(matchNum, refID))
		}
	})

	// Replace each grouped sup with individual <sup> elements
	for _, containerNode := range supOrder {
		g := supGroups[containerNode]
		var b strings.Builder
		for _, r := range g.refs {
			b.WriteString(p.createFootnoteRefHTML(r.number, r.refID))
		}
		g.sel.ReplaceWithHtml(b.String())
	}

	// Remove original footnote lists before appending new ones
	scope.Find(FootnoteListSelectors).Remove()

	// Build new canonical list
	var listHTML strings.Builder
	listHTML.WriteString(`<div id="footnotes"><ol>`)
	for i := 1; i < nextNum; i++ {
		entry, ok := footnotes[i]
		if !ok {
			continue
		}
		listHTML.WriteString(p.createFootnoteItemHTML(i, entry.content, entry.refs))
	}
	listHTML.WriteString(`</ol></div>`)

	scope.AppendHtml(listHTML.String())
}

// processLaTeXMLFootnotes extracts inline LaTeXML (arXiv) footnotes
// (span.ltx_note.ltx_role_footnote), deduplicates repeated notes, appends them
// to footnotes with sequential numbers, and replaces them inline with <sup id="fnref:N">.
func (p *FootnoteProcessor) processLaTeXMLFootnotes(
	scope *goquery.Selection,
	scopeNode *html.Node,
	footnotes map[int]*footnoteEntry,
	nextNum *int,
	processedNodes map[*html.Node]bool,
) {
	seenNotes := make(map[string]int)

	scope.Find("span.ltx_note.ltx_role_footnote").Each(func(_ int, note *goquery.Selection) {
		node := note.Get(0)
		if node == nil || !isNodeConnectedAndUnprocessed(node, scopeNode, processedNodes) {
			return
		}

		noteContent := note.Find(".ltx_note_content").First()
		if noteContent.Length() == 0 {
			return
		}

		contentClone := noteContent.Clone()
		contentClone.Find(".ltx_note_mark, .ltx_tag_note").Remove()
		text := strings.TrimSpace(contentClone.Text())
		if text == "" {
			return
		}

		mark := strings.TrimSpace(note.Find(".ltx_note_mark").First().Text())
		dedupKey := mark + "\n" + text

		if existingNum, ok := seenNotes[dedupKey]; ok {
			entry := footnotes[existingNum]
			refID := fmt.Sprintf("fnref:%d-%d", existingNum, len(entry.refs)+1)
			entry.refs = append(entry.refs, refID)
			p.replaceWithTrackedFootnoteRef(note, existingNum, refID, processedNodes)
			return
		}

		num := *nextNum
		*nextNum++
		seenNotes[dedupKey] = num

		refID := fmt.Sprintf("fnref:%d", num)
		footnotes[num] = &footnoteEntry{
			content:    contentClone,
			originalID: "",
			refs:       []string{refID},
		}
		p.replaceWithTrackedFootnoteRef(note, num, refID, processedNodes)
	})
}

func isNodeConnectedAndUnprocessed(node, scopeNode *html.Node, processedNodes map[*html.Node]bool) bool {
	connected := scopeNode == nil
	for cur := node; cur != nil; cur = cur.Parent {
		if processedNodes[cur] {
			return false
		}
		if cur == scopeNode {
			connected = true
		}
	}
	return connected
}

func (p *FootnoteProcessor) replaceWithTrackedFootnoteRef(
	el *goquery.Selection,
	number int,
	refID string,
	processedNodes map[*html.Node]bool,
) {
	node := el.Get(0)
	if node == nil {
		return
	}
	parent := node.Parent
	prev := node.PrevSibling

	el.ReplaceWithHtml(p.createFootnoteRefHTML(number, refID))

	var inserted *html.Node
	if prev != nil {
		inserted = prev.NextSibling
	} else if parent != nil {
		inserted = parent.FirstChild
	}
	if inserted != nil {
		processedNodes[inserted] = true
	}
}

func (p *FootnoteProcessor) findMatchingFootnote(
	el *goquery.Selection,
	footnotes map[int]*footnoteEntry,
	maxNum int,
	footnoteID string,
) (int, *footnoteEntry) {
	targetID := strings.ToLower(footnoteID)
	isBibCite := goquery.NodeName(el) == "cite" && el.HasClass("ltx_cite")
	if !isBibCite {
		if href, ok := el.Attr("href"); ok && strings.Contains(strings.ToLower(href), "bib.bib") {
			isBibCite = true
		}
	}

	var firstNum int
	var firstEntry *footnoteEntry
	for num := 1; num <= maxNum; num++ {
		entry, ok := footnotes[num]
		if !ok || entry.originalID != targetID {
			continue
		}
		if firstEntry == nil {
			firstNum = num
			firstEntry = entry
		}
		isBibEntry := entry.content != nil && strings.HasPrefix(strings.ToLower(entry.content.AttrOr("id", "")), "bib.bib")
		if isBibCite == isBibEntry {
			return num, entry
		}
	}
	return firstNum, firstEntry
}
