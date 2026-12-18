package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

const decisionsPath = "/decisions"

type decisionHTTPError int

func (status decisionHTTPError) Error() string {
	return fmt.Sprintf("provider: decisions failed (%d %s)", status, http.StatusText(int(status)))
}

type decisionQuestion struct {
	Type         string `json:"type"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
}

type decisionRequest struct {
	Model     string             `json:"model"`
	Input     string             `json:"input"`
	Questions []decisionQuestion `json:"questions"`
}

// Decide calls the account decisions role. The question is fixed; the caller
// supplies only the conversation text.
func (p *Pool) Decide(ctx context.Context, providerID, modelName, input string) (string, error) {
	release, err := p.BeginModelUse()
	if err != nil {
		return "", err
	}
	defer release()
	if err := p.validateModelSelection(providerID, modelName); err != nil {
		return "", err
	}
	prov, err := p.Resolve(providerID)
	if err != nil {
		return "", err
	}
	raw, err := requestDecision(ctx, prov, decisionRequest{
		Model: strings.TrimSpace(modelName),
		Input: input,
		Questions: []decisionQuestion{{
			Type: "predicate", Name: "proceed",
			Instructions: "Should the assistant proceed with the request as stated?",
		}},
	})
	if err != nil {
		return "", err
	}
	return formatDecision(raw)
}

func requestDecision(ctx context.Context, prov config.Provider, decision decisionRequest) ([]byte, error) {
	body, err := json.Marshal(decision)
	if err != nil {
		return nil, fmt.Errorf("provider: encode decisions: %w", err)
	}
	base := strings.TrimRight(strings.TrimSpace(prov.BaseURL), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+decisionsPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("provider: decisions: %w", err)
	}
	if key := strings.TrimSpace(prov.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: prov.Timeout(), CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("provider: decisions: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, decisionHTTPError(resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("provider: decisions: %w", err)
	}
	return raw, nil
}

func formatDecision(raw []byte) (string, error) {
	var parsed struct {
		Answers []struct {
			Name        string  `json:"name"`
			Probability float64 `json:"probability"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Answers) == 0 {
		return "", fmt.Errorf("provider: decisions returned no answer")
	}
	answer := parsed.Answers[0]
	name := strings.TrimSpace(answer.Name)
	if name == "" {
		name = "proceed"
	}
	return fmt.Sprintf("%s %.2f", name, answer.Probability), nil
}
