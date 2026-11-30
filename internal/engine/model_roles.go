package engine

import "github.com/LubyRuffy/eino-swarm/internal/provider"

func (e *Engine) applyRoleModel(providerID, role, fallbackProvider, fallbackModel string) (string, string) {
	ref, configured := e.pool.ConversationRoleSelection(role, providerID, fallbackProvider, fallbackModel)
	if configured && ref.Model == "" {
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
