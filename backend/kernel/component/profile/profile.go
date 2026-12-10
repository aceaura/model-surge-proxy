package profile

import (
	"github.com/aceaura/model-surge-proxy/backend/kernel/common/atomic"
)

// StoreSelected is a global switch for storing selected proxy to cache
var StoreSelected = atomic.NewBool(true)
