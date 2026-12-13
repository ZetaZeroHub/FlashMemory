package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSelectedFileStaysInProject(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "src")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"in_file.go", "../out.go"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("package example"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := selectedPath(root, "./in_file.go"); err != nil || p != filepath.Join(root, "in_file.go") {
		t.Fatalf("invalid in-project file %q: %v", p, err)
	}
	if _, err := selectedPath(root, "../out.go"); err == nil {
		t.Fatal("accepted an out-of-project path")
	}
	if os.Symlink(filepath.Join(base, "out.go"), filepath.Join(root, "alias.go")) == nil {
		if _, err := selectedPath(root, "alias.go"); err == nil {
			t.Fatal("accepted a link outside project")
		}
	}
}
