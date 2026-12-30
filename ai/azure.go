package ai

import (
	"context"
)

type Azure struct {
	Chat Chat
}

func (p Azure) Stream(ctx context.Context, q Request, emit Emit) (Result, error) {
	chat := p.Chat
	chat.authMode = chatAuthAzure
	return Responses{Chat: chat}.Stream(ctx, q, emit)
}
