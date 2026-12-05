package jsworker

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"

	pb "github.com/AspirinMX/yuki/internal/adapter/jsworker/pb"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
)

type fakeWorker struct {
	pb.UnimplementedJSWorkerServer
}

func (f *fakeWorker) Execute(ctx context.Context, req *pb.ExecuteRequest) (*pb.ExecuteResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	if md.Get("authorization")[0] != "Bearer test-token" {
		return nil, context.Canceled
	}
	return &pb.ExecuteResponse{
		Ok:         true,
		ResultJson: `{"echo":` + req.GetCode() + `}`,
		Logs:       []string{"[log] ok"},
		DurationMs: 3,
	}, nil
}

func TestClientExecutesOverGRPC(t *testing.T) {
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	pb.RegisterJSWorkerServer(server, &fakeWorker{})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	client := &Client{
		conn:   conn,
		client: pb.NewJSWorkerClient(conn),
		token:  "test-token",
	}
	out, err := client.Execute(context.Background(), codeexec.Request{
		RequestID: "req-1",
		Code:      `"hello"`,
		Timeout:   time.Second,
	})
	require.NoError(t, err)
	require.True(t, out.OK)
	require.Equal(t, `{"echo":"hello"}`, out.ResultJSON)
	require.Equal(t, []string{"[log] ok"}, out.Logs)
}

func TestWorkerStandardModules(t *testing.T) {
	addr := os.Getenv("YUKI_TEST_JS_WORKER_ADDR")
	if addr == "" {
		t.Skip("YUKI_TEST_JS_WORKER_ADDR is unset")
	}
	client, err := NewClient(Config{
		Address: addr,
		Token:   os.Getenv("YUKI_TEST_JS_WORKER_TOKEN"),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	run := func(code string, timeout time.Duration) codeexec.Result {
		t.Helper()
		out, err := client.Execute(t.Context(), codeexec.Request{Code: code, Timeout: timeout})
		require.NoError(t, err)
		return out
	}

	code := `
import { groupBy } from "lodash";
import { format, parseISO } from "date-fns";
import Decimal from "decimal.js";
import { XMLParser } from "fast-xml-parser";
import Papa, { unparse } from "papaparse";
import { satisfies } from "semver";
import { parse as toml } from "smol-toml";
import YAML from "yaml";
import { z } from "zod";
import { createHash, randomBytes } from "node:crypto";
import { Buffer } from "node:buffer";
import { gzipSync, gunzipSync } from "node:zlib";
import { format as formatText } from "node:util";
import { URL } from "node:url";

const utf8 = new TextEncoder().encode("你好");
const shortBuffer = new Uint8Array(4);
const { read, written } = new TextEncoder().encodeInto("你好", shortBuffer);
const digest = Buffer.from(await crypto.subtle.digest("SHA-256", utf8)).toString("hex");
const csv = unparse([["name", "text"], ["你好", 'one,"two"\nthree']]);
const rows = Papa.parse(csv, { header: true }).data;
console.log("bundled modules loaded");
export default {
  groups: groupBy([1, 2, 3], n => n % 2),
  date: format(parseISO("2025-12-23"), "yyyy-MM-dd"),
  sum: new Decimal("0.1").plus("0.2").toString(),
  xml: new XMLParser().parse("<test>文本</test>").test,
  row: z.object({ name: z.string(), text: z.string() }).parse(rows[0]),
  semver: satisfies("1.2.3", "^1"),
  toml: toml("count = 7").count,
  yaml: YAML.parse("count: 8").count,
  sameHash: digest === createHash("sha256").update(utf8).digest("hex"),
  randomLength: randomBytes(8).length,
  decoded: new TextDecoder().decode(gunzipSync(gzipSync(utf8))),
  write: [read, written],
  util: formatText("%s %d", "word", 3),
  url: new URL("https://example.org/path").pathname,
};
`
	out := run(code, 5*time.Second)
	require.True(t, out.OK, out.Error)
	require.JSONEq(t, `{
		"groups":{"0":[2],"1":[1,3]}, "date":"2025-12-23", "sum":"0.3",
		"xml":"文本", "row":{"name":"你好","text":"one,\"two\"\nthree"},
		"semver":true, "toml":7, "yaml":8, "sameHash":true, "randomLength":8,
		"decoded":"你好", "write":[1,3], "util":"word 3", "url":"/path"
	}`, out.ResultJSON)
	require.Contains(t, out.Logs, "[log] bundled modules loaded")

	for _, code := range []string{
		`import "node:fs";`,
		`export { readFile } from "node:fs/promises";`,
		`const moduleName = "node:fs"; await import(moduleName);`,
		`await import("node:child_process");`,
		`await import("ext:core/mod.js");`,
		`await import("file:///dev/null");`,
		`await import("https://example.invalid/module.js");`,
	} {
		out := run(code, 5*time.Second)
		require.False(t, out.OK, code)
		require.NotEmpty(t, out.Error, code)
		require.False(t, out.TimedOut, code)
	}
	out = run(`import "node:crypto";
export default [typeof Deno, typeof process, typeof fetch, typeof Worker];`, 5*time.Second)
	require.True(t, out.OK, out.Error)
	require.JSONEq(t, `["undefined","undefined","undefined","undefined"]`, out.ResultJSON)

	out = run(`import { pbkdf2Sync } from "node:crypto";
export default pbkdf2Sync("input", "salt", 1000000000, 32, "sha256");`, 3*time.Second)
	require.True(t, out.TimedOut, out.Error)
	out = run(`const allocations = []; while (true) allocations.push(Array.from({length: 65536}, () => ({})));`, 10*time.Second)
	require.True(t, out.MemoryExceeded, out.Error)
	result, err := tools.NewRunCodeTool(codeexec.NewService(client)).Execute(
		t.Context(), agent.ToolExecContext{},
		json.RawMessage(`{"code":"export default Promise.resolve(42);","timeout_ms":5000}`),
	)
	require.NoError(t, err)
	require.False(t, result.IsError, result.Output)
	var output struct {
		Result json.RawMessage `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(result.Output), &output))
	require.JSONEq(t, "42", string(output.Result))
}

func TestWorkerProgramToolCalls(t *testing.T) {
	addr := os.Getenv("YUKI_TEST_JS_WORKER_ADDR")
	if addr == "" {
		t.Skip("YUKI_TEST_JS_WORKER_ADDR is unset")
	}
	client, err := NewClient(Config{Address: addr, Token: os.Getenv("YUKI_TEST_JS_WORKER_TOKEN")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	var mu sync.Mutex
	var writes []uint32
	secondRead := make(chan struct{})
	program := codeexec.Program{
		Tools: map[string]bool{"lookup": true, "save": false, "denied": false},
		Call: func(ctx context.Context, index uint32, name string, args json.RawMessage) (json.RawMessage, error) {
			switch name {
			case "lookup":
				if index == 1 {
					select {
					case <-secondRead:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				} else {
					close(secondRead)
				}
				return args, nil
			case "save":
				mu.Lock()
				writes = append(writes, index)
				mu.Unlock()
				return args, nil
			case "denied":
				return nil, fmt.Errorf("blocked by review policy")
			default:
				return nil, fmt.Errorf("unexpected tool: %s", name)
			}
		},
	}
	out, err := client.ExecuteProgram(t.Context(), codeexec.Request{Timeout: 8 * time.Second, Code: `
const [a, b] = await Promise.all([tools.lookup({ value: 1 }), tools.lookup({ value: 2 })]);
const saves = await Promise.all([tools.save(a), tools.save(b)]);
const rejected = await tools.denied({}).then(() => false, err => err.message.includes("blocked by review"));
export default { saves, rejected, restricted: typeof Deno === "undefined" && typeof tools.run_code === "undefined" };
`}, program)
	require.NoError(t, err)
	require.True(t, out.OK, out.Error)
	require.JSONEq(t, `{"saves":[{"value":1},{"value":2}],"rejected":true,"restricted":true}`, out.ResultJSON)
	require.Equal(t, []uint32{3, 4}, writes)

	out, err = client.ExecuteProgram(t.Context(), codeexec.Request{Timeout: 5 * time.Second, Code: `
await tools.run_code({ code: "export default 0" });
`}, codeexec.Program{Tools: map[string]bool{}})
	require.NoError(t, err)
	require.False(t, out.OK)
	require.Contains(t, out.Error, "run_code")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out, err = client.ExecuteProgram(ctx, codeexec.Request{Timeout: 8 * time.Second, Code: `await tools.lookup({});`}, codeexec.Program{
		Tools: map[string]bool{"lookup": true},
		Call: func(toolCtx context.Context, _ uint32, _ string, _ json.RawMessage) (json.RawMessage, error) {
			cancel()
			<-toolCtx.Done()
			return nil, toolCtx.Err()
		},
	})
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, out.OK)
}
