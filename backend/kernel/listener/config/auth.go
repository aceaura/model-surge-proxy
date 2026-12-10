package config

import (
	"github.com/aceaura/model-surge-proxy/backend/kernel/component/auth"
	"github.com/aceaura/model-surge-proxy/backend/kernel/listener/reality"
)

// AuthServer for http/socks/mixed server
type AuthServer struct {
	Enable         bool
	Listen         string
	AuthStore      auth.AuthStore
	Certificate    string
	PrivateKey     string
	ClientAuthType string
	ClientAuthCert string
	EchKey         string
	RealityConfig  reality.Config
}
