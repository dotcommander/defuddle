package defuddle

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

func richRestoreManifest(count int) *richManifest {
	m := &richManifest{prefix: "DFRtestX", definitions: make(map[string]*html.Node)}
	for i := range count {
		n := &html.Node{Type: html.ElementNode, Data: "code"}
		n.AppendChild(&html.Node{Type: html.TextNode, Data: fmt.Sprintf("code-%d", i)})
		m.occurrences = append(m.occurrences, richOccurrence{
			begin: fmt.Sprintf("%s%dB:", m.prefix, i),
			end:   fmt.Sprintf("%s%dE:", m.prefix, i),
			node:  n,
		})
	}
	return m
}

func richRestoreProjection(o richOccurrence) string {
	return o.begin + " projection " + o.end
}

func TestRichRestoreRejectsInvalidMarkers(t *testing.T) {
	t.Parallel()
	m := richRestoreManifest(2)
	a, b := m.occurrences[0], m.occurrences[1]
	for name, source := range map[string]string{
		"missing end":           a.begin,
		"missing begin":         a.end,
		"duplicate begin":       a.begin + richRestoreProjection(a),
		"duplicate end":         richRestoreProjection(a) + a.end,
		"duplicate pair":        richRestoreProjection(a) + richRestoreProjection(a),
		"reversed":              a.end + a.begin,
		"nested":                a.begin + richRestoreProjection(b) + a.end,
		"crossing":              a.begin + b.begin + a.end + b.end,
		"unknown in projection": a.begin + m.prefix + "200B:" + a.end,
		"malformed suffix":      a.begin + m.prefix + "1Bextra:" + a.end,
		"unterminated":          richRestoreProjection(a) + m.prefix + "0B",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, err := goquery.NewDocumentFromReader(strings.NewReader("<body>" + source + "</body>"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = m.restore(doc.Find("body").Get(0))
			if !errors.Is(err, errRichOccurrence) {
				t.Fatalf("expected invalid occurrence, got %v", err)
			}
		})
	}
}

func TestRichRestoreDocumentAndDefinitionOrder(t *testing.T) {
	t.Parallel()
	m := richRestoreManifest(12)
	for _, id := range []string{"first", "second", "excluded"} {
		n := &html.Node{Type: html.ElementNode, Data: "li", Attr: []html.Attribute{{Key: "id", Val: id}}}
		n.AppendChild(&html.Node{Type: html.TextNode, Data: id})
		m.definitions[id] = n
	}
	m.occurrences[10].definition = "second"
	m.occurrences[1].definition = "first"
	m.occurrences[0].definition = "second"
	m.occurrences[2].definition = "excluded"
	source := richRestoreProjection(m.occurrences[10]) + "prose" + richRestoreProjection(m.occurrences[1]) + richRestoreProjection(m.occurrences[0])
	doc, err := goquery.NewDocumentFromReader(strings.NewReader("<body>" + source + "</body>"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := m.restore(doc.Find("body").Get(0))
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Find("code").Map(func(_ int, s *goquery.Selection) string { return s.Text() }); strings.Join(got, ",") != "code-10,code-1,code-0" {
		t.Fatalf("restored code order: %v", got)
	}
	if got := result.Find("li").Map(func(_ int, s *goquery.Selection) string { return s.AttrOr("id", "") }); strings.Join(got, ",") != "second,first" {
		t.Fatalf("definition order: %v", got)
	}
	if strings.Contains(result.Text(), m.prefix) || !strings.Contains(result.Text(), "prose") {
		t.Fatalf("marker residue or missing adjacent prose: %s", result.Text())
	}
}

func TestRichRestoreManyReorderedOccurrences(t *testing.T) {
	t.Parallel()
	const count = 2048
	m := richRestoreManifest(count)
	var source strings.Builder
	source.WriteString("<body>")
	for i := count - 1; i >= 0; i-- {
		source.WriteString(richRestoreProjection(m.occurrences[i]))
	}
	source.WriteString("</body>")
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(source.String()))
	if err != nil {
		t.Fatal(err)
	}
	result, err := m.restore(doc.Find("body").Get(0))
	if err != nil {
		t.Fatal(err)
	}
	codes := result.Find("code")
	if codes.Length() != count || codes.First().Text() != "code-2047" || codes.Last().Text() != "code-0" {
		t.Fatalf("unexpected restoration: count=%d first=%q last=%q", codes.Length(), codes.First().Text(), codes.Last().Text())
	}
}

func BenchmarkRichOccurrenceIndex(b *testing.B) {
	for _, count := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			m := richRestoreManifest(count)
			var source strings.Builder
			for i := count - 1; i >= 0; i-- {
				source.WriteString(richRestoreProjection(m.occurrences[i]))
			}
			output := source.String()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := m.indexOccurrences(output); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
