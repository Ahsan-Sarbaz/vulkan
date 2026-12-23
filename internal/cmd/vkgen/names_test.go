package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMissingNames(t *testing.T) {
	dir := t.TempDir()
	old := "package p\n\nconst (\n\tKEPT = 1\n\tGONE = 2\n\tmine = 3\n)\n\ntype T struct{}\n\nfunc (t *T) Moved() {}\n\nfunc (t *T) Lost() {}\n"
	if err := os.WriteFile(filepath.Join(dir, "consts.go"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	gone, err := missingNames(dir, []byte("package p\n\nconst KEPT = 1\n"), []byte("package p\n\ntype T struct{}\n\nfunc (t *T) Moved() {}\n\nfunc New() {}\n"))
	if err != nil || !slices.Equal(gone, []string{"GONE", "T.Lost"}) {
		t.Errorf("missing are %v, %v; want GONE and T.Lost", gone, err)
	}
}
