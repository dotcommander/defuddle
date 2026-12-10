package defuddle

import (
	"context"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sanitizerPipelineFragment = `<p>Article content remains readable after sanitization.</p><math><msub><mi>x</mi><mn>1</mn></msub><msup><mi>y</mi><mn>2</mn></msup><script>unsafe-math-script</script></math><svg><circle cx="2" cy="3" r="1"></circle><script>unsafe-svg-script</script></svg>`

func TestSanitizerPipeline_GenericAndExtractorMathScripts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, url, selector, extractor string }{
		{"generic", "https://generic-fixture.invalid/article", "article", ""},
		{"extractor", "https://en.wikipedia.org/wiki/Fixture", "", "wikipedia"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ParseFromString(context.Background(), `<html><body><article id="mw-content-text">`+sanitizerPipelineFragment+"</article></body></html>", &Options{URL: tc.url, ContentSelector: tc.selector})
			require.NoError(t, err)
			if tc.extractor != "" {
				require.NotNil(t, result.ExtractorType)
				assert.Equal(t, tc.extractor, *result.ExtractorType)
			} else {
				assert.Nil(t, result.ExtractorType)
			}
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(result.Content))
			require.NoError(t, err)
			assert.Empty(t, doc.Find("script").Nodes)
			assert.NotContains(t, result.Content, "unsafe-math-script")
			assert.NotContains(t, result.Content, "unsafe-svg-script")
			assert.Contains(t, result.Content, "Article content remains readable")
			assert.Equal(t, 1, doc.Find("msub").Length())
			assert.Equal(t, 1, doc.Find("msup").Length())
			assert.Equal(t, 1, doc.Find("svg circle").Length())
		})
	}
}

func TestSanitizerPipeline_GenericAndExtractorSVGAnimation(t *testing.T) {
	t.Parallel()

	const fragment = `<p>Article content remains readable after sanitization.</p>` +
		`<svg><circle cx="2" cy="3" r="1"></circle>` +
		`<a><text>click</text>` +
		`<set attributeName="href" to="javascript:alert(1)"><desc>x</desc></set>` +
		`<animate attributeName="xlink:href" values="javascript:alert(1)">&nbsp;</animate>` +
		`</a></svg>`

	for _, tc := range []struct{ name, url, selector, extractor string }{
		{"generic", "https://generic-fixture.invalid/article", "article", ""},
		{"extractor", "https://en.wikipedia.org/wiki/Fixture", "", "wikipedia"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ParseFromString(
				context.Background(),
				`<html><body><article id="mw-content-text">`+fragment+`</article></body></html>`,
				&Options{
					URL:              tc.url,
					ContentSelector:  tc.selector,
					Markdown:         true,
					SeparateMarkdown: true,
				},
			)
			require.NoError(t, err)
			if tc.extractor != "" {
				require.NotNil(t, result.ExtractorType)
				assert.Equal(t, tc.extractor, *result.ExtractorType)
			} else {
				assert.Nil(t, result.ExtractorType)
			}

			doc, err := goquery.NewDocumentFromReader(strings.NewReader(result.Content))
			require.NoError(t, err)
			assert.Empty(t, doc.Find("set").Nodes)
			assert.Empty(t, doc.Find("animate").Nodes)
			assert.NotContains(t, strings.ToLower(result.Content), "<set")
			assert.NotContains(t, strings.ToLower(result.Content), "<animate")
			assert.NotContains(t, strings.ToLower(result.Content), "javascript:alert(1)")
			assert.Equal(t, 1, doc.Find("svg circle").Length())
			assert.Equal(t, 1, doc.Find("svg a text").Length())
			assert.Contains(t, doc.Find("svg a text").Text(), "click")

			require.NotNil(t, result.ContentMarkdown)
			md := *result.ContentMarkdown
			assert.NotContains(t, strings.ToLower(md), "<set")
			assert.NotContains(t, strings.ToLower(md), "<animate")
			assert.NotContains(t, strings.ToLower(md), "javascript:alert(1)")
			assert.Contains(t, md, "Article content remains readable")
		})
	}
}

func TestSanitizerPipeline_GenericAndExtractorMathTitleTemplateAndSVGElements(t *testing.T) {
	t.Parallel()

	const fragment = `<p>Article content remains readable after sanitization.</p>` +
		`<math><mi>x</mi><title>&lt;img src=x onerror=alert(1)&gt;</title><mtext><title>&lt;img src=x onerror=alert(1)&gt;</title></mtext></math>` +
		`<template><script>alert(1)</script></template>` +
		`<svg><circle cx="2" cy="3" r="1"></circle><animateColor attributeName="fill" from="red" to="blue" dur="1s"/><discard begin="2s"/></svg>`

	for _, tc := range []struct{ name, url, selector, extractor string }{
		{"generic", "https://generic-fixture.invalid/article", "article", ""},
		{"extractor", "https://en.wikipedia.org/wiki/Fixture", "", "wikipedia"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ParseFromString(
				context.Background(),
				`<html><body><article id="mw-content-text">`+fragment+`</article></body></html>`,
				&Options{
					URL:              tc.url,
					ContentSelector:  tc.selector,
					Markdown:         true,
					SeparateMarkdown: true,
				},
			)
			require.NoError(t, err)
			if tc.extractor != "" {
				require.NotNil(t, result.ExtractorType)
				assert.Equal(t, tc.extractor, *result.ExtractorType)
			} else {
				assert.Nil(t, result.ExtractorType)
			}

			doc, err := goquery.NewDocumentFromReader(strings.NewReader(result.Content))
			require.NoError(t, err)
			assert.Empty(t, doc.Find("math title").Nodes)
			assert.Empty(t, doc.Find("template").Nodes)
			assert.Empty(t, doc.Find("script").Nodes)
			assert.Empty(t, doc.Find("animatecolor").Nodes)
			assert.Empty(t, doc.Find("discard").Nodes)

			lowerContent := strings.ToLower(result.Content)
			assert.NotContains(t, lowerContent, "<title")
			assert.NotContains(t, lowerContent, "<template")
			assert.NotContains(t, lowerContent, "<animatecolor")
			assert.NotContains(t, lowerContent, "<discard")
			assert.NotContains(t, lowerContent, "onerror")
			assert.NotContains(t, lowerContent, "alert(1)")

			assert.Equal(t, 1, doc.Find("math").Length())
			assert.Equal(t, 1, doc.Find("math mi").Length())
			assert.Contains(t, doc.Find("math mi").Text(), "x")
			assert.Equal(t, 1, doc.Find("svg circle").Length())

			require.NotNil(t, result.ContentMarkdown)
			md := *result.ContentMarkdown
			lowerMD := strings.ToLower(md)
			assert.NotContains(t, lowerMD, "<title")
			assert.NotContains(t, lowerMD, "<template")
			assert.NotContains(t, lowerMD, "<animatecolor")
			assert.NotContains(t, lowerMD, "<discard")
			assert.NotContains(t, lowerMD, "onerror")
			assert.NotContains(t, lowerMD, "alert(1)")
			assert.Contains(t, md, "Article content remains readable")
		})
	}
}
