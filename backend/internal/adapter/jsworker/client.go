package jsworker

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	pb "github.com/AspirinMX/yuki/internal/adapter/jsworker/pb"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
)

// Config configures the gRPC client for the independent Rust JS worker.
type Config struct {
	Address string
	Token   string
}

// Client calls the yuki-js-worker Execute RPC.
type Client struct {
	conn   *grpc.ClientConn
	client pb.JSWorkerClient
	token  string
}

func NewClient(cfg Config) (*Client, error) {
	address := strings.TrimSpace(cfg.Address)
	if address == "" {
		return nil, fmt.Errorf("JS worker address is required")
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, fmt.Errorf("JS worker token is required")
	}
	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(4<<20)),
	)
	if err != nil {
		return nil, fmt.Errorf("connect JS worker: %w", err)
	}
	return &Client{
		conn:   conn,
		client: pb.NewJSWorkerClient(conn),
		token:  token,
	}, nil
}

func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// Execute runs one JavaScript program and waits for its result.
func (c *Client) Execute(ctx context.Context, in codeexec.Request) (codeexec.Result, error) {
	timeout := in.Timeout
	if timeout <= 0 {
		timeout = codeexec.DefaultTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
	defer cancel()
	callCtx = metadata.AppendToOutgoingContext(callCtx, "authorization", "Bearer "+c.token)

	resp, err := c.client.Execute(callCtx, &pb.ExecuteRequest{
		RequestId:   in.RequestID,
		UserId:      in.UserID,
		AssistantId: in.AssistantID,
		Description: in.Description,
		Code:        in.Code,
		TimeoutMs:   uint32(timeout.Milliseconds()),
	})
	if err != nil {
		return codeexec.Result{}, fmt.Errorf("JS worker execute: %w", err)
	}
	return executionResult(resp), nil
}

func executionResult(resp *pb.ExecuteResponse) codeexec.Result {
	return codeexec.Result{
		OK:             resp.GetOk(),
		ResultJSON:     resp.GetResultJson(),
		Logs:           resp.GetLogs(),
		Error:          resp.GetError(),
		TimedOut:       resp.GetTimedOut(),
		MemoryExceeded: resp.GetMemoryExceeded(),
		DurationMS:     resp.GetDurationMs(),
	}
}

var _ codeexec.Executor = (*Client)(nil)
