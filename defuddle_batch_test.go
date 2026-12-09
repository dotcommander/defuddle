package defuddle

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var errSequenceFixtureFetch = errors.New("fixture fetch failure")

type sequenceTransport func(*http.Request) (*http.Response, error)

func (f sequenceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func sequenceResponse(req *http.Request) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/html"}},
		Body:       io.NopCloser(strings.NewReader(pageHTML(req.URL.Path))),
		Request:    req,
	}
}

func TestParseFromURLsSeqCompletionOrder(t *testing.T) {
	t.Parallel()
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	client := &http.Client{Transport: sequenceTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/slow" {
			close(slowStarted)
			select {
			case <-releaseSlow:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		} else {
			<-slowStarted
		}
		return sequenceResponse(req), nil
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	urls := []string{"https://example.com/slow", "https://example.com/fast"}
	var indexes []int
	for index, item := range ParseFromURLsSeq(ctx, urls, &Options{Client: client, MaxConcurrency: 2}) {
		if item.Err != nil {
			t.Fatalf("result %d: %v", index, item.Err)
		}
		if item.URL != urls[index] || item.Result.Title != "page-"+strings.TrimPrefix(item.URL, "https://example.com") {
			t.Fatalf("result %d lost input identity: %#v", index, item)
		}
		indexes = append(indexes, index)
		if len(indexes) == 1 {
			if index != 1 {
				t.Fatalf("first index = %d, want completed fast input 1", index)
			}
			close(releaseSlow)
		}
	}
	if len(indexes) != 2 || indexes[1] != 0 {
		t.Fatalf("indexes = %v, want [1 0]", indexes)
	}
}

func TestParseFromURLsSeqBreakCancelsAndJoins(t *testing.T) {
	t.Parallel()
	slowStarted := make(chan struct{})
	slowStopped := make(chan struct{})
	client := &http.Client{Transport: sequenceTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/slow" {
			close(slowStarted)
			<-req.Context().Done()
			close(slowStopped)
			return nil, req.Context().Err()
		}
		<-slowStarted
		return sequenceResponse(req), nil
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for index, item := range ParseFromURLsSeq(ctx, []string{"https://example.com/slow", "https://example.com/fast"}, &Options{Client: client, MaxConcurrency: 2}) {
		if index != 1 || item.Err != nil {
			t.Fatalf("first result = %d, %v", index, item.Err)
		}
		break
	}
	select {
	case <-slowStopped:
	default:
		t.Fatal("iteration returned before outstanding request stopped")
	}
	if ctx.Err() != nil {
		t.Fatalf("iteration canceled caller context: %v", ctx.Err())
	}
}

func TestParseFromURLsSeqConcurrencyAndErrors(t *testing.T) {
	t.Parallel()
	var active, peak atomic.Int32
	client := &http.Client{Transport: sequenceTransport(func(req *http.Request) (*http.Response, error) {
		count := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); count > old; old = peak.Load() {
			if peak.CompareAndSwap(old, count) {
				break
			}
		}
		if req.URL.Path == "/bad" {
			return nil, errSequenceFixtureFetch
		}
		return sequenceResponse(req), nil
	})}
	urls := []string{"https://example.com/one", "https://example.com/bad", "https://example.com/two", "https://example.com/three"}
	seen := make(map[int]bool)
	for index, item := range ParseFromURLsSeq(t.Context(), urls, &Options{Client: client, MaxConcurrency: 2}) {
		if seen[index] || item.URL != urls[index] {
			t.Fatalf("invalid input identity at index %d: %#v", index, item)
		}
		seen[index] = true
		if (index == 1) != (item.Err != nil) {
			t.Fatalf("result %d error = %v", index, item.Err)
		}
	}
	if len(seen) != len(urls) || peak.Load() > 2 {
		t.Fatalf("yielded %d results, peak concurrency %d", len(seen), peak.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range ParseFromURLsSeq(ctx, urls, &Options{Client: client}) {
		t.Fatal("pre-canceled sequence yielded a result")
	}
}
