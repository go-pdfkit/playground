package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ⛔ A tag moves: `actions/checkout@v7` is whatever its owner points v7 at
// today. Every `uses:` in every workflow names a 40-character commit.
func TestEveryWorkflowActionIsPinnedByCommit(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(".github", "workflows", "*.y*ml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow files found: %v", err)
	}
	pinned := regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}(\s+#.*)?$`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			_, ref, ok := strings.Cut(line, "uses:")
			if !ok || strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			ref = strings.TrimSpace(ref)
			if strings.HasPrefix(ref, "./") {
				continue
			}
			if !pinned.MatchString(ref) {
				t.Errorf("%s:%d: %q is not pinned by a 40-character commit", f, i+1, ref)
			}
		}
	}
}
