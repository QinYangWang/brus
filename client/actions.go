package client

import (
	"context"
	"github.com/QinYangWang/brus/durable"
)

type SessionActions interface {
	SessionAction(context.Context, string, durable.SessionActionRequest) (durable.SessionActionResult, error)
}

type QueueClient interface {
	QueuedInput(context.Context, string, durable.QueueRequest) ([]durable.Submission, error)
}

func (r Remote) SessionAction(ctx context.Context, id string, req durable.SessionActionRequest) (v durable.SessionActionResult, err error) {
	err = r.do(ctx, "sessions/"+id+"/action", req, &v)
	return
}
func (r Remote) QueuedInput(ctx context.Context, id string, req durable.QueueRequest) (v []durable.Submission, err error) {
	err = r.do(ctx, "sessions/"+id+"/queue", req, &v)
	return
}
