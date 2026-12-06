package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/AspirinMX/yuki/internal/core/chat"
)

func startMessageDispatch(ctx context.Context, queue chat.MessageDispatchQueue, signaler chat.MessageSignaler, logger *slog.Logger) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			attempt, stop := context.WithTimeout(ctx, 5*time.Second)
			claimed, err := chat.DispatchNextMessage(attempt, queue, signaler)
			stop()
			if err != nil && ctx.Err() == nil {
				logger.Warn("dispatch pending user message", "error", err)
			}
			if !claimed {
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
