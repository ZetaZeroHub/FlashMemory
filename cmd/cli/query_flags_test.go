package cli

import (
	"reflect"
	"testing"
)

func TestCoreQueryArguments(t *testing.T) {
	for _, include := range []bool{true, false} {
		args := coreQueryArguments("upload file", "src", "hybrid", 3, include)
		want := []string{"-dir", "src", "-query", "upload file", "-query_only", "-search_mode", "hybrid", "-limit", "3"}
		if include {
			want = append(want, "-include_code")
		}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("invalid query flags %v", args)
		}
	}
}
