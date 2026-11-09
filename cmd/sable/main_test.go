package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewTestFmtFlow(t *testing.T) {
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(t.TempDir())
	if code := cmdNew([]string{"proj"}); code != 0 {
		t.Fatalf("sable new: exit %d", code)
	}
	os.Chdir("proj")
	if code := cmdTest(nil); code != 0 {
		t.Fatalf("sable test on a fresh project: exit %d", code)
	}
	if code := cmdFmt([]string{"--check"}); code != 0 {
		t.Fatalf("a fresh project should already be formatted: exit %d", code)
	}
	// a failing test makes `sable test` fail
	os.WriteFile("bad_test.sb", []byte("import \"std/test\"\n\nfn test_bad() {\n    assert_eq(1, 2)\n}\n"), 0o644)
	if code := cmdTest(nil); code != 1 {
		t.Fatalf("failing test should exit 1, got %d", code)
	}
	os.Remove("bad_test.sb")
	// unformatted code is detected, then fixed
	os.WriteFile(filepath.Join(".", "x.sb"), []byte("fn main() {\n   println(1)  \n}\n"), 0o644)
	if code := cmdFmt([]string{"--check"}); code != 1 {
		t.Fatalf("--check should flag unformatted code, got %d", code)
	}
	if code := cmdFmt(nil); code != 0 {
		t.Fatalf("fmt: exit %d", code)
	}
	if code := cmdFmt([]string{"--check"}); code != 0 {
		t.Fatalf("after fmt --check should pass, got %d", code)
	}
}
