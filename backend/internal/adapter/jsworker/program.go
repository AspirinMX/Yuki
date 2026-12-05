package jsworker

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"google.golang.org/grpc/metadata"

	pb "github.com/AspirinMX/yuki/internal/adapter/jsworker/pb"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
)

const parallelProgramReads = 4

func (c *Client) ExecuteProgram(ctx context.Context, in codeexec.Request, program codeexec.Program) (codeexec.Result, error) {
	if len(program.Tools) > 0 && program.Call == nil {
		return codeexec.Result{}, fmt.Errorf("program tool handler is required")
	}
	timeout := in.Timeout
	if timeout <= 0 {
		timeout = codeexec.DefaultTimeout
	}
	callCtx, stop := context.WithTimeout(ctx, timeout+2*time.Second)
	defer stop()
	callCtx, cancel := context.WithCancelCause(callCtx)
	defer cancel(nil)
	toolCtx, stopTools := context.WithTimeout(callCtx, timeout)
	defer stopTools()
	callCtx = metadata.AppendToOutgoingContext(callCtx, "authorization", "Bearer "+c.token)
	stream, err := c.client.ExecuteProgram(callCtx)
	if err != nil {
		return codeexec.Result{}, fmt.Errorf("open JS program stream: %w", err)
	}
	start := &pb.ProgramStart{
		Execution: &pb.ExecuteRequest{
			RequestId: in.RequestID, UserId: in.UserID, AssistantId: in.AssistantID,
			Description: in.Description, Code: in.Code, TimeoutMs: uint32(timeout.Milliseconds()),
		},
		ToolNames: slices.Sorted(maps.Keys(program.Tools)),
	}
	if err := stream.Send(&pb.ProgramInput{Message: &pb.ProgramInput_Start{Start: start}}); err != nil {
		return codeexec.Result{}, fmt.Errorf("start JS program: %w", err)
	}

	var reads sync.WaitGroup
	readSlots := make(chan struct{}, parallelProgramReads)
	defer func() {
		stopTools()
		reads.Wait()
	}()
	var sendMu sync.Mutex
	bytesLeft := codeexec.MaxProgramResultBytes
	respond := func(call *pb.ProgramToolCall) {
		value, err := program.Call(toolCtx, call.CallId, call.Name, json.RawMessage(call.ArgumentsJson))
		sendMu.Lock()
		defer sendMu.Unlock()
		reply := &pb.ProgramToolResult{CallId: call.CallId}
		switch {
		case err != nil:
			reply.Error = err.Error()
			if len(reply.Error) > 4096 {
				reply.Error = "Tool failed with an oversized error message"
			}
		case len(value) > codeexec.MaxToolResultBytes || len(value) > bytesLeft:
			reply.Error = "Tool output exceeds the program result limit"
		default:
			reply.ValueJson = string(value)
			bytesLeft -= len(value)
		}
		if err := stream.Send(&pb.ProgramInput{Message: &pb.ProgramInput_ToolResult{ToolResult: reply}}); err != nil {
			cancel(fmt.Errorf("return program tool result: %w", err))
		}
	}

	for index := uint32(1); ; {
		message, err := stream.Recv()
		if err != nil {
			if cause := context.Cause(callCtx); cause != nil {
				return codeexec.Result{}, cause
			}
			return codeexec.Result{}, fmt.Errorf("receive JS program output: %w", err)
		}
		if result := message.GetResult(); result != nil {
			return executionResult(result), nil
		}
		call := message.GetToolCall()
		if call == nil || call.CallId != index || index > codeexec.MaxProgramCalls {
			return codeexec.Result{}, fmt.Errorf("invalid tool call sequence from JS worker")
		}
		index++
		readOnly, allowed := program.Tools[call.Name]
		if !allowed || len(call.ArgumentsJson) > codeexec.MaxCodeBytes {
			return codeexec.Result{}, fmt.Errorf("invalid tool call from JS worker")
		}
		if !readOnly {
			reads.Wait()
			respond(call)
			continue
		}
		select {
		case readSlots <- struct{}{}:
		case <-callCtx.Done():
			return codeexec.Result{}, context.Cause(callCtx)
		}
		reads.Go(func() {
			defer func() { <-readSlots }()
			respond(call)
		})
	}
}

var _ codeexec.ProgramExecutor = (*Client)(nil)
