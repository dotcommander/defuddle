package extractors

import (
	"os"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPkgGoDevExtractor(t *testing.T) {
	raw, err := os.ReadFile("testdata/pkg_go_dev.html")
	require.NoError(t, err)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(raw)))
	require.NoError(t, err)
	for _, tc := range []struct {
		fragment string
		include  string
		exclude  string
	}{
		{"Decoder.Decode", "stream example", "DisallowUnknownFields returns"},
		{"Decoder", "type example", "stream example"},
		{"NewDecoder", "A constructor reads", "stream example"},
		{"example-Decoder.Decode-Stream", "stream example", "Decode reads the next"},
		{"First", "Grouped constant documentation", "Unrelated constant documentation"},
		{"", "DisallowUnknownFields returns", "Duplicate index"},
	} {
		t.Run(tc.fragment, func(t *testing.T) {
			ext := NewPkgGoDevExtractor(doc, "https://pkg.go.dev/encoding/json#"+tc.fragment, nil)
			require.True(t, ext.CanExtract())
			result := ext.Extract()
			require.NotNil(t, result)
			assert.Contains(t, result.ContentHTML, tc.include)
			assert.NotContains(t, result.ContentHTML, tc.exclude)
			assert.NotContains(t, result.ContentHTML, "<script")
			assert.NotContains(t, result.ContentHTML, "<button")
			assert.Equal(t, "encoding/json", result.Variables["packagePath"])
			assert.Equal(t, "go1.27.5", result.Variables["version"])
			assert.Equal(t, tc.fragment, result.Variables["symbol"])
		})
	}
	for _, rawURL := range []string{
		"https://pkg.go.dev/encoding/json#Missing",
		"https://pkg.go.dev.evil.test/encoding/json#Decoder",
		"https://example.com/encoding/json#Decoder",
	} {
		assert.False(t, NewPkgGoDevExtractor(doc, rawURL, nil).CanExtract(), rawURL)
	}
	doc.Find(".go-Main-headerTitle, [data-test-id=UnitHeader-version]").Remove()
	versioned := NewPkgGoDevExtractor(doc, "https://pkg.go.dev/example.com/module@v1.2.3/sub#Decoder", nil).Extract()
	require.NotNil(t, versioned)
	assert.Equal(t, "example.com/module/sub", versioned.Variables["packagePath"])
	assert.Equal(t, "v1.2.3", versioned.Variables["version"])
}
