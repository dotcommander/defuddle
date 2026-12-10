package standardize

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/dotcommander/defuddle/internal/metadata"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpstream_InlinePunctuationAndQuotes(t *testing.T) {
	t.Parallel()

	html := `<html><body><article><p><span>` +
		`<span>“</span><span>hello</span><span>”</span> <span>foo</span><span>—bar</span> <span>baz</span><span>’s</span>` +
		`</span></p></article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)

	article := doc.Find("article")
	removeEmptyLines(article, doc, false)

	got := article.Find("p").Text()
	assert.Equal(t, `“hello” foo—bar baz’s`, got)
}

func TestUpstream_TightInlineElements(t *testing.T) {
	t.Parallel()

	t.Run("sub sup code stay tight", func(t *testing.T) {
		t.Parallel()
		html := `<html><body><article><p><span><span>H</span><sub>2</sub><span>O</span> <span>and</span> <span>x</span><sup>2</sup><span>y</span> <span>and</span> <span>foo</span><code>bar</code><span>baz</span></span></p></article></body></html>`
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
		require.NoError(t, err)

		article := doc.Find("article")
		removeEmptyLines(article, doc, false)

		got := article.Find("p").Text()
		assert.Equal(t, "H2O and x2y and foobarbaz", got)
	})

	t.Run("footnote ref sup stays tight before and spaces after", func(t *testing.T) {
		t.Parallel()
		html := `<html><body><article><p><span><span>Word</span><sup id="fnref:1"><a href="#fn:1">1</a></sup><span>next</span></span></p></article></body></html>`
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
		require.NoError(t, err)

		article := doc.Find("article")
		removeEmptyLines(article, doc, false)

		got := article.Find("p").Text()
		assert.Equal(t, "Word1 next", got)
	})
}

func TestUpstream_FrenchLanguagePunctuation(t *testing.T) {
	t.Parallel()

	t.Run("french preserves space before colon and exclamation", func(t *testing.T) {
		t.Parallel()
		for _, lang := range []string{"fr", "fr-FR", "FR_CA"} {
			html := `<html><body><article><p>Bonjour ! Note : ceci , cela .</p></article></body></html>`
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
			require.NoError(t, err)

			article := doc.Find("article")
			Content(article, &metadata.Metadata{Language: lang}, doc, false)

			got := article.Find("p").Text()
			assert.Equal(t, "Bonjour ! Note : ceci, cela.", got, "lang=%s", lang)
		}
	})

	t.Run("non-french and nil metadata remove space before colon and exclamation", func(t *testing.T) {
		t.Parallel()
		for _, meta := range []*metadata.Metadata{nil, {Language: "en"}} {
			html := `<html><body><article><p>Hello ! Note : this , that .</p></article></body></html>`
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
			require.NoError(t, err)

			article := doc.Find("article")
			Content(article, meta, doc, false)

			got := article.Find("p").Text()
			assert.Equal(t, "Hello! Note: this, that.", got)
		}
	})
}

func TestUpstream_IsPermalinkAnchorSkipsFootnoteRefs(t *testing.T) {
	t.Parallel()

	html := `<html><body><article>` +
		`<h2>Section Title<sup id="fnref:1"><a href="#fn:1">1</a></sup> <a href="#section-title" class="permalink">#</a></h2>` +
		`<h3>Another<sup><a href="#fn:2">2</a></sup></h3>` +
		`</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)

	article := doc.Find("article")
	removeHeadingAnchors(article)

	assert.Equal(t, 1, article.Find(`h2 sup#fnref\:1 a[href="#fn:1"]`).Length())
	assert.Equal(t, 0, article.Find("h2 a.permalink").Length())
	assert.Equal(t, 1, article.Find(`h3 sup a[href="#fn:2"]`).Length())
}

func TestUpstream_WrapPreformattedCode(t *testing.T) {
	t.Parallel()

	t.Run("wraps standalone code with br and replaces br with newline", func(t *testing.T) {
		t.Parallel()
		html := `<html><body><article><p><code>line1<br/>line2</code></p></article></body></html>`
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
		require.NoError(t, err)

		article := doc.Find("article")
		wrapPreformattedCode(article)

		preCode := article.Find("pre > code")
		require.Equal(t, 1, preCode.Length())
		assert.Equal(t, "line1\nline2", preCode.Text())
		assert.Equal(t, 0, preCode.Find("br").Length())
	})

	t.Run("wraps standalone multiline code", func(t *testing.T) {
		t.Parallel()
		html := "<html><body><article><div><code>line1\nline2</code></div></article></body></html>"
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
		require.NoError(t, err)

		article := doc.Find("article")
		wrapPreformattedCode(article)

		assert.Equal(t, 1, article.Find("pre > code").Length())
	})

	t.Run("does not wrap code in table cell or mixed inline text", func(t *testing.T) {
		t.Parallel()
		html := `<html><body><article>` +
			`<table><tr><td><code>a<br/>b</code></td><th><code>c<br/>d</code></th></tr></table>` +
			`<p>prefix <code>e<br/>f</code></p>` +
			`</article></body></html>`
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
		require.NoError(t, err)

		article := doc.Find("article")
		wrapPreformattedCode(article)

		assert.Equal(t, 0, article.Find("pre").Length())
	})
}

func TestUpstream_MathEmptyElementPreservation(t *testing.T) {
	t.Parallel()

	html := `<html><body><article>` +
		`<math data-latex="\quad"><mspace width="1em"></mspace></math>` +
		`<math><mrow><mspace></mspace></mrow></math>` +
		`<p>   </p>` +
		`</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	require.NoError(t, err)

	article := doc.Find("article")
	removeEmptyElements(article, false)

	assert.Equal(t, 2, article.Find("math").Length())
	assert.Equal(t, 2, article.Find("math mspace").Length())
	assert.Equal(t, 1, article.Find("math mrow").Length())
	assert.Equal(t, 0, article.Find("p").Length())
}
