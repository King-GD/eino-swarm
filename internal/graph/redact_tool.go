package graph

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
)

const omittedToolPayload = `{"omitted":"unreadable graph payload"}`

// RedactToolText removes credentials and quoted evidence from diagnostic copies
// of graph tool calls and results. Attribute names and source references remain.
func RedactToolText(text string) string {
	name, body, wrapped := splitCall(text)
	if wrapped && !graphToolName(name) {
		return text
	}
	next, ok := redactJSON(body)
	if !ok {
		next = omittedToolPayload
	}
	if wrapped {
		return name + "(" + next + ")"
	}
	return next
}

func graphToolName(name string) bool {
	switch name {
	case "update_graph", "read_graph", "read_work", "record_work":
		return true
	}
	return false
}

func splitCall(text string) (name, body string, wrapped bool) {
	open := strings.IndexByte(text, '(')
	if open <= 0 {
		return "", text, false
	}
	name = text[:open]
	if strings.Contains(name, " ") || strings.Contains(name, "{") {
		return "", text, false
	}
	return name, strings.TrimSuffix(text[open+1:], ")"), true
}

func redactJSON(text string) (string, bool) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil || decoder.Decode(new(any)) != io.EOF {
		return text, false
	}
	changed := redactValue(value)
	if !changed {
		return text, true
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return text, false
	}
	return strings.TrimRight(buf.String(), "\n"), true
}

func redactValue(value any) bool {
	changed := false
	switch node := value.(type) {
	case map[string]any:
		changed = redactCitationText(node)
		if role, _ := node["role"].(string); role == "tool" {
			name, _ := node["tool_name"].(string)
			extra, _ := node["extra"].(map[string]any)
			marked, _ := extra["zwai_work_record_payload"].(bool)
			if content, ok := node["content"].(string); ok && (graphToolName(name) || marked) {
				next := RedactToolText(content)
				node["content"], changed = next, changed || next != content
			}
		}
		if name, _ := node["name"].(string); graphToolName(name) {
			if args, ok := node["arguments"].(string); ok {
				next := RedactToolText(args)
				node["arguments"], changed = next, changed || next != args
			}
		}
		if fn, ok := node["function"].(map[string]any); ok {
			name, _ := fn["name"].(string)
			if args, ok := fn["arguments"].(string); ok && graphToolName(name) {
				if next := RedactToolText(args); next != args {
					fn["arguments"] = next
					changed = true
				}
			}
		}
		kind, kindSet := node["kind"].(string)
		_, hasID := node["id"].(string)
		if kindSet || hasID {
			if attrs, ok := node["attrs"].(map[string]any); ok {
				redacted, secrets := MustDefault().PublicAttrs(kind, attrs)
				if len(secrets) > 0 {
					node["attrs"] = redacted
					node["credentials"] = secretNames(node["credentials"], secrets)
					changed = true
				}
			}
		}
		for key, child := range node {
			if key == "function" || key == "attrs" || key == "credentials" {
				continue
			}
			switch strings.ToLower(key) {
			case "subjects", "links", "link_edits", "todos":
				const marker = "[encoded graph array omitted]"
				if payload, encoded := child.(string); encoded && payload != marker {
					// An opaque array can carry the rest of the batch, including
					// evidence text and credentials.
					node[key], changed = marker, true
					continue
				}
			}
			if redactValue(child) {
				changed = true
			}
		}
	case []any:
		for _, child := range node {
			if redactValue(child) {
				changed = true
			}
		}
	}
	return changed
}

// A standalone passage can carry its source ref in the ID. The optional
// exact quote still belongs only in the model request, even on refusal.
func redactCitationText(node map[string]any) bool {
	citation := false
	for key := range node {
		if strings.EqualFold(key, "source_ref") || strings.EqualFold(key, "passage") {
			citation = true
			break
		}
	}
	if !citation {
		return false
	}

	changed := false
	for key, value := range node {
		switch strings.ToLower(key) {
		case "quote":
			delete(node, key)
			changed = true
		case "passages":
			passages, _ := value.([]any)
			for _, item := range passages {
				passage, _ := item.(map[string]any)
				if _, hasText := passage["text"]; hasText {
					delete(passage, "text")
					changed = true
				}
			}
		}
	}
	return changed
}

// PublicAttrs also removes credentials from raw address input. A by-ID edit
// can omit kind, so diagnostic copies use the catalog's sensitive fields in
// that case, without requiring the storage lookup to have succeeded.
func (c *Catalog) PublicAttrs(kind string, attrs map[string]any) (map[string]any, []string) {
	kinds := c.Kinds
	if k := c.Kind(kind); k != nil {
		kinds = []Kind{*k}
	}
	redacted := make(map[string]any, len(attrs))
	for name, value := range attrs {
		redacted[name] = value
	}
	var names []string
	if kind == "url" {
		// A regular URL can be submitted for a GitHub repo address. Scrub
		// the original request even when classification or validation fails.
		if value, found := publicAddressValue(attrs["url"]); found {
			redacted["url"] = value
			names = append(names, "credential")
		}
		if _, found := attrs["credential"]; found {
			delete(redacted, "credential")
			names = append(names, "credential")
		}
	}
	for _, k := range kinds {
		for _, attr := range k.Attrs {
			value, present := redacted[attr.Name]
			if !present {
				continue
			}
			if attr.Secret {
				delete(redacted, attr.Name)
				names = append(names, attr.Name)
			}
			if attr.StripUserinfoTo != "" {
				if cleaned, found := publicAddressValue(value); found {
					redacted[attr.Name] = cleaned
					names = append(names, attr.StripUserinfoTo)
				}
			}
		}
	}
	slices.Sort(names)
	return redacted, slices.Compact(names)
}

func publicAddressValue(value any) (any, bool) {
	if address, ok := value.(string); ok {
		return publicAddress(address)
	}
	addresses, err := toStrings(value)
	if err != nil {
		return value, false
	}
	var out []string
	for i, address := range addresses {
		if cleaned, found := publicAddress(address); found {
			if out == nil {
				out = slices.Clone(addresses)
			}
			out[i] = cleaned
		}
	}
	if len(out) == 1 {
		return out[0], true
	}
	return out, out != nil
}

func publicAddress(address string) (string, bool) {
	if cleaned, credential := stripUserinfo(address); credential != "" {
		return cleaned, true
	}
	// A rejected escape in the authority can prevent URL parsing before
	// userinfo is reached. It still cannot be part of the public address.
	scheme, rest, ok := strings.Cut(address, "://")
	if !ok {
		return address, false
	}
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		return scheme + "://" + rest[at+1:], true
	}
	return address, false
}

func secretNames(current any, secrets []string) []any {
	have := map[string]bool{}
	var out []any
	if list, ok := current.([]any); ok {
		for _, item := range list {
			name, ok := item.(string)
			if ok && !have[name] {
				have[name] = true
				out = append(out, name)
			}
		}
	}
	for _, name := range secrets {
		if !have[name] {
			out = append(out, name)
		}
	}
	return out
}
