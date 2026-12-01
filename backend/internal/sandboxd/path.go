package sandboxd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveSafePath anchors a user/agent-supplied path strictly within workspaceRoot and
// defeats both lexical ".." escapes and symlink traversal escapes via EvalSymlinks.
func ResolveSafePath(workspaceRoot, reqPath string) (string, error) {
	absRoot, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	if evalRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = evalRoot
	}

	cleaned := strings.TrimSpace(reqPath)
	if cleaned == "" || cleaned == "." {
		return absRoot, nil
	}

	var candidate string
	if filepath.IsAbs(cleaned) {
		candidate = filepath.Clean(cleaned)
	} else {
		candidate = filepath.Join(absRoot, cleaned)
	}
	candidate, err = filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}

	if !isWithinRoot(absRoot, candidate) {
		return "", fmt.Errorf("path %q escapes workspace root", reqPath)
	}

	// Walk upward until we hit an existing filesystem component and verify symlinks stay within root.
	check := candidate
	var suffix []string
	for {
		if _, err := os.Lstat(check); err == nil {
			realCheck, evalErr := filepath.EvalSymlinks(check)
			if evalErr != nil {
				return "", fmt.Errorf("evaluate symlinks for %q: %w", reqPath, evalErr)
			}
			if !isWithinRoot(absRoot, realCheck) {
				return "", fmt.Errorf("path %q traverses symlink outside workspace root", reqPath)
			}
			parts := append([]string{realCheck}, suffix...)
			finalPath := filepath.Join(parts...)
			if !isWithinRoot(absRoot, finalPath) {
				return "", fmt.Errorf("resolved path %q escapes workspace root", reqPath)
			}
			return finalPath, nil
		}
		parent := filepath.Dir(check)
		if parent == check {
			return "", fmt.Errorf("path %q has no existing ancestor", reqPath)
		}
		suffix = append([]string{filepath.Base(check)}, suffix...)
		check = parent
	}
}

func isWithinRoot(root, target string) bool {
	if target == root {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
