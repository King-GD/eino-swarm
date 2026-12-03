package engine

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"unicode"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const graphSemanticPrimaryExcerpt = 1400

// The full text already sits beside these locators. A short preview helps
// select a passage without sending the same evidence twice.
type graphSemanticPassageChoice struct {
	ID      string `json:"passage"`
	Start   int    `json:"start"`
	Bytes   int    `json:"bytes"`
	Preview string `json:"preview"`
	text    string
}

type graphSemanticPassage struct {
	Seq      int64                        `json:"source_ref"`
	Kind     string                       `json:"kind"`
	Text     string                       `json:"text"`
	Tool     string                       `json:"tool,omitempty"`
	Failed   bool                         `json:"failed,omitempty"`
	FilePath string                       `json:"verified_file_path,omitempty"`
	Choices  []graphSemanticPassageChoice `json:"passages,omitempty"`
	turnID   string
	fileArg  string
	start    int
	whole    bool
}

type graphSemanticSource struct {
	id       uint
	turnID   string
	Seq      int64                        `json:"seq"`
	Text     string                       `json:"text"`
	Kind     string                       `json:"kind"`
	Status   string                       `json:"status"`
	Evidence []graphSemanticPassage       `json:"evidence,omitempty"`
	Prior    []graphSemanticPassage       `json:"prior,omitempty"`
	Existing *graphSemanticState          `json:"existing_graph,omitempty"`
	Repair   *graphReviewRepairRequest    `json:"repair,omitempty"`
	Choices  []graphSemanticPassageChoice `json:"passages,omitempty"`
}

func (e *Engine) graphSemanticSource(ctx context.Context, owner string, round store.GraphSemanticRound) (graphSemanticSource, error) {
	source := graphSemanticSource{id: round.ID, turnID: round.TurnID, Seq: round.Seq, Status: round.Status, Text: round.Text, Kind: round.Kind}
	events, err := e.store.GraphSemanticEvents(ctx, owner, round, graphSemanticPrimaryExcerpt)
	if err != nil {
		return graphSemanticSource{}, err
	}
	for _, event := range events {
		passage := graphSemanticPassage{
			Seq: event.Seq, Kind: event.Kind, Text: event.Text, Tool: toolCallName(event.ToolCall), Failed: event.Failed, turnID: event.TurnID,
			whole: event.TextBytes == len(event.Text),
		}
		if event.Kind == "tool_result" && !event.Failed {
			passage.FilePath, passage.fileArg = graphSemanticRecordedFile(event.ToolCall, event.Text)
		}
		source.Evidence = append(source.Evidence, passage)
		if event.Tail != "" {
			source.Evidence = append(source.Evidence, passage.tail(event.Tail, event.TextBytes))
		}
	}
	if round.Tail != "" {
		terminal := graphSemanticPassage{Seq: round.Seq, Kind: round.Kind, Failed: round.Status != store.TurnDone, turnID: round.TurnID}
		source.Evidence = append(source.Evidence, terminal.tail(round.Tail, round.TextBytes))
	}
	prior, err := e.store.GraphSemanticRecent(ctx, owner, swarm.DefaultManagerID, round.TurnSeq, graphSemanticPrimaryExcerpt)
	if err != nil {
		return graphSemanticSource{}, err
	}
	for i := len(prior) - 1; i >= 0; i-- {
		event := prior[i]
		if event.Seq < round.Seq {
			source.Prior = append(source.Prior, graphSemanticPassage{
				Seq: event.Seq, Kind: event.Kind, Text: event.Text, Failed: event.Failed, turnID: event.TurnID,
			})
		}
	}
	windows := source.citationSources(owner)
	source.Choices = semanticCitationChoices(windows[source.Seq], source.Seq)
	for _, passages := range [][]graphSemanticPassage{source.Evidence, source.Prior} {
		for i := range passages {
			ref := passages[i].Seq
			passages[i].Choices = semanticCitationChoices(windows[ref], ref)
		}
	}
	return source, nil
}

func semanticCitationChoices(window store.GraphCitationSource, ref int64) []graphSemanticPassageChoice {
	choices := store.GraphCitationPassages(window, ref)
	if len(choices) <= 1 {
		return nil
	}
	locators := make([]graphSemanticPassageChoice, 0, len(choices))
	for _, choice := range choices {
		const previewRunes = 24
		text := []rune(choice.Text)
		locators = append(locators, graphSemanticPassageChoice{
			ID: choice.ID, Start: choice.Start - window.Start, Bytes: len(choice.Text),
			Preview: string(text[:min(len(text), previewRunes)]), text: choice.Text,
		})
	}
	return locators
}

// Expand only selectors that were offered for this exact source. The Store
// independently regenerates their authenticated windows before persisting a span.
func (s graphSemanticSource) expandPassageCitations(citations []graph.Citation) []graph.Citation {
	var expanded []graph.Citation
	for i, citation := range citations {
		if citation.Quote != "" || citation.Passage == "" {
			continue
		}
		var choices []graphSemanticPassageChoice
		if citation.SourceRef == s.Seq {
			choices = s.Choices
		} else {
			for _, group := range [][]graphSemanticPassage{s.Evidence, s.Prior} {
				if index := slices.IndexFunc(group, func(p graphSemanticPassage) bool {
					return p.Seq == citation.SourceRef
				}); index >= 0 {
					choices = group[index].Choices
					break
				}
			}
		}
		index := slices.IndexFunc(choices, func(p graphSemanticPassageChoice) bool { return p.ID == citation.Passage })
		if index < 0 {
			continue
		}
		if expanded == nil {
			expanded = slices.Clone(citations)
		}
		expanded[i].Quote = choices[index].text
	}
	if expanded == nil {
		return citations
	}
	return expanded
}

// Negative handles are reserved for suffix passages of the same original
// event. Offsets are calculated from the byte count of the original event.
func (p graphSemanticPassage) tail(text string, totalBytes int) graphSemanticPassage {
	p.Seq = -p.Seq
	p.Text = text
	p.whole = false
	p.start = totalBytes - len(text)
	return p
}

func graphSemanticRecordedFile(callText, result string) (string, string) {
	file := replayReceiptFile(store.GraphReplayReceipt{CallText: callText, Text: result})
	if file == "" {
		return "", ""
	}
	_, raw, ok := strings.Cut(callText, "(")
	var args struct {
		Path string `json:"file_path"`
	}
	if !ok || !strings.HasSuffix(raw, ")") || json.Unmarshal([]byte(strings.TrimSuffix(raw, ")")), &args) != nil {
		// A write receipt may already prove the actual absolute location
		// while its large argument body was truncated. It proves no alias.
		return file, ""
	}
	return file, args.Path
}

// The origin text is kept in the events table. Only offered passages reach
// the transactional verifier, and every accepted item needs this round's
// own evidence even when an earlier event supplies context.
func (s graphSemanticSource) citationSources(owner string) map[int64]store.GraphCitationSource {
	result := make(map[int64]store.GraphCitationSource, len(s.Prior)+len(s.Evidence))
	if s.Text != "" {
		result[s.Seq] = store.GraphCitationSource{ThreadID: owner, TurnID: s.turnID, Seq: s.Seq, Text: s.Text}
	}
	for _, part := range [][]graphSemanticPassage{s.Prior, s.Evidence} {
		for _, passage := range part {
			seq := max(passage.Seq, -passage.Seq)
			result[passage.Seq] = store.GraphCitationSource{
				ThreadID: owner, TurnID: passage.turnID, Seq: seq, Start: passage.start, Text: passage.Text,
			}
		}
	}
	return result
}

type graphSemanticKnownLink struct {
	ID          string `json:"id"`
	Version     int64  `json:"version"`
	From        string `json:"from"`
	To          string `json:"to"`
	Rel         string `json:"rel"`
	Detail      string `json:"detail,omitempty"`
	EvidenceSeq int64  `json:"last_evidence_seq,omitempty"`
}

type graphSemanticKnownItem struct {
	ID           string `json:"id"`
	Version      int64  `json:"version"`
	Label        string `json:"label"`
	Kind         string `json:"kind,omitempty"`
	Status       string `json:"status"`
	Result       string `json:"result,omitempty"`
	EvidenceSeq  int64  `json:"last_evidence_seq,omitempty"`
	reviewAction graphReviewAction
}

type graphSemanticState struct {
	Subjects []graphSemanticKnownItem `json:"subjects,omitempty"`
	Links    []graphSemanticKnownLink `json:"links,omitempty"`
	Todos    []graphSemanticKnownItem `json:"todos,omitempty"`
}

func (e *Engine) graphSemanticState(ctx context.Context, owner string, sources []graphSemanticSource) (*graphSemanticState, error) {
	view, err := e.readGraphOwner(ctx, owner, store.GraphQuery{All: true, Limit: -1})
	if err != nil {
		return nil, err
	}
	var current strings.Builder
	for _, source := range sources {
		current.WriteString(source.Text)
		current.WriteByte('\n')
		for _, p := range source.Evidence {
			current.WriteString(p.Text)
			current.WriteByte('\n')
		}
	}
	return relevantGraphSemanticState(view, strings.ToLower(current.String())), nil
}

func relevantGraphSemanticState(view store.GraphView, text string) *graphSemanticState {
	const maxItems = 20
	ready := &graphSemanticState{}
	labels := make(map[string]string, len(view.Subjects))
	subjectScores := make(map[string]int, len(view.Subjects))
	for _, subject := range view.Subjects {
		labels[subject.ID] = clipRunes(subject.Name, 180)
		subjectScores[subject.ID] = semanticMatchScore(text, labels[subject.ID])
	}
	// Stable ordering breaks ties using the store's order. The case-insensitive
	// full name gets priority over shared words in large graphs.
	sort.SliceStable(view.Subjects, func(i, j int) bool {
		return subjectScores[view.Subjects[i].ID] > subjectScores[view.Subjects[j].ID]
	})
	for _, subject := range view.Subjects[:min(len(view.Subjects), maxItems)] {
		ready.Subjects = append(ready.Subjects, graphSemanticKnownItem{
			ID: subject.ID, Version: subject.Version, Label: labels[subject.ID], Kind: subject.Kind, Status: subject.Status,
			EvidenceSeq: graphLastEvidenceSeq(view.OwnerID, subject.Evidence),
		})
	}
	linkScore := func(link store.GraphLink) int { return subjectScores[link.FromID] + subjectScores[link.ToID] }
	sort.SliceStable(view.Links, func(i, j int) bool {
		score := linkScore(view.Links[i]) - linkScore(view.Links[j])
		if score != 0 {
			return score > 0
		}
		return view.Links[i].CreatedAt.After(view.Links[j].CreatedAt)
	})
	for _, link := range view.Links {
		if len(ready.Links) == maxItems {
			break
		}
		if link.Rel == replayRecordedWith {
			continue
		}
		detail, _ := link.Attrs["detail"].(string)
		ready.Links = append(ready.Links, graphSemanticKnownLink{
			ID: link.ID, Version: max(link.Version, 1), From: labels[link.FromID], To: labels[link.ToID], Rel: link.Rel, Detail: clipRunes(detail, 260),
			EvidenceSeq: graphLastEvidenceSeq(view.OwnerID, link.Evidence),
		})
	}
	todoScores := make(map[string]int, len(view.Todos))
	for _, todo := range view.Todos {
		todoScores[todo.ID] = semanticMatchScore(text, todo.Title) + subjectScores[todo.About]
	}
	sort.SliceStable(view.Todos, func(i, j int) bool { return todoScores[view.Todos[i].ID] > todoScores[view.Todos[j].ID] })
	for _, todo := range view.Todos[:min(len(view.Todos), maxItems)] {
		ready.Todos = append(ready.Todos, graphSemanticKnownItem{
			ID: todo.ID, Version: todo.Version, Label: clipRunes(todo.Title, 180), Status: todo.Status,
			Result: clipRunes(todo.Result, 240), EvidenceSeq: graphLastEvidenceSeq(view.OwnerID, todo.Evidence, todo.OriginEvidence),
			reviewAction: graphReviewAction{Title: todo.Title, Status: todo.Status, Result: todo.Result, About: labels[todo.About]},
		})
	}
	return ready
}

func graphLastEvidenceSeq(owner string, streams ...[]graph.Evidence) int64 {
	var latest int64
	for _, citations := range streams {
		for _, ev := range citations {
			if ev.ThreadID == owner && !ev.Unavailable {
				latest = max(latest, ev.Seq)
			}
		}
	}
	return latest
}

func semanticMatchScore(text, label string) int {
	label = strings.ToLower(label)
	if len([]rune(label)) >= 3 && strings.Contains(text, label) {
		return 12
	}
	score := 0
	for _, term := range strings.FieldsFunc(label, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if len([]rune(term)) >= 4 && strings.Contains(text, term) {
			score++
		}
	}
	return min(score, 8)
}
