package elements

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestUpstream_AllowlistedLazyAttributesAndPrecedence(t *testing.T) {
	input := `<html><body><article>
		<img id="p1" src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"
			data-src="https://example.com/primary.jpg"
			data-original="https://example.com/original.jpg"
			data-lazy-src="https://example.com/lazy.jpg"
			data-image-loader="https://example.com/loader.jpg"
			data-srcset="https://example.com/p-400.jpg 400w, https://example.com/p-800.jpg 800w"
			data-lazy-srcset="https://example.com/l-400.jpg 400w" />
		<img id="p2" src="data:image/svg+xml;utf8,<svg></svg>"
			data-original="https://example.com/from-original.jpg"
			data-lazy-srcset="https://example.com/from-lazy-srcset.jpg 2x" />
		<img id="p3" src=""
			data-image-loader="https://example.com/from-loader.jpg"
			data-thumb="https://example.com/unlisted-thumb.jpg" />
		<img id="p4" src=""
			data-thumb="https://example.com/only-unlisted.jpg" />
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	article := doc.Find("article")
	ProcessImagesInScope(article, DefaultImageProcessingOptions())

	p1 := article.Find("#p1")
	if got := p1.AttrOr("src", ""); got != "https://example.com/primary.jpg" {
		t.Fatalf("p1 src = %q, want primary.jpg", got)
	}
	if _, exists := p1.Attr("data-src"); exists {
		t.Fatalf("expected consumed data-src to be removed")
	}
	if got := p1.AttrOr("srcset", ""); got != "https://example.com/p-400.jpg 400w, https://example.com/p-800.jpg 800w" {
		t.Fatalf("p1 srcset = %q, want data-srcset value", got)
	}
	if _, exists := p1.Attr("data-srcset"); exists {
		t.Fatalf("expected consumed data-srcset to be removed")
	}

	p2 := article.Find("#p2")
	if got := p2.AttrOr("src", ""); got != "https://example.com/from-original.jpg" {
		t.Fatalf("p2 src = %q, want from-original.jpg", got)
	}
	if _, exists := p2.Attr("data-original"); exists {
		t.Fatalf("expected consumed data-original to be removed")
	}
	if got := p2.AttrOr("srcset", ""); got != "https://example.com/from-lazy-srcset.jpg 2x" {
		t.Fatalf("p2 srcset = %q, want from-lazy-srcset.jpg 2x", got)
	}
	if _, exists := p2.Attr("data-lazy-srcset"); exists {
		t.Fatalf("expected consumed data-lazy-srcset to be removed")
	}

	p3 := article.Find("#p3")
	if got := p3.AttrOr("src", ""); got != "https://example.com/from-loader.jpg" {
		t.Fatalf("p3 src = %q, want from-loader.jpg", got)
	}
	if _, exists := p3.Attr("data-image-loader"); exists {
		t.Fatalf("expected consumed data-image-loader to be removed")
	}

	p4 := article.Find("#p4")
	if got := p4.AttrOr("src", ""); got != "" {
		t.Fatalf("p4 src = %q, want empty (unlisted data-thumb must not be promoted)", got)
	}
}

func TestUpstream_LazyImageBlocksDangerousSchemes(t *testing.T) {
	input := `<html><body><article>
		<img id="js" src="" data-src="  javascript:alert(1)" data-original="https://example.com/safe-fallback.jpg" />
		<img id="vbs" src="" data-src="VbScript:msgbox(1)" />
		<img id="svg" src="" data-src="data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=" />
		<img id="js-srcset" src="" data-srcset="javascript:alert(1) 1x" data-lazy-srcset="https://example.com/safe.jpg 2x" />
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	article := doc.Find("article")
	ProcessImagesInScope(article, DefaultImageProcessingOptions())

	if got := article.Find("#js").AttrOr("src", ""); got != "https://example.com/safe-fallback.jpg" {
		t.Fatalf("js src = %q, want safe-fallback.jpg", got)
	}
	if got := article.Find("#vbs").AttrOr("src", ""); got != "" {
		t.Fatalf("vbs src = %q, want empty", got)
	}
	if got := article.Find("#svg").AttrOr("src", ""); got != "" {
		t.Fatalf("svg src = %q, want empty", got)
	}
	if got := article.Find("#js-srcset").AttrOr("srcset", ""); got != "https://example.com/safe.jpg 2x" {
		t.Fatalf("js-srcset = %q, want safe.jpg 2x", got)
	}

	if isSafeImageURL("javascript:alert(1)") {
		t.Fatalf("expected javascript: to be rejected")
	}
	if isSafeImageURL("data:image/svg+xml,<svg></svg>") {
		t.Fatalf("expected data:image/svg+xml to be rejected")
	}
	if !isSafeImageURL("data:image/png;base64,iVBORw0KGgo=") {
		t.Fatalf("expected data:image/png to be allowed")
	}
}

func TestUpstream_ExtractLargestURLFromSrcset(t *testing.T) {
	tests := []struct {
		name   string
		srcset string
		want   string
	}{
		{
			name:   "largest width",
			srcset: "https://example.com/s.jpg 400w, https://example.com/l.jpg 1200w, https://example.com/m.jpg 800w",
			want:   "https://example.com/l.jpg",
		},
		{
			name:   "largest density",
			srcset: "https://example.com/1x.jpg 1x, https://example.com/2.5x.jpg 2.5x, https://example.com/2x.jpg 2x",
			want:   "https://example.com/2.5x.jpg",
		},
		{
			name:   "prefer width over density when mixed",
			srcset: "https://example.com/retina.jpg 3x, https://example.com/wide.jpg 800w",
			want:   "https://example.com/wide.jpg",
		},
		{
			name:   "cdn urls with commas before descriptors",
			srcset: "https://substackcdn.com/image/fetch/w_400,c_limit,f_auto/https://example.com/a.jpg 400w, https://substackcdn.com/image/fetch/w_1200,c_limit,f_auto/https://example.com/a.jpg 1200w",
			want:   "https://substackcdn.com/image/fetch/w_1200,c_limit,f_auto/https://example.com/a.jpg",
		},
		{
			name:   "skips svg data url",
			srcset: "data:image/svg+xml;base64,PHN2Zz4= 2000w, https://example.com/real.jpg 600w",
			want:   "https://example.com/real.jpg",
		},
		{
			name:   "fallback without descriptors",
			srcset: "https://example.com/only.jpg",
			want:   "https://example.com/only.jpg",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractLargestURLFromSrcset(tc.srcset); got != tc.want {
				t.Fatalf("extractLargestURLFromSrcset() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUpstream_MultiImageFigureAndAltlessImages(t *testing.T) {
	input := `<html><body><article>
		<figure>
			<div class="row">
				<img src="https://example.com/1.jpg" alt="">
				<img src="https://example.com/2.jpg">
			</div>
			<figcaption>Two side-by-side images without alt text</figcaption>
		</figure>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	article := doc.Find("article")
	ProcessImagesInScope(article, DefaultImageProcessingOptions())

	imgs := article.Find("figure img")
	if imgs.Length() != 2 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected 2 alt-less images in figure, got %d; html=%s", imgs.Length(), htmlStr)
	}
	if got := imgs.Eq(0).AttrOr("src", ""); got != "https://example.com/1.jpg" {
		t.Fatalf("first img src = %q", got)
	}
	if got := imgs.Eq(1).AttrOr("src", ""); got != "https://example.com/2.jpg" {
		t.Fatalf("second img src = %q", got)
	}
}

func TestUpstream_NestedGalleryFigures(t *testing.T) {
	input := `<html><body><article>
		<figure class="gallery">
			<figure>
				<img src="https://example.com/g1.jpg" alt="g1">
				<figcaption>First gallery caption text</figcaption>
			</figure>
			<figure>
				<img src="https://example.com/g2.jpg" alt="g2">
				<figcaption>Second gallery caption text</figcaption>
			</figure>
		</figure>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	article := doc.Find("article")
	ProcessImagesInScope(article, DefaultImageProcessingOptions())

	if got := article.Find("figure.gallery > figure").Length(); got != 2 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected 2 inner figures preserved inside gallery, got %d; html=%s", got, htmlStr)
	}
	if got := article.Find("figure.gallery figcaption").Length(); got != 2 {
		t.Fatalf("expected 2 figcaptions preserved, got %d", got)
	}
}

func TestUpstream_KeepImageLinkAndCaptionInlineHTML(t *testing.T) {
	input := `<html><body><article>
		<figure>
			<div class="frame">
				<a href="https://example.com/full.jpg" target="_blank"><img src="https://example.com/thumb.jpg" alt="linked"></a>
			</div>
			<figcaption>Photo by <a href="https://example.com/author">Author</a> in <em>Paris</em> &lt;script&gt;alert(1)&lt;/script&gt;</figcaption>
		</figure>
	</article></body></html>`

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	article := doc.Find("article")
	ProcessImagesInScope(article, DefaultImageProcessingOptions())

	if article.Find("script").Length() != 0 {
		htmlStr, _ := article.Html()
		t.Fatalf("unexpected <script> tag in output: %s", htmlStr)
	}
	linkImg := article.Find(`figure > a[href="https://example.com/full.jpg"] > img`)
	if linkImg.Length() != 1 {
		htmlStr, _ := article.Html()
		t.Fatalf("expected <a href> wrapper around img inside figure; html=%s", htmlStr)
	}
	figcaption := article.Find("figure > figcaption")
	if figcaption.Find(`a[href="https://example.com/author"]`).Length() != 1 {
		t.Fatalf("expected inline <a> preserved in figcaption")
	}
	if figcaption.Find("em").Length() != 1 {
		t.Fatalf("expected inline <em> preserved in figcaption")
	}
}
