package provider

import (
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// AutomaticTitleModel resolves the default namer for work without a conversation.
func (p *Pool) AutomaticTitleModel() (ref config.ModelRef, role string, fixed bool, err error) {
	if p.localExecution() {
		if ref, selected := p.RoleSelection("title", "", ""); selected {
			if ref.Model == "" {
				return ref, "", false, ErrModelPolicy
			}
			return ref, "title", p.UsesFixedChatRole(ref.ProviderID, "title", ref.Model), nil
		}
	}
	if p.localExecution() || p.mock && p.activeAccount() == nil {
		prov, err := p.ResolveModel("", "")
		return config.ModelRef{ProviderID: prov.ID, Model: prov.Model}, "conversation", false, err
	}
	src := p.activeAccount()
	if src == nil {
		return ref, "", false, ErrAccountLoginRequired
	}
	if !src.allowsRole("title") {
		return ref, "", false, ErrModelPolicy
	}
	if on, _ := src.Role("title"); on && !src.negotiated {
		return config.ModelRef{ProviderID: src.id, Model: "title"}, "title", true, nil
	}
	return config.ModelRef{ProviderID: src.id, Model: src.titleModelName()}, "title", src.negotiated, nil
}

// ConversationTitleModel uses the title role on the conversation's account source.
func (p *Pool) ConversationTitleModel(sourceID, model string) (config.ModelRef, string, bool, error) {
	follow := p.localExecution() && model != "" && p.cfg.ModelsSnapshot().Bindings[config.ProductModeLocal]["title"].FollowConversation
	if !strings.HasPrefix(sourceID, config.AccountSourcePrefix) {
		if follow && sourceID != "" {
			return config.ModelRef{ProviderID: sourceID, Model: model}, "title", false, nil
		}
		return p.AutomaticTitleModel()
	}
	src := p.accountForExecution(sourceID)
	ref, _ := p.ConversationRoleSelection("title", sourceID, sourceID, model)
	if src == nil || ref.Model == "" {
		return config.ModelRef{}, "", false, ErrModelPolicy
	}
	if follow && !src.managed && (!src.negotiated || src.capabilities.Capabilities["title"].Configurable) && ref.Model == model {
		return ref, "title", false, nil
	}
	if src.negotiated || ref.Model == "title" {
		return ref, "title", true, nil
	}
	return ref, "conversation", false, nil
}

func (s *AccountSource) titleModelName() string {
	if name := s.defaults["title"]; name != "" {
		return name
	}
	return s.provider("").Model
}
