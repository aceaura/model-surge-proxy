package subscription

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
)

const (
	MaxSubscriptionBytes  = 10 * 1024 * 1024
	subscriptionUserAgent = "mihomo/1.19.34"
)

// Fetcher always connects directly: proxy environment variables and the
// machine's default proxy are intentionally not consulted.
type Fetcher struct {
	client *http.Client
}

func NewFetcher() *Fetcher {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Fetcher{client: &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			if len(via) > 0 && req.URL.Scheme != via[len(via)-1].URL.Scheme {
				return fmt.Errorf("cross-protocol redirect rejected")
			}
			return nil
		},
	}}
}

func (f *Fetcher) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, apperr.New(apperr.SubscriptionFetchFailed, "subscription request is invalid")
	}
	req.Header.Set("User-Agent", subscriptionUserAgent)
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, apperr.Wrap(apperr.SubscriptionFetchFailed, "subscription fetch failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, apperr.New(apperr.SubscriptionFetchFailed, fmt.Sprintf("subscription returned HTTP %d", resp.StatusCode))
	}
	reader := io.LimitReader(resp.Body, MaxSubscriptionBytes+1)
	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, apperr.Wrap(apperr.SubscriptionFetchFailed, "read subscription", err)
	}
	if len(body) > MaxSubscriptionBytes {
		return nil, apperr.New(apperr.SubscriptionFetchFailed, "subscription exceeds 10MB limit")
	}
	return body, nil
}
