package desktop

import (
	"context"
	"testing"
	"time"

	"github.com/QinYangWang/brus/client"
	"github.com/QinYangWang/brus/components"
	"github.com/QinYangWang/brus/durable"
	"github.com/egoist/mygo/ui"
)

type contextUsageStubClient struct {
	client.Client
	called chan struct{}
	gotReq durable.SessionActionRequest
	gotID  string
}

func (c *contextUsageStubClient) SessionAction(_ context.Context, id string, req durable.SessionActionRequest) (durable.SessionActionResult, error) {
	c.gotID, c.gotReq = id, req
	close(c.called)
	return durable.SessionActionResult{Context: &durable.ContextUsage{
		Window: 1000000, System: 3000, Tools: 12000, User: 500, Assistant: 4000, ToolResults: 20000, Buffer: 150000,
	}}, nil
}

func TestContextMeterPropsRefreshFromSessionAction(t *testing.T) {
	sc := &contextUsageStubClient{called: make(chan struct{})}
	queue := make(chan func(), 8)
	a := &app{
		c: sc, ctx: t.Context(), dispatch: func(fn func()) { queue <- fn },
		info: durable.Info{Models: []string{"m1"}, Workspaces: []string{"demo"}},
		snap: durable.Snapshot{Session: durable.Session{ID: "s1", Workspace: "demo"}},
	}
	a.model = 0
	var props *components.ContextMeterProps
	v := ui.NewTester(func() { props = a.contextMeterProps() }, 400, 300)
	_ = v
	v.Frame()
	props.OnOpen()
	select {
	case <-sc.called:
	case <-time.After(2 * time.Second):
		t.Fatal("SessionAction not called")
	}
	select {
	case fn := <-queue:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("postUI update not queued")
	}
	data := props.DataFunc()
	if data.Window != 1000000 || data.System != 3000 || data.ToolResults != 20000 {
		t.Fatalf("context data = %+v", data)
	}
	if sc.gotID != "s1" || sc.gotReq.Action != "context" || sc.gotReq.Model != "m1" || sc.gotReq.Workspace != "demo" {
		t.Fatalf("session action request: id=%q req=%+v", sc.gotID, sc.gotReq)
	}
}
