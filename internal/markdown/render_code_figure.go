package markdown

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"golang.org/x/net/html"
)

// --- Renderers ---

func renderCodeBlock(_ converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if n.Type != html.ElementNode || n.Data != "pre" {
		return converter.RenderTryNext
	}

	// Find the <code> child
	var codeNode *html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "code" {
			codeNode = c
			break
		}
	}
	if codeNode == nil {
		return converter.RenderTryNext
	}

	// Detect language from data attributes (code, then pre)
	lang := getAttr(codeNode, "data-lang")
	if lang == "" {
		lang = getAttr(codeNode, "data-language")
	}
	if lang == "" {
		lang = getAttr(n, "data-lang")
	}
	if lang == "" {
		lang = getAttr(n, "data-language")
	}
	// Detect from class tokens (code, then pre)
	if lang == "" {
		lang = extractLangFromClass(getAttr(codeNode, "class"))
	}
	if lang == "" {
		lang = extractLangFromClass(getAttr(n, "class"))
	}

	code := extractText(codeNode)
	code = strings.TrimSpace(code)

	// Choose a fence longer than any consecutive backtick run in the code.
	fence := codeFenceFor(code)

	w.WriteString("\n" + fence + lang + "\n")
	w.WriteString(code)
	w.WriteString("\n" + fence + "\n")
	return converter.RenderSuccess
}

func codeFenceFor(code string) string {
	maxRun := 0
	curRun := 0
	for i := 0; i < len(code); i++ {
		if code[i] == '`' {
			curRun++
			if curRun > maxRun {
				maxRun = curRun
			}
		} else {
			curRun = 0
		}
	}
	return strings.Repeat("`", max(3, maxRun+1))
}

func renderFigure(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if n.Type != html.ElementNode || n.Data != "figure" {
		return converter.RenderTryNext
	}
	if hasNestedFigure(n) {
		return converter.RenderTryNext
	}

	imgs, captionNode := figureImgsAndCaption(n)
	if len(imgs) == 0 {
		return converter.RenderTryNext
	}

	renderedImgs := make([]string, 0, len(imgs))
	for _, img := range imgs {
		src := getBestImageSrc(img)
		if src == "" {
			continue
		}
		imgMD := "![" + escapeMarkdownAlt(getAttr(img, "alt")) + "](" + formatMarkdownLinkDestination(src) + formatMarkdownLinkTitle(getAttr(img, "title")) + ")"
		if a := enclosingAnchorInFigure(img, n); a != nil {
			imgMD = "[" + imgMD + "](" + formatMarkdownLinkDestination(getAttr(a, "href")) + formatMarkdownLinkTitle(getAttr(a, "title")) + ")"
		}
		renderedImgs = append(renderedImgs, imgMD)
	}

	var caption string
	if captionNode != nil {
		var capBuf bytes.Buffer
		ctx.RenderChildNodes(ctx, &capBuf, captionNode)
		caption = strings.TrimSpace(capBuf.String())
	}

	if len(renderedImgs) == 0 && caption == "" {
		return converter.RenderTryNext
	}

	if len(renderedImgs) > 0 {
		w.WriteString("\n" + strings.Join(renderedImgs, "\n\n") + "\n")
	}
	if caption != "" {
		w.WriteString("\n" + caption + "\n")
	}
	w.WriteString("\n")
	return converter.RenderSuccess
}

func hasNestedFigure(n *html.Node) bool {
	found := false
	walkChildren(n, func(child *html.Node) bool {
		if found {
			return false
		}
		if child.Type == html.ElementNode && child.Data == "figure" {
			found = true
			return false
		}
		return true
	})
	return found
}

// figureImgsAndCaption returns all <img> descendants in document order and the
// first <figcaption> descendant of n.
func figureImgsAndCaption(n *html.Node) (imgs []*html.Node, captionNode *html.Node) {
	walkChildren(n, func(child *html.Node) bool {
		if child.Type == html.ElementNode {
			switch child.Data {
			case "img":
				imgs = append(imgs, child)
			case "figcaption":
				if captionNode == nil {
					captionNode = child
				}
			}
		}
		return true
	})
	return imgs, captionNode
}

func enclosingAnchorInFigure(img, figure *html.Node) *html.Node {
	for p := img.Parent; p != nil && p != figure; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == "a" && getAttr(p, "href") != "" {
			return p
		}
	}
	return nil
}

func renderHighlight(ctx converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if n.Type != html.ElementNode || n.Data != "mark" {
		return converter.RenderTryNext
	}
	var buf bytes.Buffer
	ctx.RenderChildNodes(ctx, &buf, n)
	content := strings.TrimSpace(buf.String())
	w.WriteString("==" + content + "==")
	return converter.RenderSuccess
}

var (
	youtubeIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	tweetHandleRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
	tweetIDRe     = regexp.MustCompile(`^[0-9]+$`)
)

func renderEmbed(_ converter.Context, w converter.Writer, n *html.Node) converter.RenderStatus {
	if n.Type != html.ElementNode || n.Data != "iframe" {
		return converter.RenderTryNext
	}

	src := strings.TrimSpace(getAttr(n, "src"))
	if src == "" {
		return converter.RenderTryNext
	}

	u, err := url.Parse(src)
	if err != nil {
		return converter.RenderTryNext
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return converter.RenderTryNext
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return converter.RenderTryNext
	}

	if id := extractYouTubeEmbedID(host, u); id != "" {
		w.WriteString("\n![](https://www.youtube.com/watch?v=" + id + ")\n")
		return converter.RenderSuccess
	}

	// Platform embed: ?id=
	if (host == "platform.twitter.com" || host == "twitter.com") && u.Path == "/embed/Tweet.html" {
		if id := u.Query().Get("id"); tweetIDRe.MatchString(id) {
			w.WriteString("\n![](https://x.com/i/status/" + id + ")\n")
			return converter.RenderSuccess
		}
	}

	// Direct tweet URL: /user/status/id
	if (hasHostOrSubdomain(host, "twitter.com") || hasHostOrSubdomain(host, "x.com")) && host != "platform.twitter.com" {
		parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		if len(parts) == 3 && parts[1] == "status" && tweetHandleRe.MatchString(parts[0]) && tweetIDRe.MatchString(parts[2]) {
			w.WriteString("\n![](https://x.com/" + parts[0] + "/status/" + parts[2] + ")\n")
			return converter.RenderSuccess
		}
	}

	return converter.RenderTryNext
}

func hasHostOrSubdomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func extractYouTubeEmbedID(host string, u *url.URL) string {
	var id string
	switch {
	case hasHostOrSubdomain(host, "youtu.be"):
		id = strings.TrimPrefix(u.Path, "/")
	case hasHostOrSubdomain(host, "youtube.com") || hasHostOrSubdomain(host, "youtube-nocookie.com"):
		if rest, ok := strings.CutPrefix(u.Path, "/embed/"); ok {
			id = rest
		} else if u.Path == "/watch" {
			id = u.Query().Get("v")
		}
	default:
		return ""
	}
	if !youtubeIDRe.MatchString(id) {
		return ""
	}
	return id
}
