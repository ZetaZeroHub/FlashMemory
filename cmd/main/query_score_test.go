package main

import "testing"

func TestCoreQueryScoreScale(t *testing.T) {
	zvec := coreSearchOptions(true, "hybrid", 3, true, "sample")
	if zvec.MinScore > 0.032 || zvec.Limit != 3 || !zvec.IncludeCode || zvec.KeywordModel != "sample" || zvec.SearchMode != "hybrid" {
		t.Fatalf("Zvec RRF results must survive the CLI threshold: %+v", zvec)
	}
	legacy := coreSearchOptions(false, "semantic", 5, false, "")
	if legacy.MinScore != 0.1 || legacy.IncludeCode {
		t.Fatalf("unexpected legacy threshold: %+v", legacy)
	}
}
