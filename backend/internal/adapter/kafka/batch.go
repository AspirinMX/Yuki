package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// consumeBatches keeps the consumer on the same batch until it can commit or returns
// an error to its supervisor. A later poll must never commit past a failed batch.
func consumeBatches(ctx context.Context, client *kgo.Client, logger *slog.Logger, size int, window time.Duration, process func(context.Context, []*kgo.Record) error) error {
	for ctx.Err() == nil {
		fetchCtx, cancel := context.WithTimeout(ctx, window)
		fetches := client.PollRecords(fetchCtx, size)
		cancel()
		for _, fe := range fetches.Errors() {
			if !errors.Is(fe.Err, context.DeadlineExceeded) && !errors.Is(fe.Err, context.Canceled) {
				logger.Warn("kafka fetch failed", "topic", fe.Topic, "partition", fe.Partition, "error", fe.Err)
			}
		}
		records := fetches.Records()
		var err error
		if len(records) > 0 {
			batchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			err = process(batchCtx, records)
			if err == nil {
				if commitErr := client.CommitRecords(batchCtx, records...); commitErr != nil {
					err = fmt.Errorf("commit kafka batch: %w", commitErr)
				}
			}
			cancel()
		}
		client.AllowRebalance()
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
