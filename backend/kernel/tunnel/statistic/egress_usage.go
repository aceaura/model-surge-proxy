package statistic

import (
	"sync"

	"github.com/aceaura/model-surge-proxy/backend/kernel/common/atomic"
)

// EgressUsageDelta carries one sampling period's accumulated traffic for a
// single egress, keyed elsewhere by the inbound listener name (= egress ID).
type EgressUsageDelta struct {
	Upload      int64
	Download    int64
	Connections int64
}

type egressUsageCounter struct {
	upload      atomic.Int64
	download    atomic.Int64
	connections atomic.Int64
}

var egressUsageRegistry = struct {
	sync.RWMutex
	counters map[string]*egressUsageCounter
}{counters: make(map[string]*egressUsageCounter)}

func egressUsageFor(inName string) *egressUsageCounter {
	egressUsageRegistry.RLock()
	counter := egressUsageRegistry.counters[inName]
	egressUsageRegistry.RUnlock()
	if counter != nil {
		return counter
	}
	egressUsageRegistry.Lock()
	defer egressUsageRegistry.Unlock()
	if counter = egressUsageRegistry.counters[inName]; counter == nil {
		counter = &egressUsageCounter{}
		egressUsageRegistry.counters[inName] = counter
	}
	return counter
}

// AddEgressTraffic accumulates proxied bytes for an inbound. Empty names
// (non-egress inbounds) and zero deltas are ignored.
func AddEgressTraffic(inName string, upload, download int64) {
	if inName == "" || (upload == 0 && download == 0) {
		return
	}
	counter := egressUsageFor(inName)
	counter.upload.Add(upload)
	counter.download.Add(download)
}

// AddEgressConnection counts a newly established proxied connection.
func AddEgressConnection(inName string) {
	if inName == "" {
		return
	}
	egressUsageFor(inName).connections.Add(1)
}

// DrainEgressUsage returns and resets all pending per-egress deltas. Counters
// are kept registered so hot paths never re-allocate after a drain.
func DrainEgressUsage() map[string]EgressUsageDelta {
	egressUsageRegistry.Lock()
	defer egressUsageRegistry.Unlock()
	drained := make(map[string]EgressUsageDelta, len(egressUsageRegistry.counters))
	for name, counter := range egressUsageRegistry.counters {
		delta := EgressUsageDelta{
			Upload:      counter.upload.Swap(0),
			Download:    counter.download.Swap(0),
			Connections: counter.connections.Swap(0),
		}
		if delta.Upload != 0 || delta.Download != 0 || delta.Connections != 0 {
			drained[name] = delta
		}
	}
	return drained
}
