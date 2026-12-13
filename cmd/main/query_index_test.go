package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingVectorPath(t *testing.T) {
	root := t.TempDir()
	if _, ok := existingVectorPath(root, true, false); ok {
		t.Fatal("empty project detected as indexed")
	}
	if err := os.WriteFile(filepath.Join(root, "code_index.local"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := existingVectorPath(root, true, false); ok {
		t.Fatal("legacy marker is not a Zvec index")
	}
	path := filepath.Join(root, "zvec_collections")
	if err := os.MkdirAll(filepath.Join(path, "functions"), 0700); err != nil {
		t.Fatal(err)
	}
	if got, ok := existingVectorPath(root, true, false); !ok || got != path {
		t.Fatalf("unexpected Zvec location %q", got)
	}
	if got, ok := existingVectorPath(root, false, false); !ok || got != filepath.Join(root, "code_index.local") {
		t.Fatalf("legacy index not found: %q", got)
	}
	if err := os.WriteFile(filepath.Join(root, "code_index.faiss"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := existingVectorPath(root, false, true); !ok || got != filepath.Join(root, "code_index.faiss") {
		t.Fatalf("FAISS index not found: %q", got)
	}
}
