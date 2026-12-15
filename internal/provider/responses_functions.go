package provider

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/cloudwego/eino/schema"
)

var errResponsesIdentity = errors.New("provider: responses function identity changed")

type responsesFunction struct {
	schema.ToolCall
	itemID string
	done   bool
}

// Argument events can omit identity fields. A supplied field must agree
// with the live slot, including on argument completion.
func (c *responsesFunction) bindIdentity(itemID, callID, name string) bool {
	if c.itemID == "" {
		c.itemID = itemID
	}
	return (itemID == "" || c.itemID == itemID) &&
		(callID == "" || c.ID == callID) && (name == "" || c.Function.Name == name)
}

func (c *responsesFunction) suffix(full string) (string, error) {
	if c.done && full != c.Function.Arguments {
		return "", errResponsesDisagreement
	}
	return responsesRemaining(c.Function.Arguments, full)
}

// A done item contains full arguments. Emit only the suffix that hasn't
// reached the preview yet, and never reopen a completed argument buffer.
func (s *responsesStreamState) function(index int, item responsesItem, done bool) error {
	if index < 0 || strings.TrimSpace(item.CallID) == "" || strings.TrimSpace(item.Name) == "" {
		return errResponsesIdentity
	}
	if c := s.calls[index]; c != nil {
		if !c.bindIdentity(item.ID, item.CallID, item.Name) {
			return errResponsesIdentity
		}
		rest, err := c.suffix(item.Arguments)
		if err != nil {
			return err
		}
		c.done = c.done || done
		if rest == "" {
			return nil
		}
		c.Function.Arguments = item.Arguments
		return s.emit(&schema.Message{ToolCalls: []schema.ToolCall{{Index: &index, Function: schema.FunctionCall{Arguments: rest}}}})
	}
	call := schema.ToolCall{Index: &index, ID: item.CallID, Type: "function", Function: schema.FunctionCall{Name: item.Name, Arguments: item.Arguments}}
	s.calls[index] = &responsesFunction{ToolCall: call, itemID: item.ID, done: done}
	return s.emit(&schema.Message{ToolCalls: []schema.ToolCall{call}})
}

// Some providers assign fresh IDs while serializing response.completed.
// The preview already owns its local ID. Only an independently finished,
// byte-identical call in the same output slot can bind a new wire ID.
// Validate the whole batch before publishing any terminal-only calls.
func (s *responsesStreamState) finishFunctions(items []responsesItem, out *schema.Message) error {
	callSlots, itemSlots := map[string]int{}, map[string]int{}
	claim := func(slots map[string]int, id string, i int) bool {
		if id == "" {
			return true
		}
		if owner, ok := slots[id]; ok && owner != i {
			return false
		}
		slots[id] = i
		return true
	}
	for index, c := range s.calls {
		if index >= len(items) || items[index].Type != "function_call" ||
			!claim(callSlots, c.ID, index) || !claim(itemSlots, c.itemID, index) {
			return errResponsesIdentity
		}
	}
	var aliases map[string]any
	out.ToolCalls = nil
	for index, item := range items {
		if item.Type != "function_call" {
			continue
		}
		if strings.TrimSpace(item.CallID) == "" || strings.TrimSpace(item.Name) == "" ||
			!claim(callSlots, item.CallID, index) || !claim(itemSlots, item.ID, index) {
			return errResponsesIdentity
		}
		c := s.calls[index]
		if c == nil {
			out.ToolCalls = append(out.ToolCalls, schema.ToolCall{Index: &index, ID: item.CallID, Type: "function", Function: schema.FunctionCall{Name: item.Name, Arguments: item.Arguments}})
			continue
		}
		if c.Function.Name != item.Name {
			return errResponsesIdentity
		}
		rest, err := c.suffix(item.Arguments)
		if err != nil {
			return err
		}
		if c.ID != item.CallID {
			if !c.done || rest != "" || !json.Valid([]byte(item.Arguments)) {
				return errResponsesIdentity
			}
			if aliases == nil {
				aliases = make(map[string]any)
			}
			aliases[c.ID] = item.CallID
		}
		if rest != "" {
			out.ToolCalls = append(out.ToolCalls, schema.ToolCall{Index: &index, Function: schema.FunctionCall{Arguments: rest}})
		}
	}
	if len(aliases) > 0 {
		out.Extra[responsesCallIDsKey] = aliases
	}
	return nil
}
