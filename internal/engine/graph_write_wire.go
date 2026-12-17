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
	// Links may supply inline subjects. Every collection is checked for
	// conflicting citations after all items reach their final destination.
	for _, field := range [...]string{"links", "subjects", "link_edits", "todos"} {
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
		for i, item := range items {
			for j, raw := range item.Citations {
				if err := verifyGraphWireCitation(raw); err != nil {
					return fmt.Errorf("%s[%d].citations[%d]: %w", field, i, j, err)
				}
			}
		}
	}
	return nil
}

func verifyGraphWireCitation(raw json.RawMessage) error {
	citation, err := graphWireObject(bytes.NewReader(raw), true)
	if err != nil || citation["passage"] == nil {
		return err
	}
	var passage string
	// Some quote citations carry a null optional selector. The writer still
	// requires a unique quote and a valid source when there is no selector.
	if json.Unmarshal(citation["passage"], &passage) != nil {
		return invalidGraphWire("passage must be a single offered ID string. Use separate citations for multiple passages")
	}
	ref, _, err := graph.ToolPassageReference(passage)
	if err != nil {
		return err
	}
	if rawRef, supplied := citation["source_ref"]; ref > 0 && supplied {
		var declared int64
		if json.Unmarshal(rawRef, &declared) != nil || declared != ref {
			return invalidGraphWire("the passage and source_ref identify different results. Copy the supporting passage ID alone")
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
		// A list of complete members may omit the outer object delimiters.
		// Never supply a missing array, element or string delimiter.
		if strings.HasSuffix(encoded, "]") {
			encoded += "}"
		}
		tail, err := graphWireObject(strings.NewReader(`{"`+field+`":`+encoded), true)
		if err != nil {
			return false, invalidGraphWire(field + " must be a complete JSON array. Retry a smaller batch with separate array fields in one object. Use links: [] when there are no new links. Do not quote the arrays")
		}
		for name, contents := range tail {
			_, exists := fields[name]
			if !isGraphWriteCollection(name) || (exists && name != field) || contents[0] != '[' {
				return false, invalidGraphWire("encoded graph arrays have conflicting or unexpected fields. Send each collection once as an unquoted JSON array")
			}
			fields[name] = contents
		}
		changed = true
	}
	return changed, nil
}

type graphWireAlias struct{ field, attr string }

func graphSubjectWireAliases(item map[string]json.RawMessage) []graphWireAlias {
	var kind string
	if json.Unmarshal(item["kind"], &kind) != nil {
		return nil
	}
	definition := graph.MustDefault().Kind(kind)
	if definition == nil {
		return nil
	}
	var aliases []graphWireAlias
	for _, field := range [...]string{"name", "title"} {
		if _, ok := item[field]; ok && definition.Attr(field) != nil {
			aliases = append(aliases, graphWireAlias{field, field})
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
	var inline, todos []json.RawMessage
	kept := items[:0]
	for _, raw := range items {
		item, err := graphWireObject(bytes.NewReader(raw), true)
		if err != nil {
			return false, err
		}
		// A complete subject occasionally shares the array with an action.
		// A title, status or other additional field makes its role ambiguous.
		if collection == "todos" && item["kind"] != nil {
			if len(item) != 4 {
				return false, invalidGraphWire("put subjects with ref, kind, attrs and citations in subjects and actions in todos")
			}
			if _, err := newGraphSubjectRef(item); err != nil {
				return false, err
			}
			inline = append(inline, raw)
			changed = true
			continue
		}
		if collection == "links" || collection == "subjects" {
			move, err := misplacedGraphTodo(item)
			if err != nil {
				return false, err
			}
			if move {
				moved, _ := json.Marshal(item)
				todos = append(todos, moved)
				changed = true
				continue
			}
		}
		repaired, err := repairGraphWireItem(item, collection)
		if err != nil {
			return false, err
		}
		if collection == "links" {
			for _, end := range [...]string{"from", "to"} {
				value := item[end]
				if len(value) == 0 || value[0] != '{' {
					continue
				}
				subject, err := graphWireObject(bytes.NewReader(value), true)
				if err != nil {
					return false, err
				}
				ref, err := newGraphSubjectRef(subject)
				if err != nil {
					return false, err
				}
				if item["id"] != nil || item["version"] != nil {
					return false, invalidGraphWire("an existing relationship cannot define new endpoints")
				}
				inline = append(inline, value)
				item[end], repaired = ref, true
			}
		}
		if repaired {
			raw, _ = json.Marshal(item)
			changed = true
		}
		kept = append(kept, raw)
	}
	if changed {
		fields[collection], _ = json.Marshal(kept)
	}
	if len(inline) > 0 {
		if err := appendGraphWireItems(fields, "subjects", inline); err != nil {
			return false, err
		}
	}
	if len(todos) > 0 {
		return true, appendGraphWireItems(fields, "todos", todos)
	}
	return changed, nil
}

// A misplaced edit must already identify a saved to-do. Leave creation,
// relationship fields and mixed declarations out of this repair. The writer
// still checks the owner, current version and evidence for every change.
func misplacedGraphTodo(item map[string]json.RawMessage) (bool, error) {
	var id string
	if item["id"] == nil || json.Unmarshal(item["id"], &id) != nil || !strings.HasPrefix(id, "td_") {
		return false, nil
	}
	changed := false
	for key := range item {
		switch key {
		case "id", "version", "citations":
		case "status", "result", "title":
			var value string
			if json.Unmarshal(item[key], &value) != nil || strings.TrimSpace(value) == "" {
				return false, invalidGraphWire("a misplaced to-do edit must supply nonempty text for its changes")
			}
			changed = true
		case "attrs":
			attrs, err := graphWireObject(bytes.NewReader(item[key]), false)
			if err != nil || len(attrs) != 0 {
				return false, invalidGraphWire("a to-do edit cannot include subject or relationship attributes")
			}
			delete(item, key)
		default:
			return false, invalidGraphWire("put a to-do edit in todos with only to-do fields")
		}
	}
	var version int64
	var citations []json.RawMessage
	if !changed || json.Unmarshal(item["version"], &version) != nil || version <= 0 ||
		json.Unmarshal(item["citations"], &citations) != nil || len(citations) == 0 {
		return false, invalidGraphWire("a to-do edit needs its current version, changed fields and its own citations in todos")
	}
	return true, nil
}

// A new subject must never inherit another item's evidence or redefine an
// ID. Keep the raw declaration for citation and strict typed decoding checks.
func newGraphSubjectRef(item map[string]json.RawMessage) (json.RawMessage, error) {
	var ref, kind string
	var citations []json.RawMessage
	if item["id"] != nil || item["version"] != nil ||
		json.Unmarshal(item["ref"], &ref) != nil || strings.TrimSpace(ref) == "" || reservedGraphEndpoint(ref) ||
		json.Unmarshal(item["kind"], &kind) != nil || graph.MustDefault().Kind(kind) == nil ||
		json.Unmarshal(item["citations"], &citations) != nil || len(citations) == 0 {
		return nil, invalidGraphWire("use a subject ID or a local ref string in from and to. Declare each new subject with its own ref, kind, attrs and citations in subjects")
	}
	if attrs, err := graphWireObject(bytes.NewReader(item["attrs"]), false); err != nil || len(attrs) == 0 {
		return nil, invalidGraphWire("an inline subject requires its own attributes")
	}
	return item["ref"], nil
}

func appendGraphWireItems(fields map[string]json.RawMessage, collection string, extra []json.RawMessage) error {
	var items []json.RawMessage
	if raw := fields[collection]; raw != nil && (raw[0] != '[' || json.Unmarshal(raw, &items) != nil) {
		return invalidGraphWire(collection + " must be a JSON array")
	}
	items = append(items, extra...)
	seen := make(map[string]bool)
	for _, raw := range items {
		var item struct{ Ref, ID string }
		if json.Unmarshal(raw, &item) != nil {
			return invalidGraphWire(collection + " must contain objects with string identifiers")
		}
		key := item.Ref
		if collection == "todos" {
			key = item.ID
		}
		if key != "" && seen[key] {
			return invalidGraphWire(collection + " contains competing declarations for the same identifier")
		}
		seen[key] = true
	}
	fields[collection], _ = json.Marshal(items)
	return nil
}

func repairGraphWireItem(item map[string]json.RawMessage, collection string) (bool, error) {
	var aliases []graphWireAlias
	switch collection {
	case "todos":
		if _, ok := item["description"]; !ok {
			return false, nil
		}
		return true, moveGraphWireField(item, item, "description", "result", "result")
	case "links", "link_edits":
		for _, name := range [...]string{"description", "detail"} {
			if _, ok := item[name]; ok {
				aliases = append(aliases, graphWireAlias{name, "detail"})
			}
		}
	case "subjects":
		aliases = graphSubjectWireAliases(item)
	}
	// Duplicate attributes can make an inferred endpoint or detail depend
	// on the last value seen by encoding/json, even with no aliases.
	var attrs map[string]json.RawMessage
	if raw, ok := item["attrs"]; ok && !bytes.Equal(raw, []byte("null")) {
		var err error
		attrs, err = graphWireObject(bytes.NewReader(raw), false)
		if err != nil {
			return false, err
		}
	}
	if len(aliases) == 0 {
		return false, nil
	}
	if attrs == nil {
		attrs = make(map[string]json.RawMessage)
	}
	for _, alias := range aliases {
		if err := moveGraphWireField(item, attrs, alias.field, alias.attr, "attrs."+alias.attr); err != nil {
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
