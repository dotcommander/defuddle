package defuddle

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPkgGoDevSymbolPipeline(t *testing.T) {
	raw, err := os.ReadFile("extractors/testdata/pkg_go_dev.html")
	require.NoError(t, err)
	result, err := ParseFromString(context.Background(), string(raw), &Options{
		URL: "https://pkg.go.dev/encoding/json#Decoder.Decode", Markdown: true,
	})
	require.NoError(t, err)
	require.NotNil(t, result.ExtractorType)
	assert.Equal(t, "pkggodev", *result.ExtractorType)
	assert.Equal(t, "encoding/json", result.Variables["packagePath"])
	assert.Equal(t, "go1.27.5", result.Variables["version"])
	assert.Contains(t, result.Content, `href="https://pkg.go.dev/io#Reader"`)
	assert.NotContains(t, result.Content, "javascript:")
	assert.NotContains(t, result.Content, "<script")
	assert.NotContains(t, result.Content, "DisallowUnknownFields returns")
	require.NotNil(t, result.ContentMarkdown)
	assert.Contains(t, *result.ContentMarkdown, "```go\nfunc (dec *Decoder) Decode(v any) error\n```")
	assert.Contains(t, *result.ContentMarkdown, "    println(\"stream example\")")
	assert.False(t, strings.Contains(*result.ContentMarkdown, "type example"))
}

func TestPkgGoDevRedirectAnchor(t *testing.T) {
	source, err := os.ReadFile("extractors/testdata/pkg_go_dev.html")
	require.NoError(t, err)
	client := &http.Client{Transport: sequenceTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/old" {
			return &http.Response{Request: req, StatusCode: 302, Header: http.Header{"Location": {"/encoding/json"}}, Body: http.NoBody}, nil
		}
		return &http.Response{Request: req, StatusCode: 200, Body: io.NopCloser(bytes.NewReader(source))}, nil
	})}
	result, err := ParseFromURL(t.Context(), "https://pkg.go.dev/old#Decoder.Decode", &Options{Client: client})
	require.NoError(t, err)
	assert.Equal(t, "Decoder.Decode", result.Variables["symbol"])
	assert.Contains(t, result.Content, "stream example")
	assert.NotContains(t, result.Content, "DisallowUnknownFields returns")
}
