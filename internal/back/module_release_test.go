package back

import (
	"github.com/kinglegendzzh/flashmemory/internal/index"
	"testing"
)

type releaseTrackingWrapper struct {
	index.FaissWrapper
	closed bool
}

func (w *releaseTrackingWrapper) Free() { w.closed = true }

func TestModuleAnalysisStartsAfterVectorRelease(t *testing.T) {
	w := &releaseTrackingWrapper{}
	m := &FaissManager{allWrappers: []index.FaissWrapper{w}}
	calls := 0
	m.afterFree = func() {
		if !w.closed {
			t.Error("module analysis started while function bridge was still open")
		}
		calls++
	}
	m.Free()
	m.Free()
	if calls != 1 {
		t.Fatalf("module analysis started %d times, want once", calls)
	}
}
