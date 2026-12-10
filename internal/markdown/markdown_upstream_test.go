package markdown

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpstream_PostProcessPreservesFencedCodeBlocks(t *testing.T) {
	t.Parallel()

	input := "Yey!![IMG](https://example.com/a.png)\n\n\n[](https://example.com/empty)\n" +
		"```markdown\n" +
		"Yey!![IMG](https://example.com/inside.png)\n\n\n\n" +
		"[](https://example.com/keep-me)\n" +
		"```\n\n\n" +
		"~~~\n" +
		"Yey!![IMG](https://example.com/tilde.png)\n\n\n" +
		"[](https://example.com/keep-tilde)\n" +
		"~~~\n\n\n" +
		"After!![IMG2](https://example.com/b.png)"

	want := "Yey! ![IMG](https://example.com/a.png)\n\n" +
		"```markdown\n" +
		"Yey!![IMG](https://example.com/inside.png)\n\n\n\n" +
		"[](https://example.com/keep-me)\n" +
		"```\n\n" +
		"~~~\n" +
		"Yey!![IMG](https://example.com/tilde.png)\n\n\n" +
		"[](https://example.com/keep-tilde)\n" +
		"~~~\n\n" +
		"After! ![IMG2](https://example.com/b.png)"

	assert.Equal(t, want, postProcess(input))
}

func TestUpstream_TableCaptionRenderedAboveTable(t *testing.T) {
	t.Parallel()

	html := `<table>` +
		`<caption>Table 1: <strong>Results</strong></caption>` +
		`<thead><tr><th>A</th><th>B</th></tr></thead>` +
		`<tbody><tr><td>1</td><td>2</td></tr></tbody>` +
		`</table>`

	md, err := ConvertHTML(html)
	require.NoError(t, err)

	assert.Contains(t, md, "Table 1: **Results**\n\n| A | B |")
	assert.Equal(t, 1, strings.Count(md, "Table 1: **Results**"))
}

func TestUpstream_TableEmptyCaptionOmitted(t *testing.T) {
	t.Parallel()

	html := `<table>` +
		`<caption>   </caption>` +
		`<thead><tr><th>A</th><th>B</th></tr></thead>` +
		`<tbody><tr><td>1</td><td>2</td></tr></tbody>` +
		`</table>`

	md, err := ConvertHTML(html)
	require.NoError(t, err)

	assert.Equal(t, "| A | B |\n|---|---|\n| 1 | 2 |", md)
}

func TestUpstream_RegularOrderedListAndComplexTableCaption(t *testing.T) {
	t.Parallel()

	olMD, err := ConvertHTML(`<ol><li>First</li><li>Second</li></ol>`)
	require.NoError(t, err)
	assert.Equal(t, "1. First\n2. Second", olMD)

	simpleMD, err := ConvertHTML(`<table><caption>Simple Table</caption><thead><tr><th>A</th><th>B</th></tr></thead><tbody><tr><td>1</td><td>2</td></tr></tbody></table>`)
	require.NoError(t, err)
	assert.Contains(t, simpleMD, "Simple Table\n\n| A | B |")
	assert.Equal(t, 1, strings.Count(simpleMD, "Simple Table"))

	complexMD, err := ConvertHTML(`<table><caption>Complex Table</caption><tr><th colspan="2">Header</th></tr><tr><td>1</td><td>2</td></tr></table>`)
	require.NoError(t, err)
	assert.Contains(t, complexMD, "<table")
	assert.Contains(t, complexMD, "<caption>Complex Table</caption>")
	assert.Equal(t, 1, strings.Count(complexMD, "Complex Table"))
}

func TestUpstream_RenderEmbed_HostAndIDValidation(t *testing.T) {
	t.Parallel()

	valid := []struct {
		name string
		html string
		want string
	}{
		{
			name: "youtube embed",
			html: `<iframe src="https://www.youtube.com/embed/dQw4w9WgXcQ"></iframe>`,
			want: "![](https://www.youtube.com/watch?v=dQw4w9WgXcQ)",
		},
		{
			name: "youtube nocookie embed",
			html: `<iframe src="https://www.youtube-nocookie.com/embed/abc_123-XYZ"></iframe>`,
			want: "![](https://www.youtube.com/watch?v=abc_123-XYZ)",
		},
		{
			name: "youtube watch url",
			html: `<iframe src="https://youtube.com/watch?v=dQw4w9WgXcQ"></iframe>`,
			want: "![](https://www.youtube.com/watch?v=dQw4w9WgXcQ)",
		},
		{
			name: "youtu.be short url",
			html: `<iframe src="https://youtu.be/dQw4w9WgXcQ"></iframe>`,
			want: "![](https://www.youtube.com/watch?v=dQw4w9WgXcQ)",
		},
		{
			name: "twitter direct url",
			html: `<iframe src="https://twitter.com/jack/status/20"></iframe>`,
			want: "![](https://x.com/jack/status/20)",
		},
		{
			name: "x.com direct url",
			html: `<iframe src="https://x.com/jack/status/20"></iframe>`,
			want: "![](https://x.com/jack/status/20)",
		},
		{
			name: "platform twitter embed",
			html: `<iframe src="https://platform.twitter.com/embed/Tweet.html?id=20"></iframe>`,
			want: "![](https://x.com/i/status/20)",
		},
	}

	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			md, err := ConvertHTML(tc.html)
			require.NoError(t, err)
			assert.Equal(t, tc.want, md)
		})
	}

	spoofed := []struct {
		name string
		html string
	}{
		{
			name: "spoofed tweet host",
			html: `<iframe src="https://evil.example/x.com/a)<script>alert(1)</script>/status/1"></iframe>`,
		},
		{
			name: "spoofed youtu.be host",
			html: `<iframe src="https://evil.example/youtu.be/abc"></iframe>`,
		},
		{
			name: "substring youtube host",
			html: `<iframe src="https://notyoutube.com/embed/dQw4w9WgXcQ"></iframe>`,
		},
		{
			name: "invalid tweet handle",
			html: `<iframe src="https://x.com/a)<script>alert(1)</script>/status/1"></iframe>`,
		},
		{
			name: "invalid platform tweet id",
			html: `<iframe src="https://platform.twitter.com/embed/Tweet.html?id=123bad"></iframe>`,
		},
		{
			name: "platform host with status path",
			html: `<iframe src="https://platform.twitter.com/user/status/123"></iframe>`,
		},
		{
			name: "non-http scheme",
			html: `<iframe src="javascript:https://youtube.com/embed/abc"></iframe>`,
		},
	}

	for _, tc := range spoofed {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			md, err := ConvertHTML(tc.html)
			require.NoError(t, err)
			assert.NotContains(t, md, "![](")
			assert.NotContains(t, md, "<script>")
		})
	}
}

func TestUpstream_MarkdownLinkDestinationAndTitleEscaping(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "https://example.com/a%0Ab%0Dc", formatMarkdownLinkDestination("https://example.com/a\nb\rc"))
	assert.Equal(t, `https://example.com/a%0A\)<script>alert\(1\)</script>`, formatMarkdownLinkDestination("https://example.com/a\n)<script>alert(1)</script>"))
	assert.Equal(t, `<https://example.com/path with spaces\\\<\>>`, formatMarkdownLinkDestination("https://example.com/path with spaces\\<>"))

	assert.Equal(t, ` "x\\\")<script>alert(1)</script>"`, formatMarkdownLinkTitle(`x\")<script>alert(1)</script>`))
	assert.Equal(t, ` "line1 line2 line3"`, formatMarkdownLinkTitle("line1\r\n  line2\nline3"))

	linkMD, err := ConvertHTML(`<p><a href="https://example.com/a&#10;)b" title="x\&quot;)<script>alert(1)</script>">link</a></p>`)
	require.NoError(t, err)
	assert.Equal(t, `[link](https://example.com/a%0A\)b "x\\\")<script>alert(1)</script>")`, linkMD)

	imgMD, err := ConvertHTML(`<p><img src="https://example.com/i&#13;)m.png" alt="pic" title="t\&quot;)<script>"></p>`)
	require.NoError(t, err)
	assert.Equal(t, `![pic](https://example.com/i%0D\)m.png "t\\\")<script>")`, imgMD)
}

func TestUpstream_CalloutBlockquoteValidation(t *testing.T) {
	t.Parallel()

	injectedMD, err := ConvertHTML("<blockquote data-callout=\"note]&#10;<script>alert(1)</script>\"><p>Body</p></blockquote>")
	require.NoError(t, err)
	assert.NotContains(t, injectedMD, "[!note")
	assert.NotContains(t, injectedMD, "<script>")
	assert.Contains(t, injectedMD, "> Body")

	for _, tc := range []struct {
		name        string
		calloutType string
		wantHeader  string
	}{
		{"german umlaut", "über", "> [!über] Über"},
		{"cjk", "注意", "> [!注意] 注意"},
		{"hyphen and underscore", "my-callout_1", "> [!my-callout_1] My-callout_1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			md, err := ConvertHTML(`<blockquote data-callout="` + tc.calloutType + `"><p>Body</p></blockquote>`)
			require.NoError(t, err)
			assert.Contains(t, md, tc.wantHeader)
			assert.Contains(t, md, "> Body")
		})
	}
}

func TestUpstream_RenderFigure_MultiImageLinkedAndGallery(t *testing.T) {
	t.Parallel()

	t.Run("multi-image figure preserves all images", func(t *testing.T) {
		t.Parallel()
		md, err := ConvertHTML(`<figure><img src="a.jpg" alt="First"><img src="b.jpg" alt="Second"><figcaption>Two images</figcaption></figure>`)
		require.NoError(t, err)
		assert.Equal(t, "![First](a.jpg)\n\n![Second](b.jpg)\n\nTwo images", md)
	})

	t.Run("linked image inside figure preserves anchor", func(t *testing.T) {
		t.Parallel()
		md, err := ConvertHTML(`<figure><a href="https://example.com/full.jpg" title="Full"><img src="thumb.jpg" alt="Thumb"></a><figcaption>Linked</figcaption></figure>`)
		require.NoError(t, err)
		assert.Equal(t, "[![Thumb](thumb.jpg)](https://example.com/full.jpg \"Full\")\n\nLinked", md)
	})

	t.Run("nested gallery figures render individually", func(t *testing.T) {
		t.Parallel()
		md, err := ConvertHTML(`<figure class="gallery"><figure><img src="1.jpg" alt="One"><figcaption>Cap 1</figcaption></figure><figure><img src="2.jpg" alt="Two"><figcaption>Cap 2</figcaption></figure></figure>`)
		require.NoError(t, err)
		assert.Contains(t, md, "![One](1.jpg)\n\nCap 1")
		assert.Contains(t, md, "![Two](2.jpg)\n\nCap 2")
	})
}
