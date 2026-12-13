package search

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kinglegendzzh/flashmemory/internal/index"
)

func TestKeywordRankBeforeLimit(t *testing.T) {
	project := t.TempDir()
	db, err := index.EnsureIndexDB(project)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO functions (id, name, package, file, description, start_line, end_line, function_type)
		VALUES (1, 'Read', 'io', 'read.go', 'calls upload_file', 1, 1, 'function'),
		       (2, 'Upload_File', 'api', 'upload.go', 'sends data', 2, 2, 'function'),
		       (3, 'UploadXFile', 'api', 'other.go', 'unrelated', 1, 1, 'function');
		INSERT INTO code_desc (id, name, type, path, parent_path, description)
		VALUES (2, 'files', 'directory', 'src/upload_file', 'src', 'handlers')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "upload.go"), []byte("package api\nfunc Upload_File() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	engine := &SearchEngine{Indexer: &index.Indexer{DB: db}, ProjDir: project, Keywords: []string{"", " upload_file ", "UPLOAD_FILE"}}
	for _, limit := range []int{1, 2, 10} {
		results, err := keywordSearch(engine, "upload_file", SearchOptions{Limit: limit, IncludeCode: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != min(limit, 3) || results[0].Name != "Upload_File" || results[0].Score != 0.5 || results[0].CodeSnippet != "func Upload_File() {}" {
			t.Fatalf("limit %d: unexpected results %+v", limit, results)
		}
		if limit > 1 && results[1].Path != "src/upload_file" {
			t.Fatalf("lost module with same id as function: %+v", results)
		}
	}
}

func TestSnippetStaysInsideProject(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(base, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "other.go")
	if err := os.WriteFile(outside, []byte("package other"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{"../other.go"}
	if os.Symlink(outside, filepath.Join(project, "link.go")) == nil {
		paths = append(paths, "link.go")
	}
	for _, name := range paths {
		if text, _ := getCodeSnippet(name, 1, 1, project); text != "" {
			t.Fatalf("read a file outside the project via %q", name)
		}
	}
}
