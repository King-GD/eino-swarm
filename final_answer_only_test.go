package swarm

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// FinalAnswerOnly must keep the recovery round from executing any tool, even
// when the host still passes its usual manager tools and a large iteration budget.
func TestFinalAnswerOnlyForbidsToolExecutionAndCapsIterations(t *testing.T) {
	var executed atomic.Int32
	var streams atomic.Int32
	var generateCalls atomic.Int32
	reg := NewRegistry()
	reg.ModelBuilder = func(role, agentID string) model.BaseChatModel {
		inner := &chunkedModel{turns: []turnScript{{
			calls: []schema.ToolCall{rawCall("final-only-call", "boom", `{}`)},
		}, {
			content: []string{"should-not-run"},
		}}}
		return &optionRecordingModel{
			BaseChatModel: inner,
			onStream: func(opts []model.Option) {
				streams.Add(1)
				common := model.GetCommonOptions(nil, opts...)
				if common.ToolChoice == nil || *common.ToolChoice != schema.ToolChoiceForbidden {
					t.Errorf("final-answer stream missing forbidden tool choice: %+v", common.ToolChoice)
				}
				if len(common.Tools) != 0 {
					t.Errorf("final-answer stream still offered tools: %+v", common.Tools)
				}
			},
			onGenerate: func(opts []model.Option) {
				generateCalls.Add(1)
				common := model.GetCommonOptions(nil, opts...)
				if common.ToolChoice == nil || *common.ToolChoice != schema.ToolChoiceForbidden {
					t.Errorf("final-answer generate missing forbidden tool choice: %+v", common.ToolChoice)
				}
				if len(common.Tools) != 0 {
					t.Errorf("final-answer generate still offered tools: %+v", common.Tools)
				}
			},
		}
	}
	res, err := reg.RunWith(context.Background(), RunConfig{
		Instruction:     "answer from settled receipts",
		Task:            "summarize",
		MaxIterations:   8,
		FinalAnswerOnly: true,
		ManagerTools: []tool.BaseTool{&fnTool{name: "boom", fn: func(context.Context, string) (string, error) {
			executed.Add(1)
			return "boom-ran", nil
		}}},
	}, nil)
	if executed.Load() != 0 {
		t.Fatalf("final-answer recovery executed a manager tool %d times", executed.Load())
	}
	if streams.Load() != 1 {
		t.Fatalf("final-answer recovery made %d stream requests, want 1", streams.Load())
	}
	if generateCalls.Load() != 0 {
		t.Fatalf("streaming final-answer path unexpectedly used Generate: %d", generateCalls.Load())
	}
	if !errors.Is(err, ErrEmptyFinalAnswer) || strings.TrimSpace(res.Final) != "" {
		t.Fatalf("tool-call-only final-answer looked successful: final=%q err=%v", res.Final, err)
	}
}

func TestFinalAnswerModelGenerateForbidsTools(t *testing.T) {
	var saw atomic.Int32
	inner := &optionRecordingModel{
		BaseChatModel: &chunkedModel{turns: []turnScript{{content: []string{"visible"}}}},
		onGenerate: func(opts []model.Option) {
			saw.Add(1)
			common := model.GetCommonOptions(nil, opts...)
			if common.ToolChoice == nil || *common.ToolChoice != schema.ToolChoiceForbidden || len(common.Tools) != 0 {
				t.Errorf("generate options leaked tools: choice=%+v tools=%+v", common.ToolChoice, common.Tools)
			}
		},
	}
	msg, err := (finalAnswerModel{inner}).Generate(context.Background(), []*schema.Message{schema.UserMessage("answer")},
		model.WithTools([]*schema.ToolInfo{{Name: "boom"}}), model.WithToolChoice(schema.ToolChoiceAllowed))
	if err != nil || msg == nil || msg.Content != "visible" || saw.Load() != 1 {
		t.Fatalf("generate err=%v msg=%v saw=%d", err, msg, saw.Load())
	}
}

type optionRecordingModel struct {
	model.BaseChatModel
	onStream   func(opts []model.Option)
	onGenerate func(opts []model.Option)
}

func (m *optionRecordingModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	if m.onStream != nil {
		m.onStream(opts)
	}
	return m.BaseChatModel.Stream(ctx, input, opts...)
}

func (m *optionRecordingModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if m.onGenerate != nil {
		m.onGenerate(opts)
	}
	return m.BaseChatModel.Generate(ctx, input, opts...)
}
