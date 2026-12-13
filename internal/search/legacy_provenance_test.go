package search

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kinglegendzzh/flashmemory/internal/anchor"
	"github.com/kinglegendzzh/flashmemory/internal/index"
)

func TestLegacyNullableProvenance(t *testing.T) {
	for _, tc := range []struct {
		name                string
		source              interface{}
		page, slide         interface{}
		wantSource          string
		wantPage, wantSlide int
	}{
		{"legacy_source", nil, 0, 0, "tree.cc", 0, 0},
		{"all_optional_null", nil, nil, nil, "tree.cc", 0, 0},
		{"document_provenance", "original.pdf", 4, 2, "original.pdf", 4, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			db, err := index.EnsureIndexDB(project)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := os.WriteFile(filepath.Join(project, "tree.cc"), []byte("void ExpandNode() {}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			_, err = db.Exec(`INSERT INTO functions (id, name, package, file, description, start_line, end_line, function_type, source, page, slide)
				VALUES (1, 'ExpandNode', 'tree', 'tree.cc', '决策树节点展开', 1, 1, 'function', ?, ?, ?)`, tc.source, tc.page, tc.slide)
			if err != nil {
				t.Fatal(err)
			}
			check := func(result SearchResult) {
				t.Helper()
				if result.ID != 1 || result.Name != "ExpandNode" || result.Source != tc.wantSource || result.Page != tc.wantPage || result.Slide != tc.wantSlide {
					t.Fatalf("lost function or provenance: %+v", result)
				}
				wantAnchor := anchor.BuildID("ExpandNode", "tree", "function", "tree.cc", tc.wantSource, tc.wantPage, tc.wantSlide, 1, 1)
				if result.AnchorID != wantAnchor || result.CodeSnippet != "void ExpandNode() {}" {
					t.Fatalf("anchor or snippet lost: %+v", result)
				}
			}
			result, err := fetchFunctionFromDB(db, 1, true, project)
			if err != nil {
				t.Fatal(err)
			}
			check(result)
			results, err := keywordSearch(&SearchEngine{Indexer: &index.Indexer{DB: db}, ProjDir: project}, "决策树", SearchOptions{Limit: 5, IncludeCode: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 {
				t.Fatalf("expected one function, got %d", len(results))
			}
			check(results[0])
			if _, err := fetchFunctionFromDB(db, 99, false, project); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("expected missing-row error, got %v", err)
			}
			var source sql.NullString
			if err := db.QueryRow("SELECT source FROM functions WHERE id=1").Scan(&source); err != nil {
				t.Fatal(err)
			}
			if tc.source == nil && source.Valid {
				t.Fatal("search mutated legacy source")
			}
		})
	}
}
