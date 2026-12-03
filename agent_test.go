package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSafeJoin(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)
	for _, bad := range []string{"../x", "../../etc/passwd", "/etc/passwd", "sub/../../x"} {
		if _, err := safeJoin(root, bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	for _, good := range []string{"a.txt", "sub/new.go", "./a.txt"} {
		if _, err := safeJoin(root, good); err != nil {
			t.Errorf("%q should be allowed: %v", good, err)
		}
	}
	os.Symlink("/etc", filepath.Join(root, "link"))
	if _, err := safeJoin(root, "link/passwd"); err == nil {
		t.Error("symlink escape should be refused")
	}
}

func TestUnifiedDiff(t *testing.T) {
	d := unifiedDiff("a\nb\nc\n", "a\nB\nc\n", 1)
	if d != " a\n-b\n+B\n c\n" {
		t.Errorf("unexpected diff %q", d)
	}
}
