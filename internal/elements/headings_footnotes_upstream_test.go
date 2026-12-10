package elements

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestHeadingsPreserveMathAndFootnoteRefs(t *testing.T) {
	input := `<html><body><article>
		<h2 id="sec-1" class="heading"><a href="#sec-1">#</a> Energy <math><mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup></math><sup id="fnref:1"><a href="#fn:1">1</a></sup><span class="perm"><a href="#sec-1">¶</a></span></h2>
		<h3 id="plain"><a href="#plain">#</a> Plain Heading</h3>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}

	article := doc.Find("article")
	ProcessHeadingsInScope(article, DefaultHeadingProcessingOptions())

	h2 := article.Find("h2").First()
	if h2.Find(`a[href="#sec-1"]`).Length() != 0 {
		t.Fatalf("expected #sec-1 permalink anchor to be stripped")
	}
	if h2.Find("span.perm").Length() != 0 {
		t.Fatalf("expected span.perm containing permalink anchor to be stripped")
	}
	if h2.Find("math").Length() != 1 {
		htmlStr, _ := h2.Html()
		t.Fatalf("expected <math> element to be preserved, got: %s", htmlStr)
	}
	if h2.Find(`sup[id="fnref:1"] a[href="#fn:1"]`).Length() != 1 {
		htmlStr, _ := h2.Html()
		t.Fatalf("expected <sup id=\"fnref:1\"><a href=\"#fn:1\">1</a></sup> to be preserved, got: %s", htmlStr)
	}
	if !strings.Contains(h2.Text(), "Energy") {
		t.Fatalf("expected heading text to retain 'Energy', got: %q", h2.Text())
	}

	h3 := article.Find("h3").First()
	if got := strings.TrimSpace(h3.Text()); got != "Plain Heading" {
		t.Fatalf("expected plain heading text 'Plain Heading', got %q", got)
	}
}

func TestLaTeXMLFootnotesAndDeduplication(t *testing.T) {
	input := `<html><body><article>
		<p>First claim<span class="ltx_note ltx_role_footnote"><sup class="ltx_note_mark">1</sup><span class="ltx_note_content"><span class="ltx_tag ltx_tag_note">1</span>First <em>note</em> body.</span></span>.</p>
		<p>Repeated claim<span class="ltx_note ltx_role_footnote"><sup class="ltx_note_mark">1</sup><span class="ltx_note_content"><span class="ltx_tag ltx_tag_note">1</span>First <em>note</em> body.</span></span>.</p>
		<p>Empty note<span class="ltx_note ltx_role_footnote"><sup class="ltx_note_mark">2</sup><span class="ltx_note_content"><span class="ltx_tag ltx_tag_note">2</span>   </span></span>.</p>
		<p>Second unique<span class="ltx_note ltx_role_footnote"><sup class="ltx_note_mark">3</sup><span class="ltx_note_content"><span class="ltx_tag ltx_tag_note">3</span>Second note body.</span></span>.</p>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}

	article := doc.Find("article")
	StandardizeFootnotesInScope(doc, article)

	if article.Find(`sup[id="fnref:1"] a[href="#fn:1"]`).Length() != 1 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected fnref:1 -> #fn:1, got: %s", htmlStr)
	}
	if article.Find(`sup[id="fnref:1-2"] a[href="#fn:1"]`).Length() != 1 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected repeated note to use fnref:1-2 -> #fn:1, got: %s", htmlStr)
	}
	if article.Find(`sup[id="fnref:2"] a[href="#fn:2"]`).Length() != 1 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected second unique note to be numbered 2, got: %s", htmlStr)
	}
	if got := article.Find("#footnotes li").Length(); got != 2 {
		t.Fatalf("expected 2 footnote definitions (empty skipped, duplicate merged), got %d", got)
	}
	if got := article.Find(`#footnotes li[id="fn:1"] a.footnote-backref`).Length(); got != 2 {
		t.Fatalf("expected 2 backlinks for deduplicated fn:1, got %d", got)
	}
	if article.Find("#footnotes .ltx_note_mark, #footnotes .ltx_tag_note").Length() != 0 {
		t.Fatalf("expected .ltx_note_mark and .ltx_tag_note to be stripped from definitions")
	}
}

func TestMultiCollectionFootnotesAndLaTeXMLCoexistence(t *testing.T) {
	input := `<html><body><article>
		<p>Standard ref<a href="#fn:1">1</a>, bib ref<cite class="ltx_cite"><a href="#bib.bib1">1</a></cite>, and inline note<span class="ltx_note ltx_role_footnote"><sup class="ltx_note_mark">1</sup><span class="ltx_note_content"><span class="ltx_tag ltx_tag_note">1</span>Inline arXiv note</span></span>.</p>
		<div class="footnotes"><ol>
			<li id="fn:1">Standard footnote one</li>
		</ol></div>
		<ul class="ltx_biblist">
			<li id="bib.bib1">Bibliography item one</li>
		</ul>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}

	article := doc.Find("article")
	StandardizeFootnotesInScope(doc, article)

	items := article.Find("#footnotes li")
	if items.Length() != 3 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected 3 footnote definitions without collision/overwrite, got %d; html=%s", items.Length(), htmlStr)
	}

	if got := article.Find(`sup[id="fnref:1"] a[href="#fn:1"]`).Length(); got != 1 {
		t.Fatalf("expected exactly 1 fnref:1, got %d", got)
	}
	if got := article.Find(`sup[id="fnref:2"] a[href="#fn:2"]`).Length(); got != 1 {
		t.Fatalf("expected exactly 1 fnref:2, got %d", got)
	}
	if got := article.Find(`sup[id="fnref:3"] a[href="#fn:3"]`).Length(); got != 1 {
		t.Fatalf("expected exactly 1 fnref:3, got %d", got)
	}
	if !strings.Contains(items.Eq(0).Text(), "Standard footnote one") {
		t.Fatalf("expected fn:1 to be Standard footnote one, got %q", items.Eq(0).Text())
	}
	if !strings.Contains(items.Eq(1).Text(), "Bibliography item one") {
		t.Fatalf("expected fn:2 to be Bibliography item one, got %q", items.Eq(1).Text())
	}
	if !strings.Contains(items.Eq(2).Text(), "Inline arXiv note") {
		t.Fatalf("expected fn:3 to be Inline arXiv note, got %q", items.Eq(2).Text())
	}
}

func TestMultiCollectionFootnotesBiblistBeforeFootnotes(t *testing.T) {
	t.Parallel()

	input := `<html><body><article>
		<p>Standard ref<a href="#fn:1">1</a> and bib ref<cite class="ltx_cite"><a href="#bib.bib1">1</a></cite>.</p>
		<ul class="ltx_biblist">
			<li id="bib.bib1">Bibliography item one</li>
		</ul>
		<div class="footnotes"><ol>
			<li id="fn:1">Standard footnote one</li>
		</ol></div>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}

	article := doc.Find("article")
	StandardizeFootnotesInScope(doc, article)

	items := article.Find("#footnotes li")
	if items.Length() != 2 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected 2 footnote definitions, got %d; html=%s", items.Length(), htmlStr)
	}

	if got := items.Eq(0).AttrOr("id", ""); got != "fn:1" {
		t.Fatalf("expected first definition id fn:1, got %q", got)
	}
	if !strings.Contains(items.Eq(0).Text(), "Bibliography item one") {
		t.Fatalf("expected fn:1 to be Bibliography item one, got %q", items.Eq(0).Text())
	}
	if got := items.Eq(0).Find(`a.footnote-backref[href="#fnref:1"]`).Length(); got != 1 {
		t.Fatalf("expected fn:1 backref to #fnref:1, got %d", got)
	}

	if got := items.Eq(1).AttrOr("id", ""); got != "fn:2" {
		t.Fatalf("expected second definition id fn:2, got %q", got)
	}
	if !strings.Contains(items.Eq(1).Text(), "Standard footnote one") {
		t.Fatalf("expected fn:2 to be Standard footnote one, got %q", items.Eq(1).Text())
	}
	if got := items.Eq(1).Find(`a.footnote-backref[href="#fnref:2"]`).Length(); got != 1 {
		t.Fatalf("expected fn:2 backref to #fnref:2, got %d", got)
	}

	sups := article.Find("p sup")
	if sups.Length() != 2 {
		htmlStr, _ := article.Find("p").Html()
		t.Fatalf("expected 2 inline footnote sups, got %d; p=%s", sups.Length(), htmlStr)
	}
	if got := sups.Eq(0).AttrOr("id", ""); got != "fnref:2" {
		t.Fatalf("expected standard ref to bind to fnref:2, got %q", got)
	}
	if got := sups.Eq(0).Find("a").AttrOr("href", ""); got != "#fn:2" {
		t.Fatalf("expected standard ref anchor to target #fn:2, got %q", got)
	}
	if got := sups.Eq(1).AttrOr("id", ""); got != "fnref:1" {
		t.Fatalf("expected bib ref to bind to fnref:1, got %q", got)
	}
	if got := sups.Eq(1).Find("a").AttrOr("href", ""); got != "#fn:1" {
		t.Fatalf("expected bib ref anchor to target #fn:1, got %q", got)
	}
}
