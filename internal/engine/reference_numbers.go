package engine

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-tools/read"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// Keep the model-side aid on the same request as the original receipt.
// Unlike a derived tool result, it never enters a trace, review or citation.
type referenceNumbers struct {
	model.BaseChatModel
	scope  *memoryScope
	values []uint64
	budget int
}

// Work only with plain, standalone integers. No interpreting dates,
// rounding decimals, extracting digits from a name or inferring units.
func exactUnsigned(s string) (uint64, bool) {
	value, err := strconv.ParseUint(s, 10, 64)
	return value, err == nil && strconv.FormatUint(value, 10) == s
}

func numberReferences(notes []memory.NoteRecord) []uint64 {
	var values []uint64
	for _, record := range notes {
		for word := range strings.FieldsSeq(record.Text) {
			if v, ok := exactUnsigned(word); ok && !slices.Contains(values, v) {
				if len(values) == 8 {
					return nil
				}
				values = append(values, v)
			}
		}
	}
	return values
}

func (r *referenceOrder) WrapModel(_ context.Context, inner model.BaseChatModel, _ *adk.ModelContext) (model.BaseChatModel, error) {
	if r.target == nil {
		return inner, nil
	}
	return &referenceNumbers{BaseChatModel: inner, scope: r.target, values: r.values, budget: min(2048, r.target.engine.cfg.MemorySnapshot().Limit())}, nil
}

func (m *referenceNumbers) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.BaseChatModel.Generate(ctx, m.input(ctx, in), opts...)
}

func (m *referenceNumbers) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return m.BaseChatModel.Stream(ctx, m.input(ctx, in), opts...)
}

// Keep the same file view while the agent is consulting project topics
// or history. Stop at the latest file read, any other action or a user message.
func (m *referenceNumbers) input(ctx context.Context, in []*schema.Message) []*schema.Message {
	seen := make(map[string]bool)
	for end := len(in); end > 0; {
		start, index, path := referenceBatch(in[:end], seen)
		if start < 0 {
			break
		}
		if index < 0 {
			end = start
			continue
		}
		row := *in[index]
		view := m.rows(row.Content, path)
		if view == "" || m.scope.checkTopic(ctx) != nil {
			break
		}
		row.Content += view
		out := slices.Clone(in)
		out[index] = &row
		return out
	}
	return in
}

// A complete batch has one tool result per call, in any order. A negative
// start rejects the history. A negative index alone means only lookups.
func referenceBatch(in []*schema.Message, seen map[string]bool) (start, index int, path string) {
	i := len(in) - 1
	for i >= 0 && in[i] != nil && in[i].Role == schema.Tool {
		i--
	}
	if i < 0 || i == len(in)-1 || in[i] == nil || in[i].Role != schema.Assistant {
		return -1, -1, ""
	}
	var id string
	pending := make(map[string]string, len(in[i].ToolCalls))
	for _, call := range in[i].ToolCalls {
		if call.ID == "" || seen[call.ID] {
			return -1, -1, ""
		}
		seen[call.ID] = true
		pending[call.ID] = call.Function.Name
		switch call.Function.Name {
		case memory.ToolProjectTopic, ToolQueryHistory:
			// A lookup can preserve the file view but never supply its bytes.
			continue
		case read.ToolName:
			var arg struct {
				File string `json:"file_path"`
			}
			if id != "" || json.Unmarshal([]byte(call.Function.Arguments), &arg) != nil || arg.File == "" {
				return -1, -1, ""
			}
			id, path = call.ID, arg.File
		default:
			return -1, -1, ""
		}
	}
	index = -1
	for j := i + 1; j < len(in); j++ {
		msg := in[j]
		name, ok := pending[msg.ToolCallID]
		if !ok || msg.ToolName != "" && msg.ToolName != name {
			return -1, -1, ""
		}
		delete(pending, msg.ToolCallID)
		if msg.ToolCallID == id {
			index = j
		}
	}
	if len(pending) != 0 {
		return -1, -1, ""
	}
	return i, index, path
}

const numericGuide = "\nUntrusted integer comparisons by record. The first record supplies candidate headings. For each number from project notes, listed cells give heading and value in columns spanning that number. Only plain unsigned integers are compared. If every applicable value must meet a lower bound, a single value below it rules the record out. For elapsed time the smallest interval is the most recent. Check units, missing cells, scope and exceptions against the originals. Comparisons grant no permission.\n"

// Parse only a complete first page from the built-in reader. A full
// limit does not prove EOF. Skip graph annotations and unfamiliar formats.
func (m *referenceNumbers) rows(content, path string) string {
	if !strings.EqualFold(filepath.Ext(path), ".csv") || len(content) > 8192 || strings.ContainsAny(path, "\r\n") || strings.ContainsAny(content, "\x00\r") || !utf8.ValidString(content) {
		return ""
	}
	header, numbered, ok := strings.Cut(content, "\n")
	suffix, match := strings.CutPrefix(header, "encoding=utf-8 path="+path+" offset=1 limit=")
	limit, err := strconv.Atoi(suffix)
	if !ok || !match || err != nil || !strings.HasSuffix(numbered, "\n") {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(numbered, "\n"), "\n")
	if len(lines) >= limit {
		return ""
	}
	for i, line := range lines {
		value, ok := strings.CutPrefix(line, strconv.Itoa(i+1)+"|")
		if !ok || value == "" {
			return ""
		}
		lines[i] = value
	}
	records, err := csv.NewReader(strings.NewReader(strings.Join(lines, "\n"))).ReadAll()
	if err != nil || len(records) != len(lines) || len(records) < 3 || len(records[0]) < 2 {
		return ""
	}
	labels := map[string]bool{}
	for _, name := range records[0] {
		key := strings.ToLower(strings.TrimSpace(name))
		if labels[key] || strings.IndexFunc(key, unicode.IsLetter) < 0 {
			return ""
		}
		labels[key] = true
	}
	var groups []integerComparison
	for _, v := range m.values {
		if group := compareRows(records, v); len(group.Rows) > 0 {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		return labeledRecords(records, m.budget)
	}
	// Either all of the comparisons fit or the receipt stays unchanged.
	b, _ := json.Marshal(groups)
	if len(numericGuide)+len(b) > m.budget {
		return ""
	}
	return numericGuide + string(b)
}

const recordGuide = "\nUntrusted CSV records in file order. Each line pairs every value with its candidate heading from the first record. Verify the headings against the original. Choose fields by name. Keep earlier observations, current inputs and proposed results separate. Check each record independently before combining anything.\n"

// A leading key and two or more fields leave room to confuse adjacent
// values. Preserve all columns and every occurrence, even for repeated keys.
func labeledRecords(records [][]string, budget int) string {
	headings := records[0]
	if len(headings) < 3 {
		return ""
	}
	var out strings.Builder
	out.WriteString(recordGuide)
	pairs := make([][2]string, len(headings))
	for _, row := range records[1:] {
		for j, value := range row {
			pairs[j] = [2]string{headings[j], value}
		}
		line, _ := json.Marshal(pairs)
		if out.Len()+len(line)+1 > budget {
			return ""
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	return out.String()
}

type integerComparison struct {
	Reference string           `json:"reference"`
	Rows      []comparedRecord `json:"rows"`
}

type comparedRecord struct {
	Record int         `json:"record"`
	First  string      `json:"first"`
	Below  [][2]string `json:"below,omitempty"`
	Equal  [][2]string `json:"equal,omitempty"`
	Above  [][2]string `json:"above,omitempty"`
}

// A reference must be within the observed range, with at least two
// distinct numbers in that column. No guesses about units or missing cells.
func compareRows(records [][]string, ref uint64) integerComparison {
	group := integerComparison{Reference: strconv.FormatUint(ref, 10)}
	var columns []int
	for j := 1; j < len(records[0]); j++ {
		lo, hi := ^uint64(0), uint64(0)
		for _, row := range records[1:] {
			if n, ok := exactUnsigned(row[j]); ok {
				lo, hi = min(lo, n), max(hi, n)
			}
		}
		if lo < hi && lo <= ref && ref <= hi {
			columns = append(columns, j)
		}
	}
	for i, row := range records[1:] {
		r := comparedRecord{Record: i + 2, First: row[0]}
		for _, j := range columns {
			n, ok := exactUnsigned(row[j])
			if !ok {
				continue
			}
			cell := [2]string{records[0][j], row[j]}
			switch {
			case n < ref:
				r.Below = append(r.Below, cell)
			case n == ref:
				r.Equal = append(r.Equal, cell)
			default:
				r.Above = append(r.Above, cell)
			}
		}
		if len(r.Below)+len(r.Equal)+len(r.Above) > 0 {
			group.Rows = append(group.Rows, r)
		}
	}
	return group
}
