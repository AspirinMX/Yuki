package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AspirinMX/yuki/internal/app"
)

func main() {
	os.Exit(run())
}

func run() int {
	fs := flag.NewFlagSet("pipeline", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	reindex := fs.Bool("reindex", false, "scan PostgreSQL and rebuild Elasticsearch indices, then exit")
	userID := fs.String("user-id", "", "optional user UUID filter for --reindex")
	dropLegacy := fs.Bool("drop-legacy-archive", false, "delete the retired yuki_archive_v1 index before indexing")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "pipeline does not accept positional arguments")
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := app.LoadConfig()
	if err != nil {
		slog.Error("load config failed", "error", err)
		return 1
	}
	if err := app.RunPipeline(ctx, cfg, app.PipelineOptions{
		Reindex:           *reindex,
		UserID:            *userID,
		DropLegacyArchive: *dropLegacy,
	}); err != nil {
		slog.Error("yuki pipeline failed", "error", err)
		return 1
	}
	return 0
}
