package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

func TestDesktopPeerDelegateDoesNotInheritGeneralToolsOrPlanWrites(t *testing.T) {
	e := desktopPeerTestEngine(t)
	set, err := tools.Build(t.Context(), e.cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := swarm.NewRegistry()
	turn := &store.Turn{ID: "turn", ThreadID: "thread"}
	if e.desktopPeerDelegate(turn, false, reg, set) != nil {
		t.Fatal("unwired engine offered a desktop specialist")
	}
	e.SetDesktopPeerTool(func(received *store.Turn, _ bool) tool.BaseTool {
		if received != turn {
			t.Fatalf("peer tool received the wrong turn: %v", received)
		}
		return desktopPeerProbeTool{}
	})
	if e.desktopPeerDelegate(turn, false, reg, set) != nil {
		t.Fatal("engine offered a desktop specialist without a model")
	}
	reg.ModelBuilder = func(string, string) model.BaseChatModel {
		t.Fatal("advertising the specialist created a model before delegation")
		return nil
	}
	for _, tc := range []struct {
		name     string
		planning bool
		want     []string
	}{
		{name: "execute", want: []string{"desktop_peer", "read", "write", "edit"}},
		{name: "plan", planning: true, want: []string{"desktop_peer", "read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := e.desktopPeerDelegate(turn, tc.planning, reg, set).(*desktopPeerDelegate)
			info, err := d.Info(t.Context())
			if err != nil || info.Name != desktopPeerDelegateName || strings.Contains(info.Desc, "desktop_peer") {
				t.Fatalf("manager received a peer operation description: %#v, %v", info, err)
			}
			var names []string
			for _, base := range d.tools {
				info, err := base.Info(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				names = append(names, info.Name)
			}
			slices.Sort(names)
			slices.Sort(tc.want)
			if !slices.Equal(names, tc.want) {
				t.Fatalf("child tools = %v, want %v", names, tc.want)
			}
		})
	}
	d := e.desktopPeerDelegate(turn, false, reg, set).(tool.InvokableTool)
	disabled := false
	if err := e.cfg.Update(func(cfg *config.Config) error {
		cfg.Remote.PeersEnabled = &disabled
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if e.toolOfferAllowed(desktopPeerDelegateName) || e.desktopPeerDelegate(turn, false, reg, set) != nil {
		t.Fatal("disabled account still offers a desktop specialist")
	}
	got, err := d.InvokableRun(t.Context(), `{"request":"find the remote task"}`)
	if err != nil || !strings.Contains(got, `"code":"disabled"`) {
		t.Fatalf("stale manager offer invoked the child: %q, %v", got, err)
	}
}

func TestDesktopPeerDelegateReturnsOnlyBoundedFinalOutput(t *testing.T) {
	e := desktopPeerTestEngine(t)
	d := &desktopPeerDelegate{engine: e, turnID: "turn"}
	for _, args := range []string{`{`, `{}`, `{"request":" "}`, `{"request":"` + strings.Repeat("a", desktopPeerMaxBrief+1) + `"}`} {
		got, err := d.InvokableRun(t.Context(), args)
		if err != nil || !strings.Contains(got, `"code":"bad_request"`) {
			t.Fatalf("invalid brief executed a child: %q, %v", got, err)
		}
	}
	for _, tc := range []struct {
		name string
		m    model.BaseChatModel
		want string
	}{
		{name: "report bound", m: &chunkStreamModel{parts: []string{strings.Repeat("汉", desktopPeerMaxResult), "raw-tail"}}, want: strings.Repeat("汉", desktopPeerMaxResult) + " …"},
		{name: "empty report", m: &chunkStreamModel{parts: []string{" "}}, want: `"code":"missing_result"`},
		{name: "provider failure", m: errStreamModel{err: errors.New("private provider payload")}, want: `"code":"specialist_failed"`},
		{name: "iteration limit", m: errStreamModel{err: adk.ErrExceedMaxIterations}, want: `"code":"iteration_limit"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d.build = func(role, id string) model.BaseChatModel {
				if role != desktopPeerDelegateName || id != desktopPeerDelegateName {
					t.Fatalf("child model is attributed to %q/%q", role, id)
				}
				return tc.m
			}
			got, err := d.InvokableRun(t.Context(), `{"request":"find the remote task"}`)
			if err != nil || !strings.Contains(got, tc.want) || strings.Contains(got, "raw-tail") || strings.Contains(got, "private provider payload") {
				t.Fatalf("manager result = %.120q, error = %v", got, err)
			}
		})
	}
}

func TestDesktopPeerDelegateKeepsCancellationAttachedToItsCaller(t *testing.T) {
	e := desktopPeerTestEngine(t)
	d := &desktopPeerDelegate{engine: e, build: func(string, string) model.BaseChatModel {
		return hangUntilCancelModel{}
	}}
	if err := e.cfg.Update(func(cfg *config.Config) error {
		cfg.Swarm.AgentTimeoutSeconds = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := d.InvokableRun(t.Context(), `{"request":"inspect the peer task"}`)
	if err != nil || !strings.Contains(got, `"code":"timeout"`) {
		t.Fatalf("watchdog result = %q, error = %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err = d.InvokableRun(ctx, `{"request":"inspect the peer task"}`)
	if got != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("caller cancellation was reported as work: %q, %v", got, err)
	}
}

func desktopPeerTestEngine(t *testing.T) *Engine {
	t.Helper()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const origin, token = "https://account.example", "synthetic-peer-token"
	cfg.Remote.AuthMode, cfg.Remote.HubURL = config.RemoteAuthAccount, origin
	receipt, err := cfg.StageRemoteToken(token, origin, "synthetic-device-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ActivateRemoteToken(receipt, config.RemoteCredential{
		Token: token, Origin: origin, Authorized: true, HostID: "device", UserID: "owner",
	}); err != nil {
		t.Fatal(err)
	}
	return &Engine{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

type desktopPeerProbeTool struct{}

func (desktopPeerProbeTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: "desktop_peer"}, nil
}
