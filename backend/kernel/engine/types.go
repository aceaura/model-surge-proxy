// Package engine owns all access to Mihomo's process-global runtime state.
package engine

import (
	"context"
	"errors"
	"time"
)

type Subscription struct{ ID string }

type Egress struct {
	ID, SubscriptionID, NodeName, Username, Password string
	ListenPort                                       int
	Enabled                                          bool
}

type Desired struct {
	Bind, ProviderDir string
	Subscriptions     []Subscription
	Egresses          []Egress
}

type NodeInfo struct {
	Name, Type string
	Alive      bool
}

type Status struct {
	State, Version, LastError   string
	StartedAt                   *time.Time
	EgressCount, ListeningCount int
}

const (
	StateDisabled = "disabled"
	StateStarting = "starting"
	StateReady    = "ready"
	StateError    = "error"
)

var (
	ErrInvalidConfig = errors.New("invalid_config")
	ErrNodeNotFound  = errors.New("node not found")
	ErrNotFound      = errors.New("kernel resource not found")
	ErrClosed        = errors.New("kernel engine is closed")
)

type Engine interface {
	Apply(context.Context, Desired) error
	Select(egressID, node string) error
	Nodes(subID string) ([]NodeInfo, error)
	Delay(context.Context, string, string, string, time.Duration) (int, error)
	ReloadProvider(context.Context, string) error
	Status() Status
	Close() error
}
