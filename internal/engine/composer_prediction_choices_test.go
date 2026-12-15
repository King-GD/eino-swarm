package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// The suggestion model can differ from the one that answered. Even a
// prediction that changes the subject cannot displace the offered choices.
func TestNextStepKeepsTheChoicesAtTheEndOfALongAnswer(t *testing.T) {
	const request = "请整理本周的进度"
	const closing = "接下来可以选：制作日历/时间轴，还是汇总工时？"
	answer := strings.Repeat("项目记录。", predictionContextRunes/4) + "\n\n" + closing
	const guesses = "校对姓名\n检查格式\n整理附件"
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
			Stream   bool
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			t.Errorf("model request decode: %v", err)
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		system := body.Messages[0].Content
		if replyNoScheduleClaimsFixture(t, w, system, body.Stream, len(body.Tools)) {
			return
		}
		content := answer
		if system == predictionPrompt() {
			input := body.Messages[len(body.Messages)-1].Content
			if !strings.HasSuffix(input, "\n\n"+closing) || strings.Count(input, closing) != 1 ||
				strings.Count(input, request) != 1 || utf8.RuneCountInString(input) > predictionContextRunes {
				t.Errorf("prediction lost the latest exchange: runes=%d, tail=%q", utf8.RuneCountInString(input), tailRunes(input, 80))
			}
			if len(body.Tools) != 0 || !strings.Contains(system, "one message per option") {
				t.Errorf("prediction must cover the offered options without tools, got %d tools, prompt %q", len(body.Tools), system)
			}
			content = guesses
		}
		writeContextFlowReply(w, body.Stream, map[string]any{"content": content}, "stop")
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	cfg := e.cfg.Snapshot()
	cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
	cfg.Swarm.AutoTitle, cfg.Swarm.ComposerPredictions = false, true
	cfg.Models.Providers[0].BaseURL = endpoint.URL
	cfg.Models.Providers[0].Model = "offline-options"
	if err := e.cfg.Replace(cfg); err != nil {
		t.Fatal(err)
	}
	e.pool = provider.New(e.cfg)
	e.composerPredictionsInTest.Store(true)
	thread, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, request)
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitForTurn(t, e, turn.ID); finished.Status != store.TurnDone {
		t.Fatalf("turn ended with %s: %s", finished.Status, finished.Error)
	}
	items := decodePredictionItems(t, waitForPrediction(t, e, turn.ID).Text)
	if want := []string{"制作日历/时间轴", "汇总工时", "校对姓名"}; !slices.Equal(items, want) {
		t.Errorf("chips = %q, want %q", items, want)
	}
}

func TestPredictionInputKeepsTheLatestAnswerBeyondTheReviewExcerpt(t *testing.T) {
	const closing = "Next steps:\n1. Draw a chart\n2. Check the totals"
	final := strings.Repeat("data ", 100) + "\n" + closing
	for _, events := range [][]store.Event{
		nil,
		{{TurnID: "current", Kind: KindUser, Text: "input"}, {TurnID: "current", Kind: "done", Text: final}},
		{{Kind: "done", Text: "earlier response"}, {Kind: "tool_result", Text: "private result"}},
		{{Kind: "done", Text: "private result", SuppressCompletion: true}},
	} {
		got := predictionInput(events, "current", "input", final)
		if !strings.HasSuffix(got, final) || strings.Count(got, "data ") != 100 ||
			strings.Count(got, "Human: input") != 1 || strings.Contains(got, "private result") {
			t.Fatalf("answer must appear in full exactly once, input tail = %q", tailRunes(got, 90))
		}
	}
}

// When an automatic turn lacks a user event, its internal cue must not
// acquire the Human label just because we now reserve the latest exchange.
func TestNextStepDoesNotAttributeAnAutomaticCueToTheHuman(t *testing.T) {
	original := predictionGenerate
	t.Cleanup(func() { predictionGenerate = original })
	inputs := make(chan string, 2)
	predictionGenerate = func(_ context.Context, _ model.BaseChatModel, msgs []*schema.Message) (*schema.Message, error) {
		inputs <- msgs[1].Content
		return schema.AssistantMessage("Check dates", nil), nil
	}
	e := newTestEngine(t)
	e.cfg.Swarm.ComposerPredictions = true
	e.composerPredictionsInTest.Store(true)
	for _, flags := range []store.Turn{{ScheduleContinue: true}, {GoalContinue: true}} {
		thread, err := e.CreateThread("", "", "")
		if err != nil {
			t.Fatal(err)
		}
		turn := mustStoredTurn(t, e, thread.ID, flags)
		if err := e.store.FinishTurn(turn.ID, store.TurnDone, "Latest answer", ""); err != nil {
			t.Fatal(err)
		}
		e.scheduleComposerPrediction(thread.ID, turn, store.TurnDone, false, false, "Latest answer")
		waitForPrediction(t, e, turn.ID)
		if got := <-inputs; got != "Assistant: Latest answer" {
			t.Errorf("automatic input = %q", got)
		}
	}
	if !e.predictions.stop(5 * time.Second) {
		t.Fatal("prediction calls still running")
	}
}

func TestNextStepPrioritizesExplicitOptionsOnly(t *testing.T) {
	const raw = "Compare costs\nCheck dates\nReview the layout"
	defaults := strings.Split(raw, "\n")
	for _, tc := range []struct {
		name, answer, model string
		want                []string
	}{
		{"inline alternatives", "概要。\n\n**下一步**：**看表格**、看折线图，还是看地图？", raw, []string{"看表格", "看折线图", "看地图"}},
		{"list in order", "### Next steps\n\n1. **Draw a chart**\n2. Check dates\n3. Choose units\n4. Compare costs", raw, []string{"Draw a chart", "Check dates", "Choose units"}},
		{"duplicates", "下一步：\n- 汇总工时\n- 汇总工时\n- 列出空缺", "请列出空缺。\n汇总工时。\n核对表头", []string{"汇总工时", "列出空缺", "核对表头"}},
		{"combined choice", "Next step: Chart or Table?", "Chart or Table?\nCheck dates", []string{"Chart", "Table", "Check dates"}},
		{"short labels", "Next step: A or B?", "A\nCompare costs\nReview the layout", []string{"A", "B", "Compare costs"}},
		{"scope", "下一步：如果排期允许，安排复核，还是暂缓？", raw, []string{"如果排期允许，安排复核", "暂缓", "Compare costs"}},
		{"disjunction", "接下来：先排版 或 再校对？", raw, []string{"先排版", "再校对", "Compare costs"}},
		{"labelled steps", "## 下一步建议\n- 按周汇总\n- 核对总数", raw, []string{"按周汇总", "核对总数", "Compare costs"}},
		{"indented example", "    Next step: Chart or Table?", raw, defaults},
		{"colon without choice", "Next step: What kind of chart?", raw, defaults},
		{"unrelated suffix", "下一步已完成：\n- 查看库存\n- 核实单价", raw, defaults},
		{"quoted inline code", "下一步：\n- `/compact`", raw, defaults},
		{"earlier code", "```\nNext step: X or Y?\n```\nNext steps:\n* Review the layout", raw, []string{"Review the layout", "Compare costs", "Check dates"}},
		{"one explicit step", "下一步：\n- 核对合计", "核对合计\n校正单位\n检查小数位", []string{"核对合计", "校正单位", "检查小数位"}},
		{"decline", "Next step: Chart or Table?", "NONE", nil},
		{"completed list", "Results:\n- First\n- Second", raw, defaults},
		{"not closing", "下一步：\n- 按周统计\n- 按月统计\n\n这两项都已取消。", raw, defaults},
		{"past question", "上次问的是：按周，还是按月？", raw, defaults},
		{"quoted", "> Next step: Chart or Table?", raw, defaults},
		{"code", "~~~text\nNext step: Chart or Table?\n~~~", raw, defaults},
		{"unclosed code", "```\n下一步：\n- 更新目录", raw, defaults},
		{"commands", "Next steps:\n- /compact\n- /goal new target", raw, defaults},
		{"overlong option", "Next steps:\n- " + strings.Repeat("字", predictionMaxRunes+1), raw, defaults},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := prioritizePredictionChoices(tc.answer, sanitizePredictions(tc.model)); !slices.Equal(got, tc.want) {
				t.Errorf("chips = %q, want %q", got, tc.want)
			}
		})
	}
}
