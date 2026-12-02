package core_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestArchitectureLayerBoundaries statically enforces AGENTS.md:
//   - internal/core must never import internal/adapter, internal/delivery, internal/app, or infrastructure SDKs.
//   - internal/adapter must never import internal/delivery.
func TestArchitectureLayerBoundaries(t *testing.T) {
	coreForbidden := []string{
		"github.com/AspirinMX/yuki/internal/adapter",
		"github.com/AspirinMX/yuki/internal/delivery",
		"github.com/AspirinMX/yuki/internal/app",
		"github.com/jackc/pgx",
		"github.com/redis/go-redis",
		"github.com/gin-gonic/gin",
		"go.temporal.io/sdk",
		"github.com/aws/aws-sdk-go-v2",
		"github.com/coder/websocket",
		"github.com/openai/openai-go",
		"github.com/elastic/go-elasticsearch",
		"github.com/twmb/franz-go",
		"github.com/modelcontextprotocol/go-sdk",
		"github.com/creack/pty",
		"github.com/ClickHouse/clickhouse-go",
		"google.golang.org/grpc",
	}
	checkImports(t, ".", coreForbidden)

	adapterForbidden := []string{
		"github.com/AspirinMX/yuki/internal/delivery",
		"github.com/AspirinMX/yuki/internal/app",
	}
	checkImports(t, "../adapter", adapterForbidden)
}

func checkImports(t *testing.T, root string, forbidden []string) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", path, parseErr)
		}
		for _, imp := range file.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if strings.HasPrefix(impPath, bad) {
					t.Errorf("architecture boundary violation: %s imports forbidden package %q", path, impPath)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}
