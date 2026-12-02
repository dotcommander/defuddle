package defuddle

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errRedirectRejected = errors.New("caller rejected redirect")

type scopedRedirectTransport func(*http.Request) (*http.Response, error)

func (f scopedRedirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func redirectTestResponse(req *http.Request, location string) *http.Response {
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/html"}},
		Body:       io.NopCloser(strings.NewReader(pageHTML("redirect"))),
		Request:    req,
	}
	if location != "" {
		response.StatusCode = http.StatusFound
		response.Header.Set("Location", location)
	}
	return response
}

func TestParseFromURL_OptionHeadersStayWithinOrigin(t *testing.T) {
	t.Parallel()
	for name, target := range map[string]string{
		"same":              "https://original.example/final",
		"same default port": "https://ORIGINAL.example:443/final",
		"foreign host":      "https://foreign.example/final",
		"foreign port":      "https://original.example:444/final",
		"foreign scheme":    "http://original.example/final",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			headers := http.Header{"Authorization": {"Bearer secret"}, "X-Api-Key": {"private"}}
			original := headers.Clone()
			client := &http.Client{Transport: scopedRedirectTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/start" {
					assert.Equal(t, "private", req.Header.Get("X-Api-Key"))
					return redirectTestResponse(req, target), nil
				}
				want := ""
				if strings.HasPrefix(name, "same") {
					want = "private"
				}
				assert.Equal(t, want, req.Header.Get("X-Api-Key"))
				if want == "" {
					assert.Empty(t, req.Header.Get("Authorization"))
				} else {
					assert.Equal(t, "Bearer secret", req.Header.Get("Authorization"))
				}
				return redirectTestResponse(req, ""), nil
			})}
			_, err := ParseFromURL(t.Context(), "https://original.example/start", &Options{Client: client, Headers: headers})
			require.NoError(t, err)
			assert.Equal(t, original, headers)
			assert.Nil(t, client.CheckRedirect)
		})
	}
}

func TestParseFromURL_ComposesRedirectPolicy(t *testing.T) {
	t.Parallel()
	for _, rewrite := range []bool{false, true} {
		t.Run(map[bool]string{false: "preserves mutations", true: "rescopes rewritten destination"}[rewrite], func(t *testing.T) {
			t.Parallel()
			calls := 0
			policy := func(req *http.Request, via []*http.Request) error {
				calls++
				assert.Len(t, via, 1)
				assert.Equal(t, "private", req.Header.Get("X-Api-Key"))
				req.Header.Set("X-Callback", "kept")
				req.Header.Set("X-Api-Key", "callback-value")
				if rewrite {
					req.URL.Host = "foreign.example"
					// Noncanonical keys must not bypass the origin boundary.
					req.Header["x-api-key"] = []string{"lowercase-secret"}
				}
				return nil
			}
			client := &http.Client{CheckRedirect: policy}
			client.Transport = scopedRedirectTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/start" {
					return redirectTestResponse(req, "/final"), nil
				}
				assert.Equal(t, "kept", req.Header.Get("X-Callback"))
				if rewrite {
					assert.Equal(t, "foreign.example", req.URL.Host)
					assert.Empty(t, req.Header.Values("X-Api-Key"))
					assert.NotContains(t, req.Header, "x-api-key")
				} else {
					assert.Equal(t, "callback-value", req.Header.Get("X-Api-Key"))
				}
				return redirectTestResponse(req, ""), nil
			})
			_, err := ParseFromURL(t.Context(), "https://original.example/start", &Options{Client: client, Headers: http.Header{"X-Api-Key": {"private"}}})
			require.NoError(t, err)
			assert.Equal(t, 1, calls)
			assert.Equal(t, reflect.ValueOf(policy).Pointer(), reflect.ValueOf(client.CheckRedirect).Pointer())
		})
	}
}

func TestParseFromURL_RedirectPolicyStops(t *testing.T) {
	t.Parallel()
	for name, policy := range map[string]func(*http.Request, []*http.Request) error{
		"last response": func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		"caller error":  func(*http.Request, []*http.Request) error { return errRedirectRejected },
		"default limit": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			requests := 0
			client := &http.Client{CheckRedirect: policy, Transport: scopedRedirectTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				return redirectTestResponse(req, "/again"), nil
			})}
			_, err := ParseFromURL(t.Context(), "https://original.example/start", &Options{Client: client})
			require.Error(t, err)
			switch name {
			case "last response":
				var status *HTTPStatusError
				require.ErrorAs(t, err, &status)
				assert.Equal(t, http.StatusFound, status.StatusCode)
				assert.Equal(t, 1, requests)
			case "caller error":
				assert.ErrorIs(t, err, errRedirectRejected)
				assert.Equal(t, 1, requests)
			case "default limit":
				assert.Contains(t, err.Error(), "stopped after 10 redirects")
				assert.Equal(t, 10, requests)
			}
		})
	}
}

func TestParseFromURLs_SharedClientOriginIsolation(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	calls := 0
	policy := func(req *http.Request, _ []*http.Request) error {
		mu.Lock()
		calls++
		mu.Unlock()
		req.Header.Set("X-Callback", "kept")
		return nil
	}
	headers := http.Header{"X-Api-Key": {"private"}}
	client := &http.Client{CheckRedirect: policy, Transport: scopedRedirectTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/start" {
			if req.URL.Host == "one.example" {
				return redirectTestResponse(req, "https://foreign.example/final"), nil
			}
			return redirectTestResponse(req, "/final"), nil
		}
		assert.Equal(t, "kept", req.Header.Get("X-Callback"))
		if req.URL.Host == "foreign.example" {
			assert.Empty(t, req.Header.Get("X-Api-Key"))
		} else {
			assert.Equal(t, "private", req.Header.Get("X-Api-Key"))
		}
		return redirectTestResponse(req, ""), nil
	})}
	results := ParseFromURLs(t.Context(), []string{"https://one.example/start", "https://two.example/start"}, &Options{Client: client, Headers: headers})
	for _, result := range results {
		require.NoError(t, result.Err)
	}
	assert.Equal(t, 2, calls)
	assert.Equal(t, "private", headers.Get("X-Api-Key"))
	assert.Equal(t, reflect.ValueOf(policy).Pointer(), reflect.ValueOf(client.CheckRedirect).Pointer())
}

func TestParseFromURL_ReturnToOriginalOrigin(t *testing.T) {
	t.Parallel()
	client := &http.Client{Transport: scopedRedirectTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/start":
			assert.Equal(t, "private", req.Header.Get("X-Api-Key"))
			return redirectTestResponse(req, "https://foreign.example/away"), nil
		case "/away":
			assert.Empty(t, req.Header.Get("X-Api-Key"))
			assert.Empty(t, req.Header.Get("Authorization"))
			return redirectTestResponse(req, "https://original.example/final"), nil
		default:
			assert.Equal(t, "private", req.Header.Get("X-Api-Key"))
			assert.Equal(t, "Bearer secret", req.Header.Get("Authorization"))
			return redirectTestResponse(req, ""), nil
		}
	})}
	_, err := ParseFromURL(t.Context(), "https://original.example/start", &Options{
		Client:  client,
		Headers: http.Header{"Authorization": {"Bearer secret"}, "X-Api-Key": {"private"}},
	})
	require.NoError(t, err)
}

func TestParseFromURL_OriginHostIdentity(t *testing.T) {
	require.False(t, sameHTTPHost("βόλος.example", "βόλοσ.example"))
	require.False(t, sameHTTPHost("fe80::1%en0", "fe80::1%EN0"))
	require.True(t, sameHTTPHost("bücher.example", "xn--bcher-kva.example"))
}
