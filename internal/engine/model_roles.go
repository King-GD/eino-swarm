package engine

import "github.com/LubyRuffy/eino-swarm/internal/provider"

func (e *Engine) compactModel(providerID, model string) (string, string) {
	ref, selected := e.pool.ConversationRoleSelection("compact", providerID, providerID, model)
	if selected && ref.Model == "" {
		return "", ""
	}
	return ref.ProviderID, ref.Model
}

// ModelPolicyView adds client preferences to the provider's permission view.
func (e *Engine) ModelPolicyView() provider.ModelPolicy {
	policy := e.pool.ModelPolicy()
	translation := e.cfg.SwarmSnapshot().SelectionTranslation
	policy.SelectionTranslation = &translation
	return policy
}
