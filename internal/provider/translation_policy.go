package provider

import "github.com/LubyRuffy/eino-swarm/internal/config"

// translationDefault uses only a published translator. A Gateway chat model
// is not a substitute when the account lacks a translation assignment.
func (s *AccountSource) translationDefault() config.ModelRef {
	const role = "translation"
	if s == nil || s.unavailable || !s.allowsRole(role) {
		return config.ModelRef{}
	}
	enabled, declared := s.Role(role)
	if declared && !enabled {
		return config.ModelRef{}
	}
	name := s.defaults[role]
	if name == "" && enabled && (!s.negotiated || s.managed || !s.capabilities.Capabilities[role].Configurable) {
		name = role
	}
	return config.ModelRef{ProviderID: s.id, Model: name}
}
