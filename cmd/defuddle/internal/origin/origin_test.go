package origin

import (
	"net/url"
	"testing"
)

func TestSame(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{"greek final vs medial sigma", "https://βόλος.example", "https://βόλοσ.example", false},
		{"ipv6 zone id case sensitive", "https://[fe80::1%25en0]/", "https://[fe80::1%25EN0]/", false},
		{"ipv6 zone id exact match", "https://[fe80::1%25en0]/a", "https://[fe80::1%25en0]/b", true},
		{"idn unicode vs punycode", "https://bücher.example", "https://xn--bcher-kva.example", true},
		{"default port http", "http://example.com/a", "http://example.com:80/b", true},
		{"default port https", "https://example.com/a", "https://example.com:443/b", true},
		{"non-default port mismatch", "https://example.com/a", "https://example.com:444/b", false},
		{"scheme mismatch", "http://example.com/a", "https://example.com/a", false},
		{"non-http ftp", "ftp://example.com/a", "ftp://example.com/b", false},
		{"non-http ws", "ws://example.com/a", "ws://example.com/b", false},
		{"empty hostnames", "https:///a", "https:///b", false},
		{"one empty hostname", "https://example.com/a", "https:///b", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, err := url.Parse(tc.a)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.a, err)
			}
			b, err := url.Parse(tc.b)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.b, err)
			}
			if got := Same(a, b); got != tc.want {
				t.Fatalf("Same(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}

	if Same(nil, &url.URL{Scheme: "https", Host: "example.com"}) {
		t.Fatal("Same(nil, valid) = true, want false")
	}
	if Same(&url.URL{Scheme: "https", Host: "example.com"}, nil) {
		t.Fatal("Same(valid, nil) = true, want false")
	}
}
