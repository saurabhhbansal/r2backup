package account

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// dropFirst closes the connection on the first n requests without an answer,
// the way a network that stalls a request now and then looks to the client.
func dropFirst(t *testing.T, n int32, ok http.HandlerFunc) (*httptest.Server, *int32) {
	t.Helper()
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) <= n {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		ok(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestGetIsSentAgainAfterADroppedRequest(t *testing.T) {
	srv, hits := dropFirst(t, 1, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"devices":[{"device_name":"pc","os":"windows"}]}`))
	})
	devs, err := NewClient(srv.URL, nil).ListDevices(context.Background(), "tok")
	if err != nil {
		t.Fatalf("ListDevices after one dropped request: %v", err)
	}
	if len(devs) != 1 || atomic.LoadInt32(hits) != 2 {
		t.Fatalf("devices %v after %d requests", devs, atomic.LoadInt32(hits))
	}
}

// A sign-in code must count once, so a POST is not sent again.
func TestPostIsNotSentAgain(t *testing.T) {
	srv, hits := dropFirst(t, 1, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	if err := NewClient(srv.URL, nil).RequestCode(context.Background(), "me@example.com"); err == nil {
		t.Fatal("a dropped POST reported success")
	}
	if n := atomic.LoadInt32(hits); n != 1 {
		t.Fatalf("POST sent %d times", n)
	}
}
