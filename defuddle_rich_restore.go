package defuddle

import (
	"errors"
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

var errRichOccurrence = errors.New("invalid rich-content occurrence")

// Restoration is exact, occurrence-based, and fail closed. A completely absent
// pair denotes excluded content; a partial or duplicated pair is never guessed.
func (m *richManifest) restore(node *html.Node) (*goquery.Selection, error) {
	var buf strings.Builder
	if err := html.Render(&buf, node); err != nil {
		return nil, err
	}
	output := buf.String()
	pairs, err := m.indexOccurrences(output)
	if err != nil {
		return nil, err
	}
	cursor := 0
	var restored strings.Builder
	seen := make(map[string]bool)
	var definitions []string
	for _, p := range pairs {
		if p.start < cursor {
			return nil, fmt.Errorf("%w: crossing or nested occurrences", errRichOccurrence)
		}
		restored.WriteString(output[cursor:p.start])
		if err := html.Render(&restored, p.occurrence.node); err != nil {
			return nil, err
		}
		cursor = p.end
		if id := p.occurrence.definition; id != "" && !seen[id] {
			seen[id] = true
			definitions = append(definitions, id)
		}
	}
	restored.WriteString(output[cursor:])
	if strings.Contains(restored.String(), m.prefix) {
		return nil, fmt.Errorf("%w: unknown or residual marker", errRichOccurrence)
	}
	// Definitions need list context to preserve valid rich block children.
	if len(definitions) > 0 {
		restored.WriteString(`<section id="footnotes"><ol>`)
		for _, id := range definitions {
			if err := html.Render(&restored, m.definitions[id]); err != nil {
				return nil, err
			}
		}
		restored.WriteString(`</ol></section>`)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(restored.String()))
	if err != nil {
		return nil, err
	}
	return doc.Find("body").First(), nil
}

type richSelectedOccurrence struct {
	occurrence richOccurrence
	start, end int
}

// Index complete identities once before discarding any projection. The scan
// follows document order, which also determines the definition append order.
func (m *richManifest) indexOccurrences(output string) ([]richSelectedOccurrence, error) {
	type marker struct {
		occurrence int
		begin      bool
	}
	type location struct {
		start, end   int
		begun, ended bool
	}
	identities := make(map[string]marker, 2*len(m.occurrences))
	locations := make([]location, len(m.occurrences))
	for i, o := range m.occurrences {
		identities[o.begin] = marker{i, true}
		identities[o.end] = marker{i, false}
	}
	var order []int
	for pos := 0; pos < len(output); {
		offset := strings.Index(output[pos:], m.prefix)
		if offset < 0 {
			break
		}
		start := pos + offset
		terminator := strings.IndexByte(output[start:], ':')
		if terminator < 0 {
			return nil, fmt.Errorf("%w: unknown or malformed marker", errRichOccurrence)
		}
		end := start + terminator + 1
		identity, ok := identities[output[start:end]]
		if !ok {
			return nil, fmt.Errorf("%w: unknown or malformed marker", errRichOccurrence)
		}
		loc := &locations[identity.occurrence]
		if identity.begin {
			if loc.begun {
				return nil, fmt.Errorf("%w: incomplete or duplicate occurrence", errRichOccurrence)
			}
			loc.start, loc.begun = start, true
			order = append(order, identity.occurrence)
		} else {
			if loc.ended {
				return nil, fmt.Errorf("%w: incomplete or duplicate occurrence", errRichOccurrence)
			}
			loc.end, loc.ended = end, true
		}
		pos = end
	}
	for _, loc := range locations {
		if loc.begun != loc.ended {
			return nil, fmt.Errorf("%w: incomplete or duplicate occurrence", errRichOccurrence)
		}
		if loc.ended && loc.end < loc.start {
			return nil, fmt.Errorf("%w: reversed occurrence", errRichOccurrence)
		}
	}
	pairs := make([]richSelectedOccurrence, 0, len(order))
	for _, i := range order {
		loc := locations[i]
		pairs = append(pairs, richSelectedOccurrence{m.occurrences[i], loc.start, loc.end})
	}
	return pairs, nil
}
