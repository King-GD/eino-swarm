package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// The mock provider exists so the product can be developed, demoed and tested
// without an endpoint. It is a real swarm run — the manager genuinely spawns
// workers, the workers genuinely call tools and write files into the
// workspace — only the token generation is scripted.
//
// Its text is deliberately generic and derived from whatever the user asked:
// nothing here may encode a particular example task, because that text would
// leak into screenshots, tests and expectations as if it were product
// behavior.

// mockChunkDelay paces the scripted stream so the UI's streaming, spinners and
// progressive rendering are actually exercised rather than completing in one
// frame.
const mockChunkDelay = 18 * time.Millisecond

// Unit fixtures need the same asynchronous chunks, not demo-speed token pacing.
// Executables (including Playwright's go run server) retain the visible stream.
func mockStreamDelay(isTest bool) time.Duration {
	if isTest {
		return time.Millisecond
	}
	return mockChunkDelay
}

// newMockModel returns a scripted model for one agent. The manager script
// fans work out and collects it, the reviewer curates a project's memory, and
// every other role is a worker that does one tool call and reports back.
func newMockModel(role string) model.BaseChatModel {
	return newMockModelWithStreamDelay(role, mockStreamDelay(testing.Testing()))
}

func newMockModelWithStreamDelay(role string, delay time.Duration) model.BaseChatModel {
	switch role {
	case managerRole, "":
		return &mockModel{script: managerScript, role: managerRole, chunkDelay: delay}
	case reviewerRole:
		// Catalog tidy is a synchronous HTTP click. Pacing tokens like the
		// manager would hold the Memory panel on "Asking the model" for
		// every chunk, and a 24-round cap makes that a timeout.
		return &mockModel{script: reviewerScript, instant: true, role: reviewerRole}
	case "thread-wake-policy":
		return &mockModel{script: func(int, []*schema.Message) *schema.Message {
			return schema.AssistantMessage(`{"decision":"unchanged","quote":""}`, nil)
		}, instant: true, role: role}
	case "schedule-answer-policy":
		return &mockModel{script: func(_ int, msgs []*schema.Message) *schema.Message {
			var input struct {
				Task *string `json:"scheduled_task"`
			}
			if json.Unmarshal([]byte(lastUserText(msgs)), &input) == nil && input.Task != nil {
				return schema.AssistantMessage(`{"claims":[],"scheduled_result":"answer"}`, nil)
			}
			return schema.AssistantMessage(`{"claims":[]}`, nil)
		}, instant: true, role: role}
	case titleRole:
		return &mockModel{script: titleNamerScript, role: titleRole, chunkDelay: delay}
	case "side-chat":
		return &mockModel{script: func(_ int, msgs []*schema.Message) *schema.Message {
			return schema.AssistantMessage("Side chat: "+lastUserText(msgs), nil)
		}, instant: true, role: role}
	case "selection-translator":
		// The offline provider cannot translate. Echoing the source keeps the
		// call distinguishable from a worker without inventing a translation.
		return &mockModel{script: func(_ int, msgs []*schema.Message) *schema.Message {
			source := lastUserText(msgs)
			var selection struct {
				Text string `json:"text"`
			}
			if json.Unmarshal([]byte(source), &selection) == nil && selection.Text != "" {
				source = selection.Text
			}
			return schema.AssistantMessage(source, nil)
		}, instant: true, role: role}
	case predictionRole:
		return &mockModel{script: composerPredictionScript, instant: true, role: predictionRole}
	case compactRole, sessionMemoryRole:
		// Briefings are not a chat stream. Pacing them like the manager
		// would add seconds of fake tokens to every /compact and session
		// refresh in --mock and the test suite.
		return &mockModel{script: compactSummarizerScript, instant: true, role: role}
	default:
		return &mockModel{script: workerScript(role), role: role, chunkDelay: delay}
	}
}

const (
	managerRole = "manager"
	// reviewerRole must match the engine's review agent id, or a mock run
	// exercises the swarm and quietly skips the memory review.
	reviewerRole = "memory-reviewer"
	// titleRole must match the engine's conversation namer, or a mock run
	// would treat the namer as a worker and try to write files.
	titleRole = "title-namer"
	// predictionRole must match the engine's next-step agent, or a mock
	// run would treat that call as a worker and try to write files.
	predictionRole = "composer-prediction"
	// compactRole must match the engine's conversation summarizer, or a mock
	// compact would be treated as a worker and try to write files.
	compactRole = "compact-summarizer"
	// sessionMemoryRole must match the engine's rolling session briefing, or
	// a mock run would treat that summarizer as a worker and try to write files.
	sessionMemoryRole = "session-memory"
	// completeGoalToolName must match the engine's manager-only tool, or a
	// mock run with a standing objective would never mark it done and the
	// runtime would auto-continue until the cap.
	completeGoalToolName = "complete_goal"
	askUserToolName      = "ask_user"
	proposePlanToolName  = "propose_plan"
)

// mockScript maps a turn number and the conversation so far to the message the
// model "generates".
type mockScript func(turn int, msgs []*schema.Message) *schema.Message

type mockOptions struct{ thinkingOff bool }

type mockModel struct {
	script     mockScript
	instant    bool
	role       string
	chunkDelay time.Duration

	mu   sync.Mutex
	turn int
}

func (m *mockModel) nextTurn() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.turn++
	return m.turn
}

func (m *mockModel) reply(in []*schema.Message, opts []model.Option) *schema.Message {
	out := m.script(m.nextTurn(), in)
	if model.GetImplSpecificOptions(&mockOptions{}, opts...).thinkingOff {
		out.ReasoningContent = ""
	}
	return out
}

func (m *mockModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.scriptedFailure(); err != nil {
		return nil, err
	}
	if err := waitMockTaskPanelGate(ctx, m.role, in); err != nil {
		return nil, err
	}
	if err := waitMockWorkerTimeout(ctx, m.role); err != nil {
		return nil, err
	}
	out := m.reply(in, opts)
	attachMockUsage(in, out)
	return out, nil
}

func (m *mockModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.scriptedFailure(); err != nil {
		return nil, err
	}
	if err := waitMockTaskPanelGate(ctx, m.role, in); err != nil {
		return nil, err
	}
	if err := waitMockWorkerTimeout(ctx, m.role); err != nil {
		return nil, err
	}
	out := m.reply(in, opts)
	sr, sw := schema.Pipe[*schema.Message](8)
	go func() {
		defer sw.Close()
		send := func(msg *schema.Message) bool {
			if m.instant {
				if ctx.Err() != nil {
					return false
				}
			} else {
				select {
				case <-ctx.Done():
					return false
				case <-time.After(m.chunkDelay):
				}
			}
			return !sw.Send(msg, nil)
		}
		for _, part := range splitWords(out.ReasoningContent) {
			if !send(&schema.Message{Role: schema.Assistant, ReasoningContent: part}) {
				return
			}
		}
		for _, part := range splitWords(out.Content) {
			if !send(&schema.Message{Role: schema.Assistant, Content: part}) {
				return
			}
		}
		if len(out.ToolCalls) > 0 {
			send(&schema.Message{Role: schema.Assistant, ToolCalls: out.ToolCalls})
		}
		send(&schema.Message{Role: schema.Assistant, ResponseMeta: usageMeta(in, out)})
	}()
	return sr, nil
}

// splitWords cuts text into small chunks that keep their trailing space, so
// reassembling them reproduces the original exactly — the property the UI's
// accumulated deltas rely on.
func splitWords(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	cur := strings.Builder{}
	for _, r := range s {
		cur.WriteRune(r)
		if r == ' ' || r == '\n' {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// ---------- manager script ----------

// mockAnswer is the manager's final markdown. It reports the request and what
// the workers returned, so an end-to-end test can prove the whole path ran.
func mockAnswer(task string, results []string) string {
	var b strings.Builder
	b.WriteString("## Result\n\n")
	b.WriteString("Request: ")
	b.WriteString(task)
	b.WriteString("\n\n")
	if len(results) == 0 {
		b.WriteString("No sub-agent results were collected.\n")
		return b.String()
	}
	b.WriteString("Two sub-agents ran in parallel and reported back:\n\n")
	for i, r := range results {
		fmt.Fprintf(&b, "%d. %s\n", i+1, oneLine(r))
	}
	b.WriteString("\nTheir notes were written to the workspace as `notes/` files, ")
	b.WriteString("which you can open from the Files panel.\n")
	b.WriteString(mockChartBlock(results))
	b.WriteString(mockCodeAndMathBlock())
	b.WriteString("\n> Generated by the offline scripted provider: no model was called.\n")
	return b.String()
}

// mockChartBlock is a chart fence whose values are the report lengths, so the
// offline provider exercises the renderer without baking in a sample domain.
func mockChartBlock(results []string) string {
	if len(results) < 2 {
		return ""
	}
	rows := make([]map[string]any, 0, len(results))
	for i, r := range results {
		rows = append(rows, map[string]any{
			"item": strconv.Itoa(i + 1),
			"n":    utf8.RuneCountInString(r),
		})
	}
	spec, err := json.Marshal(map[string]any{
		"type": "bar",
		"x":    "item",
		"y":    "n",
		"data": rows,
	})
	if err != nil {
		return ""
	}
	return "\n```chart\n" + string(spec) + "\n```\n"
}

// mockCodeAndMathBlock exercises the transcript highlighter and KaTeX on the
// same offline path as a real answer, without a sample domain in the body.
// Under `go test` it is empty: each extra word is another mockChunkDelay, and
// that was enough to blow the engine package's 10m budget. `zwai --mock` and
// Playwright still emit it (`testing.Testing` is false in `go run`).
func mockCodeAndMathBlock() string {
	if testing.Testing() {
		return ""
	}
	return mockCodeAndMathSource()
}

func mockCodeAndMathSource() string {
	a, b, c := strings.Repeat("x", 120), strings.Repeat("y", 120), strings.Repeat("z", 120)
	return "\nThe reports add as $n$.\n\n```go\nfunc Len(s string) int { return len(s) }\n```\n\n| a | b | c |\n| --- | --- | --- |\n| " + a + " | " + b + " | " + c + " |\n"
}

// ---------- worker script ----------

// workerScript makes each worker do real work: one write into the conversation
// workspace, then a short report. The file is what proves the tool layer is
// wired to the right directory.
// mockWorkerPause is how E2E keeps wait_agents pending long enough to Steer.
// Unit tests leave the env unset so they stay fast.
func mockWorkerPause() time.Duration {
	raw := strings.TrimSpace(os.Getenv("ZWAI_MOCK_WORKER_DELAY_MS"))
	if raw == "" {
		return 0
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func workerScript(role string) mockScript {
	pause := mockWorkerPause()
	return func(turn int, msgs []*schema.Message) *schema.Message {
		if turn == 1 && pause > 0 {
			time.Sleep(pause)
		}
		task := firstUserText(msgs)
		switch turn {
		case 1:
			args, _ := json.Marshal(map[string]any{
				"file_path": "notes/" + safeName(role) + ".md",
				"content": "# " + role + " notes\n\n" +
					"Task: " + oneLine(task) + "\n\n" +
					"- collected the inputs this task needs\n" +
					"- recorded them here for the manager to read\n",
			})
			return &schema.Message{
				Role:             schema.Assistant,
				ReasoningContent: "I should write my findings to the workspace so the manager can read them.\n",
				ToolCalls:        []schema.ToolCall{call("mock-write-"+safeName(role), "write", string(args))},
			}
		default:
			return schema.AssistantMessage(
				role+" finished: notes written to notes/"+safeName(role)+".md for \""+oneLine(task)+"\".", nil)
		}
	}
}

// ---------- title namer script ----------

// mockTitleMaxRunes is shorter than the engine's placeholder cap, so a
// generated mock title is visibly not the truncated request — which is the
// whole point of generating one.
const mockTitleMaxRunes = 24

// titleNamerScript returns a short sidebar label derived from the request.
// Nothing here may encode a particular task: the same text would otherwise
// show up in screenshots and test expectations as if the product had decided it.
func titleNamerScript(_ int, msgs []*schema.Message) *schema.Message {
	return schema.AssistantMessage(mockTitle(titleRequest(msgs)), nil)
}

// MockComposerPrediction is the offline next-step line. The PC end-to-end
// test waits for this exact placeholder. It is not a sample task.
const MockComposerPrediction = "Continue from the latest reply"

func composerPredictionScript(int, []*schema.Message) *schema.Message {
	return schema.AssistantMessage(MockComposerPrediction, nil)
}

const mockBriefingMaxRunes = 160

// compactSummarizerScript returns a short briefing derived from the messages
// it was handed. Same rule as the namer: nothing here may encode a particular
// task, or it would leak into tests as if the product had decided it.
func compactSummarizerScript(_ int, msgs []*schema.Message) *schema.Message {
	src := lastUserText(msgs)
	if _, fresh, ok := strings.Cut(src, "New events:\n"); ok {
		src = fresh
	}
	return schema.AssistantMessage(mockBriefing(src), nil)
}

func mockBriefing(src string) string {
	flat := strings.Join(strings.Fields(src), " ")
	if flat == "" {
		return "Prior conversation, folded."
	}
	const prefix = "Prior work: "
	srcN := utf8.RuneCountInString(src)
	maxOut := mockBriefingMaxRunes
	if srcN > 0 && srcN-1 < maxOut {
		maxOut = srcN - 1
	}
	if maxOut < 1 {
		return ""
	}
	prefixN := utf8.RuneCountInString(prefix)
	if maxOut <= prefixN {
		out := "ok"
		if utf8.RuneCountInString(out) > maxOut {
			return string([]rune(out)[:maxOut])
		}
		return out
	}
	bodyN := maxOut - prefixN
	r := []rune(flat)
	if len(r) > bodyN {
		flat = strings.TrimSpace(string(r[:bodyN]))
	}
	return prefix + flat
}

func titleRequest(msgs []*schema.Message) string {
	text := lastUserText(msgs)
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, "User: "); ok {
			if t := strings.TrimSpace(rest); t != "" {
				return t
			}
		}
	}
	return text
}

func mockTitle(task string) string {
	flat := strings.Join(strings.Fields(task), " ")
	if flat == "" {
		return "Conversation"
	}
	r := []rune(flat)
	if len(r) > mockTitleMaxRunes {
		return strings.TrimSpace(string(r[:mockTitleMaxRunes]))
	}
	return flat
}

// ---------- helpers ----------

func call(id, name, args string) schema.ToolCall {
	return schema.ToolCall{ID: id, Type: "function",
		Function: schema.FunctionCall{Name: name, Arguments: args}}
}

// completeOpenGoal is whether the scripted manager calls complete_goal when
// the prompt still has an open standing objective. Tests that need to
// observe auto-continue turn it off; --mock otherwise would spin until the cap.
var (
	completeOpenGoalMu sync.Mutex
	completeOpenGoal   = true
)

// SetCompleteOpenGoal controls whether the scripted manager marks an open
// standing objective done. Tests that need auto-continue call this with false
// and restore true in Cleanup.
func SetCompleteOpenGoal(v bool) {
	completeOpenGoalMu.Lock()
	completeOpenGoal = v
	completeOpenGoalMu.Unlock()
}

func completeOpenGoalEnabled() bool {
	completeOpenGoalMu.Lock()
	defer completeOpenGoalMu.Unlock()
	return completeOpenGoal
}

var (
	mockAskUserMu sync.Mutex
	mockAskUser   bool
)

// SetMockAskUser makes the scripted manager call ask_user before it spawns.
// Tests that need a blocked question call this with true and restore false
// in Cleanup. Default mock runs must not ask, or every suite hangs.
func SetMockAskUser(v bool) {
	mockAskUserMu.Lock()
	mockAskUser = v
	mockAskUserMu.Unlock()
}

func mockAskUserEnabled() bool {
	mockAskUserMu.Lock()
	defer mockAskUserMu.Unlock()
	return mockAskUser
}

func mockAskMessage(turn int) *schema.Message {
	args, _ := json.Marshal(map[string]any{
		"questions": []map[string]any{
			{
				"id":                    "approach",
				"prompt":                "Which approach should this work take?",
				"recommended_option_id": "safer",
				"options": []map[string]any{
					{"label": "Prefer the faster path"},
					{"id": "safer", "label": "Prefer the safer path", "description": "Makes the change easier to reverse."},
					{"id": "other", "label": "Model-provided free text"},
				},
			},
		},
	})
	return &schema.Message{
		Role:    schema.Assistant,
		Content: "A choice here would change the work, so I am asking.\n",
		ToolCalls: []schema.ToolCall{
			call(fmt.Sprintf("mock-ask-%d", turn), askUserToolName, string(args)),
		},
	}
}

func mockAskOrPlan(turn int, msgs []*schema.Message) *schema.Message {
	// Planning always asks first (explore → ask → propose). Default
	// non-plan runs must not, or every suite hangs on a card.
	if (mockAskUserEnabled() || mockPlanning(msgs)) && !alreadyCalledTool(msgs, askUserToolName) {
		return mockAskMessage(turn)
	}
	if mockPlanning(msgs) {
		if alreadyCalledTool(msgs, proposePlanToolName) {
			return schema.AssistantMessage("The plan is ready.\n", nil)
		}
		body := "# Plan\n\n## Overview\n\n" + lastUserText(msgs) + "\n\n## Steps\n\n1. Inspect current state.\n2. Make the change.\n3. Verify.\n"
		args, _ := json.Marshal(map[string]any{"markdown": body})
		return &schema.Message{
			Role:    schema.Assistant,
			Content: "Drafting the plan.\n",
			ToolCalls: []schema.ToolCall{
				call(fmt.Sprintf("mock-plan-%d", turn), proposePlanToolName, string(args)),
			},
		}
	}
	return nil
}

func mockPlanning(msgs []*schema.Message) bool {
	for _, m := range msgs {
		if m == nil || m.Role != schema.System {
			continue
		}
		if strings.Contains(m.Content, "You are planning") {
			return true
		}
	}
	return false
}

func alreadyCalledTool(msgs []*schema.Message, name string) bool {
	for _, m := range msgs {
		if m == nil {
			continue
		}
		for _, c := range m.ToolCalls {
			if c.Function.Name == name {
				return true
			}
		}
	}
	return false
}

var (
	mockFailMu   sync.Mutex
	mockFailErr  error
	mockFailLeft int
	mockFailN    bool
)

// SetMockFailure makes every scripted model call return err. Tests that
// need a crashed turn call this and restore nil in Cleanup.
func SetMockFailure(err error) {
	mockFailMu.Lock()
	mockFailErr = err
	mockFailLeft = 0
	mockFailN = false
	mockFailMu.Unlock()
}

// SetMockFailTimes makes the next n scripted model calls return err, then
// succeeds. A truncated tool-call JSON that the host retries once is the
// case this exists for.
func SetMockFailTimes(n int, err error) {
	mockFailMu.Lock()
	if n < 0 {
		n = 0
	}
	mockFailErr = err
	mockFailLeft = n
	mockFailN = true
	mockFailMu.Unlock()
}

func mockCallFailure() error {
	mockFailMu.Lock()
	defer mockFailMu.Unlock()
	if mockFailErr == nil {
		return nil
	}
	if mockFailN {
		if mockFailLeft <= 0 {
			return nil
		}
		mockFailLeft--
		return mockFailErr
	}
	return mockFailErr
}

func (m *mockModel) scriptedFailure() error {
	// Counted injections are for the manager (and workers). The namer
	// races the opening turn and would otherwise eat the one failure a
	// retry test planted. A blanket SetMockFailure still applies.
	if mockAuxiliaryRole(m.role) && mockFailCounted() {
		return nil
	}
	return mockCallFailure()
}

func mockFailCounted() bool {
	mockFailMu.Lock()
	defer mockFailMu.Unlock()
	return mockFailN && mockFailErr != nil
}

func mockAuxiliaryRole(role string) bool {
	switch role {
	case titleRole, compactRole, sessionMemoryRole, reviewerRole, predictionRole, "selection-translator":
		return true
	default:
		return false
	}
}

func mockShouldCompleteGoal(msgs []*schema.Message) bool {
	if !completeOpenGoalEnabled() || alreadyCalledCompleteGoal(msgs) {
		return false
	}
	for _, m := range msgs {
		if m == nil || m.Role != schema.System {
			continue
		}
		if strings.Contains(m.Content, completeGoalToolName) &&
			!strings.Contains(m.Content, "was completed") {
			return true
		}
	}
	return false
}

func alreadyCalledCompleteGoal(msgs []*schema.Message) bool {
	for _, m := range msgs {
		if m == nil {
			continue
		}
		for _, c := range m.ToolCalls {
			if c.Function.Name == completeGoalToolName {
				return true
			}
		}
	}
	return false
}

func attachMockUsage(in []*schema.Message, out *schema.Message) {
	if out == nil {
		return
	}
	if out.ResponseMeta == nil {
		out.ResponseMeta = &schema.ResponseMeta{}
	}
	out.ResponseMeta.Usage = mockTokenUsage(in, out)
}

func usageMeta(in []*schema.Message, out *schema.Message) *schema.ResponseMeta {
	return &schema.ResponseMeta{Usage: mockTokenUsage(in, out)}
}

func mockTokenUsage(in []*schema.Message, out *schema.Message) *schema.TokenUsage {
	prompt := 0
	for _, m := range in {
		prompt += messageRunes(m)
	}
	completion := messageRunes(out)
	return &schema.TokenUsage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      prompt + completion,
	}
}

func messageRunes(m *schema.Message) int {
	if m == nil {
		return 0
	}
	n := utf8.RuneCountInString(m.Content) + utf8.RuneCountInString(m.ReasoningContent)
	for _, c := range m.ToolCalls {
		n += utf8.RuneCountInString(c.Function.Arguments)
	}
	return n
}

func lastUserText(msgs []*schema.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		message := msgs[i]
		if message == nil || message.Role != schema.User || message.Extra[store.MessageSourceKey] == store.MessageSourceRuntime {
			continue
		}
		if text := strings.TrimSpace(strings.TrimPrefix(plainUserText(message), "[steer]")); text != "" {
			return text
		}
	}
	return "(no request)"
}

func firstUserText(msgs []*schema.Message) string {
	for _, m := range msgs {
		if m != nil && m.Role == schema.User {
			if t := strings.TrimSpace(plainUserText(m)); t != "" {
				return t
			}
		}
	}
	return "(no task)"
}

func plainUserText(m *schema.Message) string {
	if t := strings.TrimSpace(m.Content); t != "" {
		return t
	}
	for _, p := range m.UserInputMultiContent {
		if p.Type == schema.ChatMessagePartTypeText {
			if t := strings.TrimSpace(p.Text); t != "" {
				return t
			}
		}
	}
	return ""
}

func nextWaitCallID(msgs []*schema.Message) string {
	n := 0
	for _, m := range msgs {
		if m == nil || m.Role != schema.Assistant {
			continue
		}
		for _, tc := range m.ToolCalls {
			if tc.Function.Name == "wait_agents" {
				n++
			}
		}
	}
	return fmt.Sprintf("mock-wait-%d", n+1)
}

// mockWaitReport mirrors the wait_agents result wire shape the manager reads.
type mockWaitReport struct {
	Agents   []mockWaitAgent `json:"agents"`
	TimedOut bool            `json:"timed_out"`
}

// latestWaitReport returns the most recent wait_agents tool result, or nil if
// the manager has not waited yet.
func latestWaitReport(msgs []*schema.Message) *mockWaitReport {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m == nil || m.Role != schema.Tool || !strings.Contains(m.Content, `"agents"`) {
			continue
		}
		var r mockWaitReport
		if json.Unmarshal([]byte(m.Content), &r) == nil && r.Agents != nil {
			return &r
		}
	}
	return nil
}

// allFinished reports whether every sub-agent in the last wait has left the
// running state, which is the manager's cue to stop waiting and answer.
func allFinished(r *mockWaitReport) bool {
	for _, e := range r.Agents {
		if e.Status == "running" {
			return false
		}
	}
	return len(r.Agents) > 0
}

// collectResults pulls each finished worker's answer (or error) out of a wait
// report, in the order the agents were listed.
func collectResults(r *mockWaitReport) []string {
	var out []string
	for _, e := range r.Agents {
		switch {
		case e.Err != "":
			out = append(out, e.AgentID+": "+e.Err)
		case e.Status == "failed" || e.Status == "unknown":
			text := e.AgentID + ": " + e.Status
			if e.Result != "" {
				text += ": " + e.Result
			}
			out = append(out, text)
		case e.Result != "":
			out = append(out, e.Result)
		}
	}
	return out
}

// waitProgressLine is the one-line status the manager shows between waits.
func waitProgressLine(r *mockWaitReport) string {
	done, running := 0, 0
	for _, e := range r.Agents {
		if e.Status == "running" {
			running++
		} else {
			done++
		}
	}
	return fmt.Sprintf("%d finished, %d still working; waiting for the rest.\n", done, running)
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

// conversationTag distinguishes two reviews of similar transcripts so the
// memory tools do not treat them as one subject. The clip still carries
// words from the conversation; the tag is what keeps the writes unique.
func conversationTag(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%08x", h.Sum32())
}

// safeName reduces a model-invented role to something usable as a file name.
func safeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune('-')
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteRune('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "worker"
	}
	return out
}
