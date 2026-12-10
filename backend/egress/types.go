// Package egress manages authenticated mixed listeners exposed by the embedded
// kernel. Passwords are storage-only fields and never appear in ordinary views.
package egress

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aceaura/model-surge-proxy/backend/apperr"
)

type Status string

const (
	StatusReady             Status = "ready"
	StatusUntested          Status = "untested"
	StatusTestFailed        Status = "test_failed"
	StatusDisabled          Status = "disabled"
	StatusNodeMissing       Status = "node_missing"
	StatusKernelUnavailable Status = "kernel_unavailable"
)

type ProbeResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int    `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type TestResult struct {
	At     time.Time   `json:"at"`
	HTTP   ProbeResult `json:"http"`
	SOCKS5 ProbeResult `json:"socks5"`
}

func (r *TestResult) OK() bool {
	return r != nil && r.HTTP.OK && r.SOCKS5.OK
}

type Egress struct {
	ID             string
	Name           string
	SubscriptionID string
	NodeName       string
	ListenPort     int
	Username       string
	Password       string
	Enabled        bool
	LastTest       *TestResult
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type View struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	SubscriptionID   string      `json:"subscription_id"`
	SubscriptionName string      `json:"subscription_name"`
	NodeName         string      `json:"node_name"`
	NodeType         string      `json:"node_type"`
	ListenPort       int         `json:"listen_port"`
	Username         string      `json:"username"`
	HasPassword      bool        `json:"has_password"`
	Enabled          bool        `json:"enabled"`
	Status           Status      `json:"status"`
	LastTest         *TestResult `json:"last_test,omitempty"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
}

type EgressView = View

type Patch struct {
	Name           string
	SubscriptionID string
	NodeName       string
	Username       string
	Password       *string
	Enabled        bool
}

type Endpoint struct {
	HTTPURL   string `json:"http_url"`
	SOCKS5URL string `json:"socks5_url"`
}

var credentialPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

func NewCredentials() (username, password string, err error) {
	return CredentialsFrom(rand.Reader)
}

// CredentialsFrom permits deterministic failure tests while production always
// uses crypto/rand.Reader.
func CredentialsFrom(random io.Reader) (username, password string, err error) {
	var userBytes [4]byte
	if _, err := io.ReadFull(random, userBytes[:]); err != nil {
		return "", "", fmt.Errorf("generate egress username: %w", err)
	}
	var passwordBytes [32]byte
	if _, err := io.ReadFull(random, passwordBytes[:]); err != nil {
		return "", "", fmt.Errorf("generate egress password: %w", err)
	}
	return "msp_" + hex.EncodeToString(userBytes[:]), base64.RawURLEncoding.EncodeToString(passwordBytes[:]), nil
}

func Validate(value Egress) error {
	name := strings.TrimSpace(value.Name)
	if name == "" {
		return apperr.New(apperr.InvalidRequest, "name: 不能为空")
	}
	if utf8.RuneCountInString(name) > 64 {
		return apperr.New(apperr.InvalidRequest, "name: 不能超过 64 个字符")
	}
	if strings.TrimSpace(value.SubscriptionID) == "" || strings.ContainsAny(value.SubscriptionID, "/\\?#@ \t\r\n") {
		return apperr.New(apperr.InvalidRequest, "subscription_id: 无效")
	}
	if strings.TrimSpace(value.NodeName) == "" {
		return apperr.New(apperr.InvalidRequest, "node_name: 不能为空")
	}
	if utf8.RuneCountInString(value.NodeName) > 512 || strings.ContainsAny(value.NodeName, "\x00\r\n") {
		return apperr.New(apperr.InvalidRequest, "node_name: 节点名无效或过长")
	}
	if err := validateCredential("username", value.Username); err != nil {
		return err
	}
	return validateCredential("password", value.Password)
}

func validateCredential(field, value string) error {
	if len(value) < 8 || len(value) > 128 {
		return apperr.New(apperr.InvalidRequest, field+": 长度必须为 8–128 个字符")
	}
	if !credentialPattern.MatchString(value) {
		return apperr.New(apperr.InvalidRequest, field+": 仅允许 URL 安全字符 A-Z a-z 0-9 . _ ~ -")
	}
	return nil
}

func newID() (string, error) {
	var value [8]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate egress id: %w", err)
	}
	return "egr_" + hex.EncodeToString(value[:]), nil
}
