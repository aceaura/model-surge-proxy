package dns

// export functions from tunnel module

import "github.com/aceaura/model-surge-proxy/backend/kernel/tunnel"

const RespectRules = tunnel.DnsRespectRules

type dnsDialer = tunnel.DNSDialer

var newDNSDialer = tunnel.NewDNSDialer
