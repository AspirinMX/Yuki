package temporal

import (
	"context"
	"fmt"
	"log/slog"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/log"
)

// Client wraps the Temporal SDK client for outbound workflow signaling and schedule management.
type Client struct {
	SDK       client.Client
	TaskQueue string
}

// Dial connects to the Temporal server.
func Dial(address, namespace, taskQueue string, logger *slog.Logger) (*Client, error) {
	opts := client.Options{
		HostPort:  address,
		Namespace: namespace,
	}
	if logger != nil {
		opts.Logger = log.NewStructuredLogger(logger)
	}
	c, err := client.Dial(opts)
	if err != nil {
		return nil, fmt.Errorf("dial temporal %q: %w", address, err)
	}
	return &Client{
		SDK:       c,
		TaskQueue: taskQueue,
	}, nil
}

// Ping checks Temporal gRPC health.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.SDK == nil {
		return fmt.Errorf("temporal client is nil")
	}
	_, err := c.SDK.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

// Close releases Temporal client resources.
func (c *Client) Close() {
	if c != nil && c.SDK != nil {
		c.SDK.Close()
	}
}
