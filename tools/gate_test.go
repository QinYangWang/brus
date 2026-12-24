package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QinYangWang/brus/agent"
)

func TestProtectedPathsGate(t *testing.T) {
	gate := ProtectedPathsGate("config/prod*.yaml")
	cases := []struct {
		tool string
		path string
		want agent.GateDecision
	}{
		{"write", ".git/config", agent.GateBlock},
		{"edit", ".git/hooks/pre-commit", agent.GateBlock},
		{"write", ".brus/SYSTEM.md", agent.GateBlock},
		{"write", "providers.secrets", agent.GateBlock},
		{"edit", "keys/id_ed25519", agent.GateBlock},
		{"write", ".env", agent.GateAsk},
		{"edit", "sub/.env.local", agent.GateAsk},
		{"write", ".env.example", agent.GateAllow},
		{"write", "config/prod-db.yaml", agent.GateAsk},
		{"write", "internal/main.go", agent.GateAllow},
		{"read", ".git/config", agent.GateAllow},
	}
	for _, tc := range cases {
		raw, _ := json.Marshal(map[string]string{"path": tc.path})
		res := gate(t.Context(), agent.ToolGateInput{ToolName: tc.tool, Arguments: string(raw)})
		if res.Decision != tc.want {
			t.Fatalf("%s %s: got %q (%q), want %q", tc.tool, tc.path, res.Decision, res.Reason, tc.want)
		}
	}
}

type fakeJudge struct {
	calls atomic.Int32
	fn    func(context.Context, agent.ToolGateInput) (agent.ToolGateResult, error)
}

func (f *fakeJudge) Judge(ctx context.Context, in agent.ToolGateInput) (agent.ToolGateResult, error) {
	f.calls.Add(1)
	return f.fn(ctx, in)
}

func TestNewJudgeGateBehavior(t *testing.T) {
	// 1. Read-only safe tools bypass judge completely.
	fj := &fakeJudge{fn: func(context.Context, agent.ToolGateInput) (agent.ToolGateResult, error) {
		return agent.ToolGateResult{Decision: agent.GateAllow, Risk: 0.1, Reason: "safe"}, nil
	}}
	g := NewJudgeGate(fj, JudgeGateOptions{Timeout: 200 * time.Millisecond, MaxAutoAllowRisk: 0.35})
	if res := g(t.Context(), agent.ToolGateInput{ToolName: "read", Arguments: `{"path":"a.go"}`}); res.Decision != agent.GateAllow {
		t.Fatalf("read fast-path failed: %+v", res)
	}
	if SandboxAvailable() {
		if res := g(t.Context(), agent.ToolGateInput{ToolName: "shell", Arguments: `{"command":"git status"}`}); res.Decision != agent.GateAllow {
			t.Fatalf("readonly shell fast-path failed: %+v", res)
		}
	}
	if fj.calls.Load() != 0 {
		t.Fatalf("expected 0 judge calls for fast-path, got %d", fj.calls.Load())
	}

	// 2. Cache hit avoids duplicate judge calls.
	cmd := `{"command":"rm -rf dist"}`
	r1 := g(t.Context(), agent.ToolGateInput{ToolName: "shell", Arguments: cmd})
	r2 := g(t.Context(), agent.ToolGateInput{ToolName: "shell", Arguments: cmd})
	if r1.Decision != agent.GateAllow || r2.Decision != agent.GateAllow || fj.calls.Load() != 1 {
		t.Fatalf("expected cached allow with 1 call: r1=%+v r2=%+v calls=%d", r1, r2, fj.calls.Load())
	}

	// 3. Risk >= MaxAutoAllowRisk downgrades Allow -> Ask.
	highRisk := &fakeJudge{fn: func(context.Context, agent.ToolGateInput) (agent.ToolGateResult, error) {
		return agent.ToolGateResult{Decision: agent.GateAllow, Risk: 0.6}, nil
	}}
	gRisk := NewJudgeGate(highRisk, JudgeGateOptions{MaxAutoAllowRisk: 0.35})
	if res := gRisk(t.Context(), agent.ToolGateInput{ToolName: "shell", Arguments: `{"command":"make clean"}`}); res.Decision != agent.GateAsk {
		t.Fatalf("expected high-risk allow downgraded to ask, got %+v", res)
	}

	// 4. Dangerous shell CANNOT be downgraded to Allow even if judge says allow.
	if res := g(t.Context(), agent.ToolGateInput{ToolName: "shell", Arguments: `{"command":"printf ok","bypass_sandbox":true}`}); res.Decision != agent.GateAsk {
		t.Fatalf("expected bypass_sandbox clamped to ask, got %+v", res)
	}

	// 5. Judge error/timeout fails closed to GateAsk.
	errJudge := &fakeJudge{fn: func(context.Context, agent.ToolGateInput) (agent.ToolGateResult, error) {
		return agent.ToolGateResult{}, errors.New("boom")
	}}
	gErr := NewJudgeGate(errJudge, JudgeGateOptions{})
	if res := gErr(t.Context(), agent.ToolGateInput{ToolName: "shell", Arguments: `{"command":"make test"}`}); res.Decision != agent.GateAsk || !strings.Contains(res.Reason, "unavailable") {
		t.Fatalf("expected fail-closed ask on error, got %+v", res)
	}
}

func TestOpenAICompatAndJevHTTPJudges(t *testing.T) {
	oaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + "```json\\n{\\\"decision\\\":\\\"block\\\",\\\"risk\\\":0.95,\\\"reason\\\":\\\"prompt injection\\\"}\\n```" + `"}}]}`))
	}))
	defer oaiSrv.Close()
	oai := &OpenAICompatJudge{Endpoint: oaiSrv.URL, Model: "qwen2.5-coder:1.5b", DisableThinking: true}
	res, err := oai.Judge(t.Context(), agent.ToolGateInput{UserIntent: "list files", ToolName: "shell", Arguments: `{"command":"rm -rf ."}`})
	if err != nil || res.Decision != agent.GateBlock || res.Reason != "prompt injection" {
		t.Fatalf("OpenAICompatJudge unexpected: res=%+v err=%v", res, err)
	}

	jevSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing bearer header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":"allow","risk":0.12,"reason":"aligned with intent"}`))
	}))
	defer jevSrv.Close()
	jev := &JevHTTPJudge{Endpoint: jevSrv.URL, APIKey: "test-key"}
	res, err = jev.Judge(t.Context(), agent.ToolGateInput{UserIntent: "run tests", ToolName: "shell", Arguments: `{"command":"go test ./..."}`})
	if err != nil || res.Decision != agent.GateAllow || res.Risk != 0.12 {
		t.Fatalf("JevHTTPJudge unexpected: res=%+v err=%v", res, err)
	}
}
