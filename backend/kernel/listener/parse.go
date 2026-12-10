package listener

import (
	"fmt"

	"github.com/aceaura/model-surge-proxy/backend/kernel/common/structure"
	C "github.com/aceaura/model-surge-proxy/backend/kernel/constant"
	IN "github.com/aceaura/model-surge-proxy/backend/kernel/listener/inbound"
)

// ParseListener accepts only explicitly supported inbound listeners. In
// particular, TUN, redir, tproxy and generic tunnels fail at configuration
// parse time instead of being accepted and silently ignored.
func ParseListener(mapping map[string]any) (C.InboundListener, error) {
	decoder := structure.NewDecoder(structure.Option{TagName: "inbound", WeaklyTypedInput: true, KeyReplacer: structure.DefaultKeyReplacer})
	proxyType, existType := mapping["type"].(string)
	if !existType {
		return nil, fmt.Errorf("missing type")
	}

	var (
		listener C.InboundListener
		err      error
	)
	switch proxyType {
	case "mixed":
		option := &IN.MixedOption{UDP: false}
		if err = decoder.Decode(mapping, option); err == nil {
			listener, err = IN.NewMixed(option)
		}
	case "socks":
		option := &IN.SocksOption{UDP: false}
		if err = decoder.Decode(mapping, option); err == nil {
			listener, err = IN.NewSocks(option)
		}
	case "http":
		option := &IN.HTTPOption{}
		if err = decoder.Decode(mapping, option); err == nil {
			listener, err = IN.NewHTTP(option)
		}
	default:
		return nil, fmt.Errorf("unsupported inbound listener type: %s", proxyType)
	}
	return listener, err
}
