package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/eino-contrib/jsonschema"
	openai "github.com/meguminnnnnnnnn/go-openai"
)

type responseJSONSchemaKey struct{}

type responseJSONSchemaFormat struct {
	Type   string          `json:"type"`
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Strict bool            `json:"strict"`
}

type responseJSONSchemaOption struct {
	format responseJSONSchemaFormat
	err    error
}

// WithResponseJSONSchema opts the scoped Responses request into the named
// format. It snapshots the schema and leaves validation of returned JSON to
// the caller. The context can be reused safely after the schema is modified.
func WithResponseJSONSchema(ctx context.Context, name string, spec *jsonschema.Schema) context.Context {
	option := &responseJSONSchemaOption{}
	name = strings.TrimSpace(name)
	if name == "" || spec == nil {
		option.err = errors.New("provider: Responses JSON schema requires a name and schema")
	} else {
		body, err := json.Marshal(spec)
		if err != nil {
			option.err = fmt.Errorf("provider: encode Responses JSON schema: %w", err)
		} else if len(body) == 0 || body[0] != '{' {
			option.err = errors.New("provider: Responses JSON schema must be an object")
		} else {
			option.format = responseJSONSchemaFormat{Type: "json_schema", Name: name, Schema: body, Strict: false}
		}
	}
	return context.WithValue(ctx, responseJSONSchemaKey{}, option)
}

// WithoutResponseJSONSchema clears the scoped format while preserving the
// context's existing cancellation, deadline and other request options.
func WithoutResponseJSONSchema(ctx context.Context) context.Context {
	return context.WithValue(ctx, responseJSONSchemaKey{}, (*responseJSONSchemaOption)(nil))
}

func responseJSONSchemaFrom(ctx context.Context) *responseJSONSchemaOption {
	option, _ := ctx.Value(responseJSONSchemaKey{}).(*responseJSONSchemaOption)
	return option
}

// ResponseJSONSchemaRefusedError marks an explicit model refusal to produce the
// requested structured response. Refusal text is excluded from the error.
type ResponseJSONSchemaRefusedError struct{}

func (*ResponseJSONSchemaRefusedError) Error() string {
	return "provider: model refused the structured Responses request"
}

// ResponseJSONSchemaUnsupported reports an explicit Responses format
// capability rejection. A malformed schema, generic request failure or
// provider error after request admission cannot license a fallback.
func ResponseJSONSchemaUnsupported(err error) bool {
	var api *openai.APIError
	if !errors.As(err, &api) || api == nil ||
		(api.HTTPStatusCode != http.StatusBadRequest && api.HTTPStatusCode != http.StatusUnprocessableEntity) {
		return false
	}
	param := ""
	if api.Param != nil {
		param = strings.ToLower(strings.TrimSpace(*api.Param))
	}
	switch param {
	case "", "text.format", "text.format.type", "response_format", "response_format.type":
	default:
		return false
	}
	code, _ := api.Code.(string)
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "unsupported_response_format", "unsupported_json_schema", "response_format_not_supported", "json_schema_not_supported":
		return true
	case "unsupported_value", "unsupported_parameter", "unknown_parameter":
		if param != "" {
			return true
		}
	}
	message := strings.ToLower(strings.TrimSpace(api.Message))
	message = strings.NewReplacer("\"", "", "'", "", "`", "").Replace(message)
	switch strings.TrimSuffix(message, ".") {
	case "text format json_schema is not supported by compatibility mode",
		"response format json_schema is not supported",
		"response format json_schema is not supported by this model",
		"response format json_schema is not supported with this model",
		"json_schema is not supported by this model",
		"invalid parameter: response_format of type json_schema is not supported with this model",
		"unsupported value: text.format does not support json_schema with this model",
		"unsupported response format: json_schema":
		return true
	default:
		return false
	}
}
