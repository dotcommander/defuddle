package render

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/dotcommander/defuddle"
)

func TestScopedHeadersEveryOrigin(t *testing.T) {
	source, err := parseOrigin("https://example.com/start")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://EXAMPLE.com:443/next", true},
		{"https://example.com:444/next", false},
		{"http://example.com/next", false},
		{"https://foreign.test/next", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			got := scopedHeaders(source, tc.url, network.Headers{"authorization": "stale", "X-Secret": "stale", "Accept": "text/html"}, http.Header{"Authorization": {"Bearer secret"}, "X-Secret": {"custom"}})
			values := make(http.Header)
			for _, header := range got {
				values.Set(header.Name, header.Value)
			}
			if values.Get("Accept") != "text/html" {
				t.Fatal(values)
			}
			if tc.allowed {
				if values.Get("Authorization") != "Bearer secret" || values.Get("X-Secret") != "custom" {
					t.Fatal(values)
				}
			} else if values.Get("Authorization") != "" || values.Get("X-Secret") != "" {
				t.Fatal(values)
			}
		})
	}
}

func TestNetworkIdleTracksCompletionFailureAndReordering(t *testing.T) {
	n := newNetworkIdle()
	n.update("completed", -1)
	n.update("completed", 1)
	n.update("redirect", 1)
	n.update("redirect", 0)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if err := n.wait(ctx, time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("active redirect did not block: %v", err)
	}
	n.update("redirect", -1)
	if err := n.wait(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(n.requests) != 0 {
		t.Fatalf("completed requests retained: %v", n.requests)
	}
}

func TestNetworkIdleCompletionCanOvertakeEntireRedirectChain(t *testing.T) {
	n := newNetworkIdle()
	n.update("redirect", -1)
	n.update("redirect", 1)
	n.update("redirect", 0)
	n.update("redirect", 0)
	if err := n.wait(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(n.requests) != 0 {
		t.Fatalf("completed redirect retained: %v", n.requests)
	}
	for i := range 10000 {
		id := network.RequestID(fmt.Sprint(i))
		n.update(id, 1)
		n.update(id, -1)
	}
	if len(n.requests) != 0 {
		t.Fatalf("completed history retained: %d", len(n.requests))
	}
}

func testChrome(t *testing.T) string {
	t.Helper()
	for _, path := range []string{os.Getenv("CHROME_PATH"), "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium"} {
		if path != "" {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skip("Chrome/Chromium unavailable; set CHROME_PATH for live render regressions")
	return ""
}

func TestRenderBrowserScopesHeadersAcrossRedirectsAndSubrequests(t *testing.T) {
	chrome := testChrome(t)
	var mu sync.Mutex
	seen := make(map[string]http.Header)
	record := func(key string, r *http.Request) { mu.Lock(); seen[key] = r.Header.Clone(); mu.Unlock() }
	var source *httptest.Server
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record("foreign"+r.URL.Path, r)
		if r.URL.Path == "/bounce" {
			http.Redirect(w, r, source.URL+"/final", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer foreign.Close()
	source = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record("source"+r.URL.Path, r)
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/hop", http.StatusFound)
		case "/hop":
			http.Redirect(w, r, foreign.URL+"/bounce", http.StatusFound)
		case "/final":
			fmt.Fprintf(w, `<html><body>done<img src="%s/image"><img src="/image"></body></html>`, foreign.URL)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer source.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	_, err := RenderHTML(ctx, source.URL+"/start", Config{ChromePath: chrome, Headers: http.Header{"Authorization": {"Bearer private"}, "X-Secret": {"private"}, "Cookie": {"secret=private"}}, Wait: WaitIdle, IdleDelay: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, key := range []string{"source/start", "source/hop", "foreign/bounce", "source/final", "source/image", "foreign/image"} {
		headers, ok := seen[key]
		if !ok {
			t.Errorf("request not observed: %s", key)
			continue
		}
		for _, name := range []string{"Authorization", "X-Secret", "Cookie"} {
			if strings.HasPrefix(key, "source") {
				if headers.Get(name) == "" {
					t.Errorf("%s missing %s", key, name)
				}
			} else if headers.Get(name) != "" {
				t.Errorf("%s leaked %s", key, name)
			}
		}
	}
}

func TestRenderBrowserNetworkIdleWaitsForAsyncFetch(t *testing.T) {
	chrome := testChrome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			select {
			case <-time.After(350 * time.Millisecond):
				_, _ = fmt.Fprint(w, "hydrated")
			case <-r.Context().Done():
			}
		case "/fail":
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		default:
			_, _ = fmt.Fprint(w, `<html><body>waiting<script>addEventListener('load', () => setTimeout(async () => { const result = await fetch('/slow').then(r => r.text()); await fetch('/fail').catch(() => {}); document.body.textContent = result; }, 30));</script></body></html>`)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	html, err := RenderHTML(ctx, server.URL, Config{ChromePath: chrome, Wait: WaitIdle, IdleDelay: 150 * time.Millisecond})
	if err != nil || !strings.Contains(html, "<body>hydrated</body>") {
		t.Fatalf("html=%q err=%v", html, err)
	}
}

func TestRenderBrowserUTF8CapBeforeSnapshotTransfer(t *testing.T) {
	chrome := testChrome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, "<html><head></head><body>é😀</body></html>")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	html, err := RenderHTML(ctx, server.URL, Config{ChromePath: chrome})
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{len(html), len(html) - 1} {
		got, err := RenderHTML(ctx, server.URL, Config{ChromePath: chrome, MaxHTMLBytes: limit})
		if limit == len(html) {
			if err != nil || got != html {
				t.Fatalf("exact cap: html=%q err=%v", got, err)
			}
		} else if got != "" || !errors.Is(err, defuddle.ErrTooLarge) {
			t.Fatalf("over cap: html=%q err=%v", got, err)
		}
	}
}

func TestRenderBrowserNetworkIdleHonorsDeadline(t *testing.T) {
	chrome := testChrome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/never" {
			<-r.Context().Done()
			return
		}
		_, _ = fmt.Fprint(w, `<html><body><script>addEventListener('load', () => fetch('/never'));</script></body></html>`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	html, err := RenderHTML(ctx, server.URL, Config{ChromePath: chrome, Wait: WaitIdle, IdleDelay: 100 * time.Millisecond})
	if html != "" || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, defuddle.ErrTimeout) {
		t.Fatalf("html=%q err=%v", html, err)
	}
}

func TestRenderBrowserSnapshotIgnoresPagePrototypeTampering(t *testing.T) {
	chrome := testChrome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><body><script>
const actual = Object.getOwnPropertyDescriptor(Element.prototype, 'outerHTML').get;
Object.defineProperty(document.documentElement, 'outerHTML', {get() { return 'small'; }});
Object.defineProperty(Element.prototype, 'outerHTML', {get() { return 'small'; }});
String.prototype.charCodeAt = () => 0;
Object.prototype.toJSON = () => ({html: 'forged', tooLarge: false});
const p = document.createElement('p'); p.textContent = 'é😀'.repeat(10000); document.body.append(p);
</script></body></html>`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	html, err := RenderHTML(ctx, server.URL, Config{ChromePath: chrome, MaxHTMLBytes: 1024})
	if html != "" || !errors.Is(err, defuddle.ErrTooLarge) {
		t.Fatalf("tampered size: html=%q err=%v", html, err)
	}
	html, err = RenderHTML(ctx, server.URL, Config{ChromePath: chrome})
	if err != nil || !strings.Contains(html, strings.Repeat("é😀", 10000)) {
		t.Fatalf("tampered snapshot: bytes=%d err=%v", len(html), err)
	}
}
