package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunChecks(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "good.py"), []byte("print('ok')\n"), 0o644)
	os.WriteFile(filepath.Join(root, "bad.py"), []byte("def f(:\n  pass\n"), 0o644)
	os.WriteFile(filepath.Join(root, "data.json"), []byte("{\n  \"a\": 1,\n}\n"), 0o644)
	a := &App{cfg: &configStore{}}
	p := &Project{Path: root}
	res := a.runChecks(context.Background(), p, []string{"good.py", "data.json"})
	if res.OK || !strings.Contains(res.Output, "data.json: line 3") {
		t.Errorf("json: %+v", res)
	}
	if _, err := exec.LookPath("python3"); err == nil {
		res = a.runChecks(context.Background(), p, []string{"bad.py"})
		if res.OK || !strings.Contains(res.Output, "bad.py") {
			t.Errorf("python: %+v", res)
		}
		res = a.runChecks(context.Background(), p, []string{"good.py"})
		if !res.OK {
			t.Errorf("good file failed: %+v", res)
		}
	}
	// A dangerous custom check command is never run.
	p.CheckCommand = "rm -rf build"
	res = a.runChecks(context.Background(), p, []string{"good.py"})
	if !strings.Contains(res.Output, "Skipped") {
		t.Errorf("custom danger: %+v", res)
	}
}

func TestRunChecksJavaScript(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "esm.js"), []byte("import x from './y.js';\nfoo(;\n"), 0o644)
	os.WriteFile(filepath.Join(root, "ok.js"), []byte("import x from './y.js';\nfoo();\n"), 0o644)
	os.WriteFile(filepath.Join(root, "page.html"), []byte("<html>\n<body>\n<script>\nlet a = ;\n</script>\n<script type=\"application/json\">{\"a\":1}</script>\n</body></html>\n"), 0o644)
	a := &App{cfg: &configStore{}}
	p := &Project{Path: root}
	res := a.runChecks(context.Background(), p, []string{"esm.js"})
	if res.OK || !strings.Contains(res.Output, "esm.js:2") {
		t.Errorf("ES module error missed: %+v", res)
	}
	if res := a.runChecks(context.Background(), p, []string{"ok.js"}); !res.OK {
		t.Errorf("good module failed: %+v", res)
	}
	res = a.runChecks(context.Background(), p, []string{"page.html"})
	if res.OK || !strings.Contains(res.Output, "page.html, script 1") || !strings.Contains(res.Output, ":4") {
		t.Errorf("inline script error missed: %+v", res)
	}
}
