package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotRestore(t *testing.T) {
	root, store := t.TempDir(), t.TempDir()
	w := func(rel, s string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("main.py", "print('v1')")
	w("lib/util.py", "x = 1")
	w("node_modules/pkg/index.js", "dep")
	w(".env", "SECRET=1")
	noSkip := func(rel string) bool { return rel == ".env" }

	ps, err := scanProject(root, nil, store, noSkip)
	if err != nil || !ps.Complete {
		t.Fatal(err, ps.Note)
	}
	ps.Turn = 1
	if _, ok := ps.Files["node_modules/pkg/index.js"]; ok {
		t.Error("node_modules should be skipped")
	}
	if _, ok := ps.Files[".env"]; ok {
		t.Error("secret file should be skipped")
	}
	writeSnap(t, store, ps)

	// A "command" changes things: edit, delete, create in a new folder.
	w("main.py", "print('v2')")
	os.Remove(filepath.Join(root, "lib", "util.py"))
	w("gen/out/new.txt", "generated")
	w(".env", "SECRET=2")

	cur, _ := scanProject(root, ps, "", noSkip)
	if d := diffSnapshots(ps, cur); len(d) != 3 {
		t.Errorf("diff = %v", d)
	}

	a := &App{}
	changed, problems, err := a.restoreSnapshotWith(root, store, 1, noSkip)
	if err != nil || len(problems) > 0 {
		t.Fatal(err, problems)
	}
	if len(changed) != 3 {
		t.Errorf("changed = %v", changed)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "main.py")); string(b) != "print('v1')" {
		t.Errorf("main.py = %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "lib", "util.py")); err != nil {
		t.Error("deleted file not restored")
	}
	if _, err := os.Stat(filepath.Join(root, "gen")); err == nil {
		t.Error("new folder not removed")
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".env")); string(b) != "SECRET=2" {
		t.Error("secret file should be left alone")
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules", "pkg", "index.js")); err != nil {
		t.Error("node_modules was touched")
	}
	// Garbage collection keeps referenced contents.
	gcSnapshots(store)
	if _, _, err := a.restoreSnapshotWith(root, store, 1, noSkip); err != nil {
		t.Errorf("after gc: %v", err)
	}
}

func writeSnap(t *testing.T, dir string, ps *projectSnapshot) {
	b, _ := json.Marshal(ps)
	if err := os.WriteFile(snapManifest(dir, ps.Turn), b, 0o600); err != nil {
		t.Fatal(err)
	}
}
