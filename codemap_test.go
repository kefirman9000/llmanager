package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeMap(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "app.py"), []byte("import os\n\nclass Game:\n    def __init__(self):\n        pass\n\n    def run(self):\n        def inner():\n            pass\n\ndef main():\n    Game().run()\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "ui.js"), []byte("export class Board {\n  constructor(n) {\n    this.n = n;\n  }\n  draw(ctx) {\n    if (x) {\n    }\n  }\n}\n\nconst helper = (a) => a * 2;\nexport async function start() {}\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "node_modules", "x"), 0o755)
	os.WriteFile(filepath.Join(root, "node_modules", "x", "i.js"), []byte("function hidden() {}\n"), 0o644)
	m, err := buildCodeMap(root, ".", 5000, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"app.py: Game(3), Game.__init__(4), Game.run(7), main(11)", "src/ui.js: Board(1), Board.constructor(2), Board.draw(5), helper(11), start(12)"} {
		if !strings.Contains(m, want) {
			t.Errorf("missing %q in:\n%s", want, m)
		}
	}
	if strings.Contains(m, "hidden") || strings.Contains(m, "inner") || strings.Contains(m, ".if") {
		t.Errorf("unexpected entries:\n%s", m)
	}
}
