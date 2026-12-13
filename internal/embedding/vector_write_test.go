package embedding

import (
	"database/sql"
	"errors"
	"github.com/kinglegendzzh/flashmemory/config"
	"github.com/kinglegendzzh/flashmemory/internal/index"
	_ "modernc.org/sqlite"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failingVectorWrapper struct{ index.FaissWrapper }

func (*failingVectorWrapper) Dimension() int { return 2 }
func (*failingVectorWrapper) AddVector(int, []float32) error {
	return errors.New("vector store unavailable")
}
func TestEmbeddingIndexWriteFailureIsReturned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"embedding":[0.1,0.2],"index":0}]}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "fm.yaml")
	text := "embedding_max_batch: 8\nembedding_max_worker: 1\nembedding_cloud_model:\n  enabled: true\n  type: openai\n  model: test\n  url: " + server.URL + "\n"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	config.InitWithPath(path)
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE functions(id INTEGER,description TEXT,name TEXT,package TEXT,file TEXT); INSERT INTO functions VALUES(1,'description','name','package','file')"); err != nil {
		t.Fatal(err)
	}
	err = EnsureEmbeddingsBatch(&index.Indexer{DB: db, FaissIndex: &failingVectorWrapper{}})
	if err == nil || !strings.Contains(err.Error(), "vector store unavailable") {
		t.Fatalf("vector write failure was hidden: %v", err)
	}
}
