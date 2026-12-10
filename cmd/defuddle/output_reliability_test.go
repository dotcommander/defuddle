package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

func TestOutputReplacementPreservesDestinationOnFailure(t *testing.T) {
	dir := t.TempDir()
	dst, link := filepath.Join(dir, "article"), filepath.Join(dir, "link")
	require.NoError(t, os.WriteFile(dst, []byte("previous"), 0o640))
	require.NoError(t, os.Chmod(dst, 0o640))
	require.NoError(t, os.Symlink("article", link))
	broken := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
	require.ErrorIs(t, replaceOutput(link, broken), io.ErrUnexpectedEOF)
	data, err := os.ReadFile(dst)
	require.NoError(t, err)
	require.Equal(t, "previous", string(data))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)

	require.NoError(t, writeOutput(link, "complete"))
	data, err = os.ReadFile(dst)
	require.NoError(t, err)
	require.Equal(t, "complete", string(data))
	info, err := os.Stat(dst)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	target, err := os.Readlink(link)
	require.NoError(t, err)
	require.Equal(t, "article", target)
}

func TestOutputSyncFailurePreventsPublication(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"create", "overwrite"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			dst := filepath.Join(dir, "article")
			existing := name == "overwrite"
			if existing {
				require.NoError(t, os.WriteFile(dst, []byte("previous"), 0o600))
			}
			err := replaceOutputWithSync(dst, strings.NewReader("complete"), func(staged *os.File) error {
				info, err := staged.Stat()
				require.NoError(t, err)
				require.EqualValues(t, len("complete"), info.Size())
				return io.ErrUnexpectedEOF
			})
			require.ErrorIs(t, err, io.ErrUnexpectedEOF)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			if existing {
				require.Len(t, entries, 1)
				body, err := os.ReadFile(dst)
				require.NoError(t, err)
				require.Equal(t, "previous", string(body))
			} else {
				require.Empty(t, entries)
			}
		})
	}
}

func TestOutputCommandsPropagateStdoutFailure(t *testing.T) {
	stdioCaptureMu.Lock()
	defer stdioCaptureMu.Unlock()
	f, err := os.Open(os.DevNull) // Read-only descriptor, so every write fails.
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	saved := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = saved }()
	require.Error(t, writeOutput("", "article"))
	require.Error(t, (&ExtractorsOptions{}).Run(defaultDeps()))
	require.Error(t, (&ExtractorsOptions{Match: "https://github.com/example/repo"}).Run(defaultDeps()))
}

func TestFetchArgumentErrorsRedactValues(t *testing.T) {
	for _, header := range []string{"Authorization private-token", "private-token name: x", "X: private-token\r\nx"} {
		_, err := buildHTTPClient("", []string{header}, "", 0)
		require.ErrorIs(t, err, ErrInvalidHeaderFormat)
		require.NotContains(t, err.Error(), "private-token")
	}
	user := url.UserPassword("user", "private-token")
	invalidScheme := url.URL{Scheme: "ftp", Host: "localhost", User: user}
	invalidHost := "http://" + user.String() + "@[%"
	for _, proxy := range []string{invalidScheme.String(), invalidHost} {
		_, err := buildHTTPClient("", nil, proxy, 0)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private-token")
		require.Equal(t, exitValidation, exitCodeFor(err))
	}
}

func TestFetchRedirectScopesCustomHeadersToOrigin(t *testing.T) {
	const key = "X-Private-Header"
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(key) != "" {
			t.Error("custom header reached a different origin")
		}
	}))
	defer other.Close()
	same := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(key) != "present" {
			t.Error("missing same-origin header")
		}
		next := other.URL
		if r.URL.Path == "/" {
			next = "/next"
		}
		http.Redirect(w, r, next, http.StatusFound)
	}))
	defer same.Close()
	client, err := buildHTTPClient("", []string{key + ": present"}, "", 0)
	require.NoError(t, err)
	defer client.client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, same.URL, nil)
	require.NoError(t, err)
	req.Header = client.headers.Clone()
	resp, err := client.client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
}
