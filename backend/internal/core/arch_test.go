package core_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestCoreLayerHasNoForbiddenImports statically enforces AGENTS.md:
// internal/core must never import internal/adapter, internal/delivery, or infrastructure SDKs.
func TestCoreLayerHasNoForbiddenImports(t *testing.T) {
	forbidden := []string{
		"github.com/AspirinMX/dot/internal/adapter",
		"github.com/AspirinMX/dot/internal/delivery",
		"github.com/AspirinMX/dot/internal/app",
		"github.com/jackc/pgx",
		"github.com/redis/go-redis",
		"github.com/gin-gonic/gin",
		"go.temporal.io/sdk",
		"github.com/aws/aws-sdk-go-v2",
		"github.com/coder/websocket",
	}

	root := "."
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
		t.Fatalf("walk core dir: %v", err)
	}
}
