package search

import (
	"testing"

	"github.com/kinglegendzzh/flashmemory/internal/index"
)

func TestKeywordNullableFields(t *testing.T) {
	db, err := index.EnsureIndexDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO functions (name, file) VALUES ('Sample', 'src/sample.go')"); err != nil {
		t.Fatal(err)
	}
	results, err := keywordSearch(&SearchEngine{Indexer: &index.Indexer{DB: db}}, "Sample", SearchOptions{Limit: 2})
	if err != nil || len(results) != 1 || results[0].File != "src/sample.go" {
		t.Fatalf("nullable fields prevented a match: %+v, %v", results, err)
	}
}
