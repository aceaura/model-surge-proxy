package testkit

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type SubscriptionRequest struct {
	At         time.Time
	Header     http.Header
	RemoteAddr string
}

// SubscriptionServer is a mutable subscription endpoint. Set can switch body
// and status between refreshes without changing its URL.
type SubscriptionServer struct {
	server   *httptest.Server
	mu       sync.Mutex
	body     []byte
	status   int
	requests []SubscriptionRequest
}

func NewSubscriptionServer(t testing.TB, body string) *SubscriptionServer {
	t.Helper()
	s := &SubscriptionServer{body: []byte(body), status: http.StatusOK}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, SubscriptionRequest{At: time.Now(), Header: r.Header.Clone(), RemoteAddr: r.RemoteAddr})
		body := append([]byte(nil), s.body...)
		status := s.status
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *SubscriptionServer) URL() string { return s.server.URL }

func (s *SubscriptionServer) Set(status int, body string) {
	s.mu.Lock()
	s.status = status
	s.body = []byte(body)
	s.mu.Unlock()
}

func (s *SubscriptionServer) Requests() []SubscriptionRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SubscriptionRequest, len(s.requests))
	for i, request := range s.requests {
		request.Header = request.Header.Clone()
		out[i] = request
	}
	return out
}
