package joplin_test

import (
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
)

func emptyTags(w http.ResponseWriter) {
	json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "has_more": false}) //nolint:errcheck
}

// bodyTrackingTransport wraps a RoundTripper and tracks how many response bodies
// are open simultaneously. If more than maxConcurrent bodies are open at once,
// it means a body was not closed before the next request started.
type bodyTrackingTransport struct {
	inner         http.RoundTripper
	active        atomic.Int32
	maxConcurrent atomic.Int32
}

func (t *bodyTrackingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.inner.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	current := t.active.Add(1)
	for {
		prev := t.maxConcurrent.Load()
		if current <= prev || t.maxConcurrent.CompareAndSwap(prev, current) {
			break
		}
	}
	resp.Body = &onCloseBody{ReadCloser: resp.Body, done: func() { t.active.Add(-1) }}
	return resp, nil
}

type onCloseBody struct {
	io.ReadCloser
	done func()
}

func (b *onCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.done()
	return err
}
