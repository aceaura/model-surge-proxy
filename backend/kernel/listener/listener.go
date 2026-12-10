package listener

import (
	"errors"
	"sync"

	C "github.com/aceaura/model-surge-proxy/backend/kernel/constant"
	LC "github.com/aceaura/model-surge-proxy/backend/kernel/listener/config"
	"github.com/aceaura/model-surge-proxy/backend/kernel/log"
	"github.com/aceaura/model-surge-proxy/backend/kernel/tunnel"
)

// This fused listener registry intentionally contains named inbound listeners
// only. Global HTTP/SOCKS/mixed ports, transparent proxying and TUN are not
// available in model-surge-proxy.
var (
	inboundListeners = map[string]C.InboundListener{}
	inboundMux       sync.Mutex
	allowLan         bool
	bindAddress      = "*"
)

type Ports struct {
	Port              int    `json:"port"`
	SocksPort         int    `json:"socks-port"`
	RedirPort         int    `json:"redir-port"`
	TProxyPort        int    `json:"tproxy-port"`
	MixedPort         int    `json:"mixed-port"`
	ShadowSocksConfig string `json:"ss-config"`
	VmessConfig       string `json:"vmess-config"`
}

func GetTunConf() LC.Tun          { return LC.Tun{Enable: false} }
func GetTuicConf() LC.TuicServer  { return LC.TuicServer{Enable: false} }
func AllowLan() bool              { return allowLan }
func BindAddress() string         { return bindAddress }
func SetAllowLan(value bool)      { allowLan = value }
func SetBindAddress(value string) { bindAddress = value }
func GetPorts() *Ports            { return &Ports{} }

// PatchInboundListeners applies the named-listener set. A failed replacement is
// left closed; the engine's post-apply port checks detect it and close the whole
// set, so a partial listener update cannot become a direct or unauthenticated
// fallback.
func PatchInboundListeners(newListenerMap map[string]C.InboundListener, _ C.Tunnel, dropOld bool) {
	inboundMux.Lock()
	defer inboundMux.Unlock()

	for name, newListener := range newListenerMap {
		if oldListener, ok := inboundListeners[name]; ok {
			if oldListener.Config().Equal(newListener.Config()) {
				continue
			}
			_ = oldListener.Close()
			delete(inboundListeners, name)
		}
		if err := newListener.Listen(tunnel.Tunnel); err != nil {
			log.Errorln("Listener %s listen err: %s", name, err.Error())
			continue
		}
		inboundListeners[name] = newListener
	}

	if dropOld {
		for name, oldListener := range inboundListeners {
			if _, ok := newListenerMap[name]; !ok {
				_ = oldListener.Close()
				delete(inboundListeners, name)
			}
		}
	}
}

func ListeningCount() int {
	inboundMux.Lock()
	defer inboundMux.Unlock()
	return len(inboundListeners)
}

func CloseAll() error {
	inboundMux.Lock()
	defer inboundMux.Unlock()
	var errs []error
	for name, oldListener := range inboundListeners {
		if err := oldListener.Close(); err != nil {
			errs = append(errs, err)
		}
		delete(inboundListeners, name)
	}
	return errors.Join(errs...)
}

func Cleanup() {
	if err := CloseAll(); err != nil {
		log.Warnln("close inbound listeners: %v", err)
	}
}
