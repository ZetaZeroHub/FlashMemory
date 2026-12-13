package search

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/kinglegendzzh/flashmemory/cmd/common"
	"github.com/kinglegendzzh/flashmemory/internal/index"
)

type queryVectorProbe struct {
	index.FaissWrapper
	lookups int
}

func (*queryVectorProbe) Dimension() int { return 2 }
func (p *queryVectorProbe) SearchVectors([]float32, int) []int {
	p.lookups++
	return nil
}
func (p *queryVectorProbe) SearchModuleVectors(v []float32, limit int) []int {
	return p.SearchVectors(v, limit)
}

func TestQueryEmbeddingFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	db, err := index.EnsureIndexDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO functions (name, file) VALUES ('UploadInvoice', 'invoice.go')"); err != nil {
		t.Fatal(err)
	}
	originalEmbedding, originalKeywords := queryEmbeddings, keywordCompletion
	defer func() { queryEmbeddings, keywordCompletion = originalEmbedding, originalKeywords }()
	keywordCompletion = func(string, string) (string, error) { return "", errors.New("offline") }

	for _, tc := range []struct {
		name    string
		vectors [][]float32
		err     error
	}{
		{"unavailable", nil, errors.New("provider-detail")},
		{"empty", nil, nil},
		{"extra", [][]float32{{1, 0}, {1, 0}}, nil},
		{"short", [][]float32{{1}}, nil},
		{"zero", [][]float32{{0, 0}}, nil},
		{"nan", [][]float32{{1, float32(math.NaN())}}, nil},
		{"infinite", [][]float32{{float32(math.Inf(1)), 1}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &queryVectorProbe{}
			engine := &SearchEngine{Indexer: &index.Indexer{DB: db, FaissIndex: probe}}
			attempts := 0
			queryEmbeddings = func([]string, int) ([][]float32, error) { attempts++; return tc.vectors, tc.err }
			rows, err := engine.Query("UploadInvoice", SearchOptions{SearchMode: "semantic", Limit: 2})
			if !common.IsLLMError(err) || len(rows) != 0 || strings.Contains(err.Error(), "provider-detail") {
				t.Fatalf("semantic failure returned rows or leaked provider details: %v %v", rows, err)
			}
			rows, err = engine.Query("UploadInvoice", SearchOptions{SearchMode: "hybrid", Limit: 2})
			if err != nil || !engine.KeywordFallback || len(rows) != 1 || rows[0].Name != "UploadInvoice" {
				t.Fatalf("hybrid did not report keyword fallback: %v %v", rows, err)
			}
			kw, err := engine.Query("UploadInvoice", SearchOptions{SearchMode: "keyword", Limit: 2})
			if err != nil || engine.KeywordFallback || len(kw) != 1 || kw[0].Score != rows[0].Score || probe.lookups != 0 || attempts != 2 {
				t.Fatalf("unexpected fallback state, score or vector lookup: %v %v %d %d", kw, err, probe.lookups, attempts)
			}
		})
	}

	queryEmbeddings = func([]string, int) ([][]float32, error) { return [][]float32{{1, 0}}, nil }
	probe := &queryVectorProbe{}
	engine := &SearchEngine{Indexer: &index.Indexer{DB: db, FaissIndex: probe}, Module: true}
	rows, err := engine.Query("UploadInvoice", SearchOptions{SearchMode: "semantic", Limit: 2})
	if err != nil || engine.KeywordFallback || len(rows) != 0 || probe.lookups != 1 {
		t.Fatalf("valid query with no vector matches must remain a success: %v %v", rows, err)
	}
}
