package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/dotcommander/defuddle/extractors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var stdioCaptureMu sync.Mutex

const fixtureHTML = `<!doctype html><html><head><title>Fixture Title</title></head><body><article><p>Article body for parse cmd integration test, long enough to pass scoring.</p></article></body></html>`

func testDeps() (*Deps, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	return &Deps{
		Stdin:  io.NopCloser(strings.NewReader("")),
		Stdout: &stdout,
		Stderr: &stderr,
	}, &stdout, &stderr
}

func captureOutput(t *testing.T, fn func() error) (stdout, stderr string, runErr error) {
	t.Helper()
	stdioCaptureMu.Lock()
	defer stdioCaptureMu.Unlock()

	originalOut, originalErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	require.NoError(t, err)
	rErr, wErr, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout, os.Stderr = wOut, wErr
	defer func() {
		os.Stdout, os.Stderr = originalOut, originalErr
	}()

	runErr = fn()
	require.NoError(t, wOut.Close())
	require.NoError(t, wErr.Close())
	outBytes, err := io.ReadAll(rOut)
	require.NoError(t, err)
	errBytes, err := io.ReadAll(rErr)
	require.NoError(t, err)
	os.Stdout, os.Stderr = originalOut, originalErr
	return string(outBytes), string(errBytes), runErr
}

func writeFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.html")
	require.NoError(t, os.WriteFile(path, []byte(fixtureHTML), 0o600))
	return path
}

func nonEmptyLines(output string) []string {
	var lines []string
	for line := range strings.SplitSeq(output, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func parseCLI(t *testing.T, args ...string) (*CLI, *kong.Context) {
	t.Helper()
	cli := &CLI{}
	parser, err := kong.New(cli, kong.Name("defuddle"), kong.Vars{"version": "test"})
	require.NoError(t, err)
	ctx, err := parser.Parse(args)
	require.NoError(t, err)
	return cli, ctx
}

func TestRootHelpMatchesDocumentedSynopsis(t *testing.T) {
	t.Parallel()

	docs, err := os.ReadFile(filepath.Join("..", "..", "docs", "cli.md"))
	require.NoError(t, err)
	const synopsisStart = "## Synopsis\n\n```\n"
	_, after, found := strings.Cut(string(docs), synopsisStart)
	require.True(t, found, "docs/cli.md must contain a fenced Synopsis block")
	want, _, found := strings.Cut(after, "\n```")
	require.True(t, found, "docs/cli.md Synopsis fence must be closed")

	var stdout, stderr bytes.Buffer
	parser, err := newParser(&CLI{}, &stdout, &stderr)
	require.NoError(t, err)
	parser.Exit = func(int) { panic("help requested") }
	assert.PanicsWithValue(t, "help requested", func() {
		_, _ = parser.Parse([]string{"--help"})
	})
	assert.Empty(t, stderr.String())
	assert.Equal(t, want+"\n", stdout.String())
}

func TestKongParseCommandFlagsAndAlias(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "article.html")
	cli, ctx := parseCLI(t, "p", path, "-j", "-m", "--md", "-p", "title", "-o", "out", "-H", "X-Test: one", "--timeout", "2s", "--js")

	assert.Equal(t, "parse <source>", ctx.Command())
	assert.Equal(t, path, cli.Parse.Source)
	assert.True(t, cli.Parse.JSON)
	assert.True(t, cli.Parse.Markdown)
	assert.True(t, cli.Parse.MD)
	assert.Equal(t, "title", cli.Parse.Property)
	assert.Equal(t, "out", cli.Parse.Output)
	assert.Equal(t, []string{"X-Test: one"}, cli.Parse.Headers)
	assert.Equal(t, 2*time.Second, cli.Parse.Timeout)
	assert.True(t, cli.Parse.JS)
}

func TestKongBatchDefaultsAndFlags(t *testing.T) {
	t.Parallel()
	cli, _ := parseCLI(t, "batch", "-i", "urls.txt", "-c", "2", "-m", "--continue-on-error", "--timeout", "1500ms")
	assert.Equal(t, "urls.txt", cli.Batch.Input)
	assert.Equal(t, 2, cli.Batch.Concurrency)
	assert.True(t, cli.Batch.Markdown)
	assert.True(t, cli.Batch.ContinueOnError)
	assert.Equal(t, 1500*time.Millisecond, cli.Batch.Timeout)

	defaults, _ := parseCLI(t, "batch")
	assert.Equal(t, 5, defaults.Batch.Concurrency)
}

func TestParseOptionsFileJSON(t *testing.T) {
	t.Parallel()
	path := writeFixture(t)
	opts := &ParseOptions{Source: path, JSON: true, Timeout: 30 * time.Second, RenderWait: "load", RenderTimeout: 30 * time.Second}

	deps, stdout, stderr := testDeps()
	err := opts.Run(t.Context(), deps)
	require.NoError(t, err)
	assert.Empty(t, stderr.String())
	var result map[string]any
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &result))
	assert.Equal(t, "Fixture Title", result["title"])
}

func TestParseOptionsFileOutputModes(t *testing.T) {
	t.Parallel()
	path := writeFixture(t)
	tests := []struct {
		name string
		opts ParseOptions
		want string
	}{
		{name: "html", opts: ParseOptions{Source: path}, want: "Article body for parse cmd integration test"},
		{name: "markdown", opts: ParseOptions{Source: path, Markdown: true}, want: "Article body for parse cmd integration test"},
		{name: "property", opts: ParseOptions{Source: path, Property: "title"}, want: "Fixture Title\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			deps, stdout, stderr := testDeps()
			err := tt.opts.Run(t.Context(), deps)
			require.NoError(t, err)
			assert.Empty(t, stderr.String())
			assert.Contains(t, stdout.String(), tt.want)
			if tt.name == "markdown" {
				assert.NotContains(t, stdout.String(), "<article>")
			}
		})
	}
}

func TestParseOptionsPropertyNotFound(t *testing.T) {
	t.Parallel()
	opts := &ParseOptions{Source: writeFixture(t), Property: "nonsense"}
	deps, _, _ := testDeps()
	err := opts.Run(t.Context(), deps)
	assert.ErrorIs(t, err, ErrPropertyNotFound)
}

func TestParseOptionsOutputFile(t *testing.T) {
	t.Parallel()
	outPath := filepath.Join(t.TempDir(), "out.html")
	opts := &ParseOptions{Source: writeFixture(t), Output: outPath}
	deps, stdout, stderr := testDeps()
	err := opts.Run(t.Context(), deps)
	require.NoError(t, err)
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), outPath)
	contents, err := os.ReadFile(outPath)
	require.NoError(t, err)
	assert.Contains(t, string(contents), "Article body for parse cmd integration test")
}

func TestParseOptionsLocalURL(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, fixtureHTML)
	}))
	t.Cleanup(server.Close)

	deps, stdout, _ := testDeps()
	err := (&ParseOptions{Source: server.URL}).Run(t.Context(), deps)
	require.NoError(t, err)
	assert.Contains(t, stdout.String(), "Article body for parse cmd integration test")
}

func TestParseOptionsNoSource(t *testing.T) {
	t.Parallel()
	if isStdinPiped() {
		t.Skip("stdin is piped")
	}
	deps, _, _ := testDeps()
	err := (&ParseOptions{}).Run(t.Context(), deps)
	assert.True(t, errors.Is(err, ErrParseUsage))
}

func TestBatchOptionsNoURLsAndConcurrencyValidation(t *testing.T) {
	t.Parallel()
	empty := filepath.Join(t.TempDir(), "urls.txt")
	require.NoError(t, os.WriteFile(empty, []byte("# none\n"), 0o600))
	deps, _, _ := testDeps()
	err := (&BatchOptions{Input: empty, Concurrency: 5}).Run(t.Context(), deps)
	assert.True(t, errors.Is(err, ErrNoURLs))

	err = (&BatchOptions{Input: empty, Concurrency: 0}).Run(t.Context(), deps)
	assert.True(t, errors.Is(err, ErrInvalidConcurrency))
}

func TestExtractorsOptionsMatchValidation(t *testing.T) {
	t.Parallel()
	deps, _, _ := testDeps()
	err := (&ExtractorsOptions{Match: ":bad-url"}).Run(deps)
	assert.True(t, errors.Is(err, ErrInvalidMatchURL))
}

func TestExtractorsOptionsListAndMatch(t *testing.T) {
	t.Parallel()
	extractors.InitializeBuiltins()

	deps, stdout, stderr := testDeps()
	err := (&ExtractorsOptions{}).Run(deps)
	require.NoError(t, err)
	assert.Empty(t, stderr.String())
	assert.Contains(t, stdout.String(), "github.com")
	assert.Contains(t, stdout.String(), "DOM-gated catchall (Discourse, Mastodon)")

	deps, stdout, stderr = testDeps()
	err = (&ExtractorsOptions{Match: "https://github.com/dotcommander/defuddle/issues/1"}).Run(deps)
	require.NoError(t, err)
	assert.Empty(t, stderr.String())
	assert.True(t, strings.HasPrefix(stdout.String(), "MATCH:"))
	assert.Contains(t, stdout.String(), "github.com")
}

func TestExtractorsOptionsNoMatch(t *testing.T) {
	t.Parallel()
	deps, stdout, stderr := testDeps()
	err := (&ExtractorsOptions{Match: "https://no-extractor-for-this.example.invalid/path"}).Run(deps)
	require.NoError(t, err)
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), "no URL-specific extractor matches the given URL")
}

func TestBatchOptionsProducesJSONL(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, fixtureHTML)
	}))
	t.Cleanup(server.Close)
	input := filepath.Join(t.TempDir(), "urls.txt")
	require.NoError(t, os.WriteFile(input, []byte(server.URL+"/a\n"+server.URL+"/b\n"), 0o600))

	deps, stdout, stderr := testDeps()
	err := (&BatchOptions{Input: input, Concurrency: 2}).Run(t.Context(), deps)
	require.NoError(t, err)
	assert.Empty(t, stderr.String())
	lines := nonEmptyLines(stdout.String())
	require.Len(t, lines, 2)
	for _, line := range lines {
		var result map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &result))
		assert.Equal(t, "Fixture Title", result["title"])
	}
}

func TestBatchOptionsContinueOnError(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fixtureHTML)
	}))
	t.Cleanup(server.Close)
	badServer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	badURL := badServer.URL + "/bad"
	badServer.Close()
	input := filepath.Join(t.TempDir(), "urls.txt")
	require.NoError(t, os.WriteFile(input, []byte(server.URL+"/good\n"+badURL+"\n"), 0o600))

	deps, stdout, _ := testDeps()
	err := (&BatchOptions{Input: input, Concurrency: 2, ContinueOnError: true}).Run(t.Context(), deps)
	require.NoError(t, err)
	lines := nonEmptyLines(stdout.String())
	require.Len(t, lines, 2)
	var foundError bool
	for _, line := range lines {
		var result map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &result))
		if result["error"] != nil {
			assert.Equal(t, badURL, result["url"])
			foundError = true
		}
	}
	assert.True(t, foundError)
}

func TestBatchOptionsStopsOnError(t *testing.T) {
	t.Parallel()
	badServer := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	badURL := badServer.URL + "/bad"
	badServer.Close()
	input := filepath.Join(t.TempDir(), "urls.txt")
	require.NoError(t, os.WriteFile(input, []byte(badURL+"\n"), 0o600))

	deps, stdout, _ := testDeps()
	err := (&BatchOptions{Input: input, Concurrency: 1}).Run(t.Context(), deps)
	require.Error(t, err)
	assert.Contains(t, err.Error(), badURL)
	assert.Empty(t, stdout.String())
}

func TestParseOptionsRenderAuto(t *testing.T) {
	t.Parallel()
	t.Run("static page does not render", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, fixtureHTML)
		}))
		t.Cleanup(server.Close)
		deps, stdout, stderr := testDeps()
		err := (&ParseOptions{Source: server.URL, RenderAuto: true}).Run(t.Context(), deps)
		require.NoError(t, err)
		assert.Empty(t, stderr.String())
		assert.Contains(t, stdout.String(), "Article body for parse cmd integration test")
	})

	t.Run("shell degrades without chrome", func(t *testing.T) {
		t.Parallel()
		shellPage := `<!doctype html><html><head><title>App</title></head><body><div id="root"></div><noscript>You need to enable JavaScript to run this app.</noscript><script src="/main.js"></script></body></html>`
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, shellPage)
		}))
		t.Cleanup(server.Close)
		opts := &ParseOptions{Source: server.URL, RenderAuto: true, ChromePath: filepath.Join(t.TempDir(), "no-such-chrome")}
		deps, _, stderr := testDeps()
		err := opts.Run(t.Context(), deps)
		require.NoError(t, err)
		assert.Contains(t, stderr.String(), "auto-render skipped")
	})
}

func TestKongRejectsUnknownCommandAndExtraParseArgument(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"unknown"}, {"parse", "one", "two"}} {
		cli := &CLI{}
		parser, err := kong.New(cli, kong.Name("defuddle"), kong.Vars{"version": "test"})
		require.NoError(t, err)
		_, err = parser.Parse(args)
		assert.Error(t, err)
	}
}
