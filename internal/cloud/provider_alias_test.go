package cloud

import (
	"testing"

	"github.com/kinglegendzzh/flashmemory/config"
)

func TestOpenAIProviderAliases(t *testing.T) {
	for _, tc := range []struct {
		provider string
		want     string
	}{
		{"openai-compatible", OPENAI},
		{"openai", OPENAI},
		{"ollama", OLLAMA},
		{"qwen", QWEN},
		{"githave", GITHAVE},
		{"unknown-provider", "unknown-provider"},
	} {
		if got := chatProvider(tc.provider); got != tc.want {
			t.Fatalf("unexpected provider %q for %q", got, tc.provider)
		}
	}
	custom := &config.CloudModel{Type: "openai-compatible", Url: "https://example.invalid/base", OverrideURL: "https://example.invalid/override"}
	if resolveBaseURL(custom) != custom.OverrideURL || custom.Type != "openai-compatible" {
		t.Fatal("ignored explicit URL or modified user configuration")
	}
}
