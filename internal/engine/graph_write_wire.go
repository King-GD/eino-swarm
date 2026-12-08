package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

var graphWriteCollections = [...]string{"subjects", "links", "link_edits", "todos"}

// decodeGraphWriteArgs recovers a provider's stringified array or object tail
// before the ordinary strict decoder. The recovered fields still go through
// the same batch, version and evidence checks as a native JSON object.
func decodeGraphWriteArgs(args string, batch *graph.Batch) (bool, error) {
	if strings.TrimSpace(args) == "" {
		return false, decodeGraphArgs(args, batch)
	}
	fields, err := graphWireObject(strings.NewReader(args), true)
	if err != nil {
		return false, err
	}
	normalized, err := restoreGraphWireCollections(fields)
	if err != nil {
		return false, err
	}
	for _, field := range [...]string{"links", "subjects", "todos"} {
		changed, err := restoreGraphWireItems(fields, field)
		if err != nil {
			return false, err
		}
		normalized = normalized || changed
	}
	if err := verifyGraphWirePassageRefs(fields); err != nil {
		return false, err
	}
	if !normalized {
		return false, decodeGraphArgs(args, batch)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return true, decodeGraphArgs(string(raw), batch)
}

// The store treats a zero ref in a Go citation as absent. On the wire, an
// explicitly supplied ref must agree with the selector, even when it is zero
// or null. Inspect the field before decoding to the store representation.
func verifyGraphWirePassageRefs(fields map[string]json.RawMessage) error {
	for _, field := range graphWriteCollections {
		var items []struct {
			Citations []json.RawMessage `json:"citations"`
		}
		if json.Unmarshal(fields[field], &items) != nil {
			continue // The typed decoder reports invalid collection shapes.
		}
		for _, item := range items {
			for _, raw := range item.Citations {
				citation, err := graphWireObject(bytes.NewReader(raw), true)
				if err != nil {
					return err
				}
				var passage string
				if json.Unmarshal(citation["passage"], &passage) != nil {
					continue
				}
				ref, _, err := graph.ToolPassageReference(passage)
				if err != nil {
					return err
				}
				if rawRef, supplied := citation["source_ref"]; ref > 0 && supplied {
					var declared int64
					if json.Unmarshal(rawRef, &declared) != nil || declared != ref {
						return invalidGraphWire("the passage and source_ref identify different results")
					}
				}
			}
		}
	}
	return nil
}

// graphWireObject detects ownership collisions before merging any fields. Go's
// typed JSON decoder also matches field names case-insensitively, so spelling
// variants must not survive as competing definitions of the same field.
func graphWireObject(reader io.Reader, foldKeys bool) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(reader)
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, invalidGraphWire("expected one JSON object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, invalidGraphWire("invalid JSON object field")
		}
		name := key.(string)
		if foldKeys {
			name = strings.ToLower(name)
		}
		if _, exists := fields[name]; exists {
			return nil, invalidGraphWire("duplicate JSON object field")
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, invalidGraphWire("invalid JSON object value")
		}
		fields[name] = raw
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') || decoder.Decode(new(any)) != io.EOF {
		return nil, invalidGraphWire("expected one complete JSON object")
	}
	return fields, nil
}

func invalidGraphWire(reason string) error {
	return fmt.Errorf("%w: invalid tool arguments: %s", graph.ErrInvalid, reason)
}

func isGraphWriteCollection(name string) bool {
	for _, field := range graphWriteCollections {
		if field == name {
			return true
		}
	}
	return false
}

func restoreGraphWireCollections(fields map[string]json.RawMessage) (bool, error) {
	changed := false
	for _, field := range graphWriteCollections {
		raw := fields[field]
		if len(raw) == 0 || raw[0] != '"' {
			continue
		}
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return false, invalidGraphWire("invalid encoded graph array")
		}
		encoded = strings.TrimSpace(encoded)
		if !strings.HasPrefix(encoded, "[") {
			return false, invalidGraphWire(field + " must be a JSON array")
		}
		if json.Valid([]byte(encoded)) {
			fields[field] = json.RawMessage(encoded)
			changed = true
			continue
		}
		// Some providers wrap the rest of the object in the current argument
		// string. Restore the missing key and opening brace. Every following
		// array must be complete and belong exclusively to this tail.
		tail, err := graphWireObject(strings.NewReader(`{"`+field+`":`+encoded), true)
		if err != nil {
			return false, invalidGraphWire(field + " must be a complete JSON array")
		}
		for name, contents := range tail {
			_, exists := fields[name]
			if !isGraphWriteCollection(name) || (exists && name != field) || contents[0] != '[' {
				return false, invalidGraphWire("encoded graph arrays have conflicting or unexpected fields")
			}
			fields[name] = contents
		}
		changed = true
	}
	return changed, nil
}

func graphSubjectWireAliases(item map[string]json.RawMessage) map[string]string {
	var kind string
	if json.Unmarshal(item["kind"], &kind) != nil {
		return nil
	}
	definition := graph.MustDefault().Kind(kind)
	if definition == nil {
		return nil
	}
	aliases := make(map[string]string)
	for _, field := range [...]string{"name", "title"} {
		if _, ok := item[field]; ok && definition.Attr(field) != nil {
			aliases[field] = field
		}
	}
	return aliases
}

func restoreGraphWireItems(fields map[string]json.RawMessage, collection string) (bool, error) {
	raw := fields[collection]
	if len(raw) == 0 || raw[0] != '[' {
		return false, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return false, invalidGraphWire(collection + " must be a JSON array of objects")
	}
	changed := false
	for i, raw := range items {
		item, err := graphWireObject(bytes.NewReader(raw), true)
		if err != nil {
			return false, err
		}
		repaired, err := repairGraphWireItem(item, collection)
		if err != nil {
			return false, err
		}
		if repaired {
			items[i], _ = json.Marshal(item)
			changed = true
		}
	}
	if changed {
		fields[collection], _ = json.Marshal(items)
	}
	return changed, nil
}

func repairGraphWireItem(item map[string]json.RawMessage, collection string) (bool, error) {
	var aliases map[string]string
	switch collection {
	case "todos":
		if _, ok := item["description"]; !ok {
			return false, nil
		}
		return true, moveGraphWireField(item, item, "description", "result", "result")
	case "links":
		if _, ok := item["description"]; ok {
			aliases = map[string]string{"description": "detail"}
		}
	case "subjects":
		aliases = graphSubjectWireAliases(item)
	}
	if len(aliases) == 0 {
		return false, nil
	}
	attrs := make(map[string]json.RawMessage)
	if raw, ok := item["attrs"]; ok && !bytes.Equal(raw, []byte("null")) {
		var err error
		attrs, err = graphWireObject(bytes.NewReader(raw), false)
		if err != nil {
			return false, err
		}
	}
	for misplaced, attr := range aliases {
		if err := moveGraphWireField(item, attrs, misplaced, attr, "attrs."+attr); err != nil {
			return false, err
		}
	}
	item["attrs"], _ = json.Marshal(attrs)
	return true, nil
}

func moveGraphWireField(item, target map[string]json.RawMessage, misplaced, canonical, path string) error {
	raw := item[misplaced]
	var value string
	if raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		return invalidGraphWire(misplaced + " must be text")
	}
	if current, exists := target[canonical]; exists {
		var text string
		if current[0] != '"' || json.Unmarshal(current, &text) != nil || text != value {
			return invalidGraphWire(misplaced + " conflicts with " + path)
		}
	}
	target[canonical] = raw
	delete(item, misplaced)
	return nil
}
