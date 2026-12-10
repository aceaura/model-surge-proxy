// Package subscription manages remote subscriptions, local provider snapshots,
// parsing, and scheduled refreshes.
package subscription

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
	"github.com/aceaura/model-surge-proxy/backend/redact"
)

type Subscription struct {
	ID              string
	Name            string
	URL             string
	AutoUpdate      bool
	IntervalMinutes int
	NodeCount       int
	UpdatedOKAt     *time.Time
	LastError       string
	LastErrorAt     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type View struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	HasURL          bool       `json:"has_url"`
	URLHost         string     `json:"url_host"`
	AutoUpdate      bool       `json:"auto_update"`
	IntervalMinutes int        `json:"interval_minutes"`
	NodeCount       int        `json:"node_count"`
	UpdatedOKAt     *time.Time `json:"updated_ok_at,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	LastErrorAt     *time.Time `json:"last_error_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// SubscriptionView is retained as a descriptive alias for API clients.
type SubscriptionView = View

type Patch struct {
	Name            string
	URL             *string
	AutoUpdate      bool
	IntervalMinutes int
}

func (s Subscription) View() View {
	view := View{
		ID: s.ID, Name: s.Name, HasURL: s.URL != "", AutoUpdate: s.AutoUpdate,
		IntervalMinutes: s.IntervalMinutes, NodeCount: s.NodeCount, UpdatedOKAt: s.UpdatedOKAt,
		LastError: redact.Text(s.LastError, s.URL), LastErrorAt: s.LastErrorAt,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	if parsed, err := url.Parse(s.URL); err == nil {
		view.URLHost = parsed.Hostname()
	}
	return view
}

func Validate(s Subscription) error {
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return apperr.New(apperr.InvalidRequest, "name: 不能为空")
	}
	if utf8.RuneCountInString(name) > 64 {
		return apperr.New(apperr.InvalidRequest, "name: 不能超过 64 个字符")
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return apperr.New(apperr.InvalidRequest, "url: 必须是无内嵌凭据的有效 http 或 https URL")
	}
	if s.IntervalMinutes < 30 || s.IntervalMinutes > 10080 {
		return apperr.New(apperr.InvalidRequest, "interval_minutes: 必须在 30–10080 分钟范围内")
	}
	return nil
}

func newID() (string, error) {
	var value [8]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate subscription id: %w", err)
	}
	return "sub_" + hex.EncodeToString(value[:]), nil
}
