package defuddle

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

var errAuditTransport = errors.New("transport secret private")

type auditTransport struct{ err error }

func (a auditTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, a.err }

func TestAuditURLDiagnostics(t *testing.T) {
	t.Parallel()
	secret := "http://user:secret@example.com/path?token=private#fragment"
	sentinel := errAuditTransport
	_, err := ParseFromURL(context.Background(), secret, &Options{Client: &http.Client{Transport: auditTransport{sentinel}}})
	if !errors.Is(err, sentinel) {
		t.Fatalf("lost cause: %v", err)
	}
	for _, s := range []string{"secret", "private", "user", "token", "fragment"} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("leaked %q: %v", s, err)
		}
	}
	status := (&HTTPStatusError{URL: secret, Status: "403 Forbidden"}).Error()
	if strings.Contains(status, "secret") || strings.Contains(status, "private") {
		t.Fatal(status)
	}
}
