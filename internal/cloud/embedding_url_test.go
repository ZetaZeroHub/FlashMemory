package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kinglegendzzh/flashmemory/config"
	"github.com/ollama/ollama/api"
)

func TestGetEmbeddingsHandlesTrailingSlash(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/embeddings" {
			t.Errorf("unexpected embedding path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"embedding":[0.1,0.2],"index":0}]}`))
	}))
	defer s.Close()
	_, err := GetEmbeddings(context.Background(), api.EmbedRequest{Model: "bge", Input: []string{"test"}}, &config.CloudModel{Type: "openai", Url: s.URL + "/api/v1/"})
	if err != nil {
		t.Fatal(err)
	}
}
