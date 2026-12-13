package back

import (
	"errors"
	"github.com/kinglegendzzh/flashmemory/internal/index"
	"testing"
)

type resetTrackingWrapper struct {
	index.FaissWrapper
	closed   bool
	releases int
}

func (w *resetTrackingWrapper) Free()          { w.closed = true; w.releases++ }
func (w *resetTrackingWrapper) Dimension() int { return 1024 }
func TestZvecResetReleasesOldWriterBeforeReplacement(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "open failure"}[fail], func(t *testing.T) {
			old := &resetTrackingWrapper{}
			next := &resetTrackingWrapper{}
			m := &FaissManager{Indexer: &index.Indexer{FaissIndex: old}, allWrappers: []index.FaissWrapper{old}, gitgoDir: t.TempDir()}
			err := m.resetWithFactory("zvec", func(engine string, dim int, opts ...map[string]interface{}) (index.FaissWrapper, error) {
				if !old.closed {
					t.Fatal("replacement opened while original collection writer still held lock")
				}
				if dim != 1024 {
					t.Fatalf("dimension changed: %d", dim)
				}
				if fail {
					return nil, errors.New("collection busy")
				}
				return next, nil
			})
			if (err != nil) != fail {
				t.Fatalf("unexpected error: %v", err)
			}
			m.Free()
			m.Free()
			if old.releases != 1 {
				t.Fatalf("old bridge released %d times", old.releases)
			}
			if !fail && next.releases != 1 {
				t.Fatalf("replacement released %d times", next.releases)
			}
		})
	}
}
