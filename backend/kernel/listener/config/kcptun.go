package config

import "github.com/aceaura/model-surge-proxy/backend/kernel/transport/kcptun"

type KcpTun struct {
	Enable        bool `json:"enable"`
	kcptun.Config `json:",inline"`
}
