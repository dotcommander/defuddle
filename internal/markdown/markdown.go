// Package markdown provides HTML to Markdown conversion functionality.
// It uses the html-to-markdown library with custom plugins for code blocks,
// figures, embeds, footnotes, callouts, highlights, and strikethrough.
package markdown

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/strikethrough"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
)

// Pre-compiled patterns for post-processing.
var (
	leadingTitleRe     = regexp.MustCompile(`^#\s+.+\n+`)
	tripleNewline      = regexp.MustCompile(`\n{3,}`)
	bangBeforeImageRe  = regexp.MustCompile(`!(!\[|\[!\[)`)
	wbrTagRe           = regexp.MustCompile(`(?i)<wbr\s*/?>`)
	widthDescriptorRe  = regexp.MustCompile(`^(\d+)w,?$`)
	backLinkRe         = regexp.MustCompile(`\s*↩︎\s*$`)
	linkWhitespaceRe   = regexp.MustCompile(`\s`)
	linkTitleNewlineRe = regexp.MustCompile(`(\n+\s*)+`)
)

// converterPool reuses configured converters without sharing an instance
// concurrently (html-to-markdown/v2 sorts tag-type slices under an RLock).
var converterPool = sync.Pool{
	New: func() any {
		return converter.NewConverter(
			converter.WithPlugins(
				base.NewBasePlugin(),
				commonmark.NewCommonmarkPlugin(),
				newDefuddlePlugin(),
				table.NewTablePlugin(
					table.WithSpanCellBehavior(table.SpanBehaviorEmpty),
				),
				strikethrough.NewStrikethroughPlugin(),
			),
		)
	},
}

// ConvertHTML converts HTML content to Markdown with custom rules
// matching the TypeScript Defuddle implementation.
func ConvertHTML(htmlContent string) (string, error) {
	// Strip <wbr> tags before conversion — word break opportunity hints
	// that are invisible in browsers but insert unwanted spaces.
	htmlContent = wbrTagRe.ReplaceAllString(htmlContent, "")

	conv := converterPool.Get().(*converter.Converter)
	defer converterPool.Put(conv)

	md, err := conv.ConvertString(htmlContent)
	if err != nil {
		// Fallback to basic conversion
		md, err = htmltomarkdown.ConvertString(htmlContent)
		if err != nil {
			return "", fmt.Errorf("failed to convert HTML to Markdown: %w", err)
		}
	}

	md = postProcess(md)

	return md, nil
}

// postProcess applies cleanup rules matching TS Defuddle.
func postProcess(md string) string {
	// Remove the title from the beginning of the content if it exists
	md = leadingTitleRe.ReplaceAllString(md, "")

	// Extract CommonMark §4.5 fenced code blocks before normalizing so code
	// blocks stay verbatim while surrounding newline runs collapse across fence boundaries.
	masked, fences := extractCodeFences(md)

	// Remove complete empty links while preserving images and literal code.
	masked = removeEmptyLinksOutsideFences(masked)

	// Add a space between exclamation marks and image syntax ![
	// e.g. "Yey!![IMG](url)" becomes "Yey! ![IMG](url)"
	masked = bangBeforeImageRe.ReplaceAllString(masked, "! $1")

	// Remove any consecutive newlines more than two
	masked = tripleNewline.ReplaceAllString(masked, "\n\n")

	return strings.TrimSpace(restoreCodeFences(masked, fences))
}

func extractCodeFences(md string) (string, []string) {
	var out strings.Builder
	var fenceBuf strings.Builder
	var fences []string
	var fence byte
	fenceLength := 0

	for i := 0; i < len(md); {
		lineEnd := strings.IndexByte(md[i:], '\n')
		if lineEnd < 0 {
			lineEnd = len(md)
		} else {
			lineEnd += i + 1
		}
		line := md[i:lineEnd]
		marker, count, rest := parseFencePrefix(line)

		if fence != 0 {
			if count >= fenceLength && marker == fence && strings.TrimSpace(rest) == "" {
				hasNL := strings.HasSuffix(line, "\n")
				fenceBuf.WriteString(strings.TrimSuffix(line, "\n"))
				idx := len(fences)
				fences = append(fences, fenceBuf.String())
				fenceBuf.Reset()
				fmt.Fprintf(&out, "\x00DEFUDDLE_FENCE_%d\x00", idx)
				if hasNL {
					out.WriteByte('\n')
				}
				fence = 0
				fenceLength = 0
			} else {
				fenceBuf.WriteString(line)
			}
			i = lineEnd
			continue
		}

		if count >= 3 && (marker == '~' || strings.IndexByte(rest, '`') < 0) {
			fence = marker
			fenceLength = count
			fenceBuf.WriteString(line)
			i = lineEnd
			continue
		}

		out.WriteString(line)
		i = lineEnd
	}

	if fence != 0 && fenceBuf.Len() > 0 {
		idx := len(fences)
		fences = append(fences, fenceBuf.String())
		fmt.Fprintf(&out, "\x00DEFUDDLE_FENCE_%d\x00", idx)
	}

	return out.String(), fences
}

func restoreCodeFences(md string, fences []string) string {
	if len(fences) == 0 {
		return md
	}
	replacements := make([]string, 0, len(fences)*2)
	for i, block := range fences {
		replacements = append(replacements, fmt.Sprintf("\x00DEFUDDLE_FENCE_%d\x00", i), block)
	}
	return strings.NewReplacer(replacements...).Replace(md)
}

// defuddlePlugin implements converter.Plugin with custom rendering rules.
type defuddlePlugin struct{}

func newDefuddlePlugin() *defuddlePlugin {
	return &defuddlePlugin{}
}

func (p *defuddlePlugin) Name() string { return "defuddle" }

func (p *defuddlePlugin) Init(conv *converter.Converter) error {
	// Capture task-list checkboxes before base.preRenderRemove strips <input> nodes,
	// and unwrap complex heading links before commonmark downgrades headings inside <a>.
	conv.Register.PreRenderer(preserveTaskListCheckboxes, converter.PriorityEarly-10)
	conv.Register.PreRenderer(unwrapComplexLinks, converter.PriorityEarly-5)

	// Code blocks with language detection
	conv.Register.RendererFor("pre", converter.TagTypeBlock, renderCodeBlock, converter.PriorityEarly)

	// Figures with images and captions
	conv.Register.RendererFor("figure", converter.TagTypeBlock, renderFigure, converter.PriorityEarly)

	// Highlight marks
	conv.Register.RendererFor("mark", converter.TagTypeInline, renderHighlight, converter.PriorityEarly)

	// YouTube/Twitter embeds
	conv.Register.RendererFor("iframe", converter.TagTypeBlock, renderEmbed, converter.PriorityEarly)

	// Footnote references (sup#fnref:X)
	conv.Register.RendererFor("sup", converter.TagTypeInline, renderFootnoteRef, converter.PriorityEarly)

	// ArXiv enumerate lists (ol.ltx_enumerate) + Footnote definitions (ol inside #footnotes)
	conv.Register.RendererFor("ol", converter.TagTypeBlock, renderOrderedList, converter.PriorityEarly)

	// Footnote backlink removal
	conv.Register.RendererFor("a", converter.TagTypeInline, renderLink, converter.PriorityEarly)

	// GitHub Markdown Alert callouts
	conv.Register.RendererFor("div", converter.TagTypeBlock, renderCallout, converter.PriorityEarly)

	// Callout blockquotes with data-callout
	conv.Register.RendererFor("blockquote", converter.TagTypeBlock, renderCalloutBlockquote, converter.PriorityEarly)

	// Standalone images with srcset resolution and title support
	conv.Register.RendererFor("img", converter.TagTypeInline, renderImage, converter.PriorityEarly)

	// Remove button, style, script elements
	conv.Register.RendererFor("button", converter.TagTypeBlock, renderRemove, converter.PriorityEarly)
	conv.Register.RendererFor("style", converter.TagTypeBlock, renderRemove, converter.PriorityEarly)
	conv.Register.RendererFor("script", converter.TagTypeBlock, renderRemove, converter.PriorityEarly)

	// Non-footnote superscripts (footnote refs handled by renderFootnoteRef)
	conv.Register.RendererFor("sup", converter.TagTypeInline, renderSuperscript, converter.PriorityStandard)

	// Math elements → LaTeX ($...$, $$...$$)
	conv.Register.RendererFor("math", converter.TagTypeInline, renderMath, converter.PriorityEarly)

	// KaTeX/MathJax spans → LaTeX
	conv.Register.RendererFor("span", converter.TagTypeInline, renderKaTeX, converter.PriorityEarly)

	// List items with task-list checkbox and OL start attribute support
	conv.Register.RendererFor("li", converter.TagTypeBlock, renderListItem, converter.PriorityEarly)

	// ArXiv equation tables (table.ltx_equation, table.ltx_eqn_table)
	conv.Register.RendererFor("table", converter.TagTypeBlock, renderArXivEquationTable, converter.PriorityEarly)

	// Keep HTML elements that have no markdown equivalent
	conv.Register.RendererFor("video", converter.TagTypeBlock, renderKeepHTML, converter.PriorityEarly)
	conv.Register.RendererFor("audio", converter.TagTypeBlock, renderKeepHTML, converter.PriorityEarly)
	conv.Register.RendererFor("svg", converter.TagTypeBlock, renderKeepHTML, converter.PriorityEarly)
	conv.Register.RendererFor("sub", converter.TagTypeInline, renderKeepHTML, converter.PriorityEarly)

	return nil
}

// parseFencePrefix inspects a line for up to 3 leading spaces followed by
// backtick or tilde fence characters, returning the marker, run length, and remainder.
func parseFencePrefix(line string) (marker byte, count int, rest string) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, line
	}
	marker = line[i]
	end := i
	for end < len(line) && line[end] == marker {
		end++
	}
	return marker, end - i, line[end:]
}

func removeEmptyLinksOutsideFences(md string) string {
	var out strings.Builder
	for i := 0; i < len(md); {
		if md[i] == '\\' && i+1 < len(md) {
			out.WriteString(md[i : i+2])
			i += 2
			continue
		}
		if md[i] == '`' {
			end := i
			for end < len(md) && md[end] == '`' {
				end++
			}
			if close := codeSpanEnd(md, end, end-i); close >= 0 {
				out.WriteString(md[i:close])
				i = close
				continue
			}
			out.WriteString(md[i:end])
			i = end
			continue
		}
		if strings.HasPrefix(md[i:], "[](") && (i == 0 || md[i-1] != '!') {
			if end := emptyLinkEnd(md, i+3); end >= 0 {
				i = end
				continue
			}
			// An unfinished destination is retained, along with its remainder.
			out.WriteString(md[i:])
			break
		}
		out.WriteByte(md[i])
		i++
	}
	return out.String()
}

func codeSpanEnd(md string, start, length int) int {
	for i := start; i < len(md); {
		if md[i] != '`' {
			i++
			continue
		}
		end := i
		for end < len(md) && md[end] == '`' {
			end++
		}
		if end-i == length {
			return end
		}
		i = end
	}
	return -1
}

// emptyLinkEnd finds the closing delimiter with balanced destination
// parentheses. Quoted titles and angle destinations can contain parentheses.
func emptyLinkEnd(md string, start int) int {
	depth := 1
	var quote byte
	angle := false
	for i := start; i < len(md); i++ {
		c := md[i]
		if c == '\\' && i+1 < len(md) {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if angle {
			if c == '>' {
				angle = false
			}
			continue
		}
		switch {
		case c == '<' && (i == start || md[i-1] == ' ' || md[i-1] == '\n'):
			angle = true
		case (c == '\'' || c == '"') && i > start && (md[i-1] == ' ' || md[i-1] == '\n' || md[i-1] == '\t'):
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
