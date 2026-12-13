package main

import "testing"

func TestInitialScanAndFileSelection(t *testing.T) {
	if !needsFullScan(false, false, false) {
		t.Fatal("first build must discover source files")
	}
	if needsFullScan(true, false, false) || needsFullScan(true, true, false) {
		t.Fatal("do not trigger a full rebuild when an existing project has no pending files")
	}
	if !needsFullScan(true, true, true) {
		t.Fatal("explicit full rebuild was ignored")
	}
}
