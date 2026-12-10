package render

import (
	"context"
	"errors"
	"fmt"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

var errRenderFrameUnavailable = errors.New("render snapshot: main frame unavailable")

type htmlSnapshot struct {
	HTML     string `json:"html"`
	TooLarge bool   `json:"tooLarge"`
	URL      string `json:"-"`
}

func frameURL(frame *cdp.Frame) string {
	if frame == nil {
		return ""
	}
	return frame.URL + frame.URLFragment
}

// Use a separate JS world so page-defined DOM getters, String.prototype,
// Object.prototype.toJSON, and globals cannot affect the size check or result.
func isolatedSnapshot(limit int) chromedp.Action[htmlSnapshot] {
	return func(ctx context.Context, t *chromedp.Target) (htmlSnapshot, error) {
		tree, err := cdp.Call(ctx, t, page.GetFrameTree, cdp.Empty{})
		if err != nil {
			return htmlSnapshot{}, err
		}
		if tree.FrameTree == nil || tree.FrameTree.Frame == nil {
			return htmlSnapshot{}, errRenderFrameUnavailable
		}
		world, err := cdp.Call(ctx, t, page.CreateIsolatedWorld, page.CreateIsolatedWorldParams{FrameID: tree.FrameTree.Frame.ID})
		if err != nil {
			return htmlSnapshot{}, err
		}
		snapshot, err := chromedp.Evaluate[htmlSnapshot](snapshotExpression(limit), func(params *runtime.EvaluateParams) { params.ContextID = world.ExecutionContextID })(ctx, t)
		if err != nil {
			return htmlSnapshot{}, err
		}
		snapshot.URL = frameURL(tree.FrameTree.Frame)
		return snapshot, nil
	}
}

// Measure and return the same immutable string. UTF-16 length is a lower
// bound on UTF-8 byte length, so an already oversized page needs no Blob.
func snapshotExpression(limit int) string {
	return fmt.Sprintf(`(() => {
		const html = document.documentElement.outerHTML;
		const limit = %d;
		if (limit > 0 && (html.length > limit || new Blob([html]).size > limit)) {
			return {tooLarge: true};
		}
		return {html};
	})()`, limit)
}
