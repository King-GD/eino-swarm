package provider

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrDecisionModelUnavailable = errors.New("provider: no authorized Gateway decision model")
	ErrInvalidDecisionResponse  = errors.New("provider: invalid decision predicate response")
)

// DecidePredicate uses the authorized Gateway source serving the conversation.
// A personal provider in LOCAL mode keeps its own route.
func (p *Pool) DecidePredicate(ctx context.Context, providerID, input, name, instructions string, rec Recorder) (float64, error) {
	scores, err := p.decidePredicates(ctx, providerID, input, []DecisionPredicate{{Name: name, Instructions: instructions}}, true, rec)
	return scores[name], err
}

type DecisionPredicate struct {
	Name         string
	Instructions string
}

// DecidePredicates scores several named predicates over one shared input with
// a single request to the conversation's authorized decision route.
func (p *Pool) DecidePredicates(ctx context.Context, providerID, input string, predicates []DecisionPredicate, rec Recorder) (map[string]float64, error) {
	return p.decidePredicates(ctx, providerID, input, predicates, false, rec)
}

func (p *Pool) decidePredicates(ctx context.Context, providerID, input string, predicates []DecisionPredicate, useOfficialSource bool, rec Recorder) (scores map[string]float64, err error) {
	questions := make([]decisionQuestion, 0, len(predicates))
	expected := make(map[string]struct{}, len(predicates))
	for _, predicate := range predicates {
		if _, duplicate := expected[predicate.Name]; predicate.Name == "" || duplicate {
			return nil, errors.New("provider: decision predicates require unique nonempty names")
		}
		expected[predicate.Name] = struct{}{}
		questions = append(questions, decisionQuestion{Type: "predicate", Name: predicate.Name, Instructions: predicate.Instructions})
	}
	if len(questions) == 0 {
		return nil, errors.New("provider: at least one decision predicate is required")
	}
	release, err := p.BeginModelUse()
	if err != nil {
		return nil, err
	}
	defer release()
	source := p.accountForExecution(providerID)
	if useOfficialSource {
		if active := p.activeAccount(); active != nil {
			source = active
		}
	}
	modelName := decisionModelName(source)
	if modelName == "" {
		return nil, ErrDecisionModelUnavailable
	}
	prov := source.provider("")
	started := time.Now()
	var raw []byte
	if rec != nil {
		defer func() {
			rec(CallRecord{ProviderID: prov.ID, Model: modelName, InputMsgs: 1, InputChars: len(input),
				OutputChars: len(raw), Duration: time.Since(started), Err: err})
		}()
	}
	raw, err = requestDecision(ctx, prov, decisionRequest{
		Model: modelName, Input: input,
		Questions: questions,
	})
	if err != nil {
		return nil, err
	}
	return parseDecisionPredicates(raw, expected)
}

func decisionModelName(source *AccountSource) string {
	const role = "decisions"
	if source == nil || source.unavailable || !source.allowsRole(role) {
		return ""
	}
	enabled, configured := source.Role(role)
	if configured && !enabled {
		return ""
	}
	if name := source.defaults[role]; name != "" {
		return name
	}
	if enabled {
		return role
	}
	for _, name := range source.names {
		if source.types[name] == role {
			return name
		}
	}
	return ""
}

func parseDecisionPredicates(raw []byte, expected map[string]struct{}) (map[string]float64, error) {
	var response struct {
		Answers []struct {
			Name        string   `json:"name"`
			Probability *float64 `json:"probability"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || len(response.Answers) != len(expected) {
		return nil, ErrInvalidDecisionResponse
	}
	scores := make(map[string]float64, len(expected))
	for _, answer := range response.Answers {
		_, known := expected[answer.Name]
		_, duplicate := scores[answer.Name]
		if !known || duplicate || answer.Probability == nil || *answer.Probability < 0 || *answer.Probability > 1 {
			return nil, ErrInvalidDecisionResponse
		}
		scores[answer.Name] = *answer.Probability
	}
	return scores, nil
}
