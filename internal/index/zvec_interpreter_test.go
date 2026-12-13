package index

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingConfiguredInterpreterFailsBeforeProvisioning(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing-interpreter")
	wrapper, err := NewZvecWrapper(8, filepath.Join(root, "collection"), missing)
	if wrapper != nil || err == nil || !strings.Contains(err.Error(), "FM_PYTHON") || strings.Contains(err.Error(), root) {
		t.Fatalf("invalid interpreter did not produce a safe configuration error")
	}
}
