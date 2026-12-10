package config

import C "github.com/aceaura/model-surge-proxy/backend/kernel/constant"

// matchRule is the only retained routing rule. Egress selection is performed
// by each named inbound's direct proxy group; unmatched traffic is rejected.
type matchRule struct{ adapter string }

func (r *matchRule) RuleType() C.RuleType { return C.MATCH }
func (r *matchRule) Match(*C.Metadata, C.RuleMatchHelper) (bool, string) {
	return true, r.adapter
}
func (r *matchRule) Adapter() string         { return r.adapter }
func (r *matchRule) Payload() string         { return "" }
func (r *matchRule) ProviderNames() []string { return nil }
func newMatchRule(adapter string) *matchRule { return &matchRule{adapter: adapter} }

var _ C.Rule = (*matchRule)(nil)
