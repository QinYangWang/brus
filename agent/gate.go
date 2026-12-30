package agent

import "context"

// GateDecision is the outcome returned by a BeforeToolCall gate.
type GateDecision string

const (
	GateAllow GateDecision = "allow"
	GateAsk   GateDecision = "ask"
	GateBlock GateDecision = "block"
)

// ToolGateInput describes a pending tool call before execution.
type ToolGateInput struct {
	UserIntent string
	ToolName   string
	Arguments  string
	Workspace  string
	Policy     Policy
}

// ToolGateResult carries the decision, optional risk score (0..1), reason,
// and rule source (e.g. "protected-path", "judge").
type ToolGateResult struct {
	Decision GateDecision `json:"decision"`
	Risk     float64      `json:"risk,omitempty"`
	Reason   string       `json:"reason,omitempty"`
	Source   string       `json:"source,omitempty"`
}

// ToolGate inspects a tool call before execution and returns allow, ask, or block.
type ToolGate func(ctx context.Context, in ToolGateInput) ToolGateResult

// ChainGates runs gates sequentially. The first GateBlock or GateAsk stops
// evaluation and returns immediately; otherwise the last informative GateAllow
// result is returned.
func ChainGates(gates ...ToolGate) ToolGate {
	var active []ToolGate
	for _, g := range gates {
		if g != nil {
			active = append(active, g)
		}
	}
	if len(active) == 0 {
		return nil
	}
	return func(ctx context.Context, in ToolGateInput) ToolGateResult {
		last := ToolGateResult{Decision: GateAllow}
		for _, g := range active {
			res := g(ctx, in)
			if res.Decision == "" {
				res.Decision = GateAllow
			}
			if res.Decision == GateBlock || res.Decision == GateAsk {
				return res
			}
			if res.Source != "" || res.Reason != "" || res.Risk > 0 {
				last = res
			}
		}
		return last
	}
}
