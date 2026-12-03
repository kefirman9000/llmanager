package main

// Self-check: after the assistant finishes a request that changed files, the
// app checks the changed files for mistakes (syntax errors, broken JSON, a
// failing build) and, if it finds any, hands the errors straight back to the
// assistant to fix, up to two times. The checks are quick and offline:
// compile-only, never running the program itself.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const maxCheckRounds = 2

type checkResult struct {
	Ran    []string // what was checked, in plain words
	Output string
	OK     bool
}

func quoteFile(p string) string {
	if strings.ContainsAny(p, " &()'\"^%$`") {
		if runtime.GOOS == "windows" {
			return `"` + p + `"`
		}
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
}

// autoChecks picks quick check commands for the changed files.
func autoChecks(root string, changed []string) (cmds [][2]string) {
	byExt := map[string][]string{}
	for _, f := range changed {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
			continue // deleted
		}
		ext := strings.ToLower(filepath.Ext(f))
		byExt[ext] = append(byExt[ext], filepath.FromSlash(f))
	}
	quoted := func(fs []string) string {
		var q []string
		for _, f := range fs {
			q = append(q, quoteFile(f))
		}
		return strings.Join(q, " ")
	}
	if fs := byExt[".py"]; len(fs) > 0 {
		py := ""
		if venvDir(root) != "" {
			py = "python" // the project's .venv comes first on PATH
		} else if p := findPython(); p != "" {
			py = quoteFile(p)
		}
		if py != "" {
			cmds = append(cmds, [2]string{"Python syntax", py + " -m py_compile " + quoted(fs)})
		}
	}
	var js []string
	for _, e := range []string{".js", ".mjs", ".cjs"} {
		js = append(js, byExt[e]...)
	}
	var htmlFiles []string
	for _, e := range []string{".html", ".htm"} {
		htmlFiles = append(htmlFiles, byExt[e]...)
	}
	if len(js)+len(htmlFiles) > 0 {
		if _, err := exec.LookPath("node"); err == nil {
			for _, f := range js {
				cmds = append(cmds, [2]string{"JavaScript syntax|" + filepath.ToSlash(f), nodeCheck(root, f, f)})
			}
			// Code inside <script> tags in web pages.
			for _, f := range htmlFiles {
				for i, sc := range inlineScripts(filepath.Join(root, f)) {
					tmp := filepath.Join(sandboxDir, "tmp", "check", fmt.Sprintf("%s.script%d.js", strings.ReplaceAll(filepath.ToSlash(f), "/", "_"), i+1))
					full := filepath.Join(root, tmp)
					if os.MkdirAll(filepath.Dir(full), 0o755) != nil || os.WriteFile(full, []byte(sc.code), 0o644) != nil {
						continue
					}
					label := fmt.Sprintf("%s, script %d (starts on line %d)", filepath.ToSlash(f), i+1, sc.line)
					cmd := nodeCheck(root, tmp, label)
					if sc.module {
						cmd = "node --input-type=module --check < " + quoteFile(tmp)
					}
					cmds = append(cmds, [2]string{"JavaScript in pages|" + label, cmd})
				}
			}
		}
	}
	if len(byExt[".ts"])+len(byExt[".tsx"]) > 0 && fileExistsAny(root, "tsconfig.json") {
		tsc := filepath.Join("node_modules", ".bin", "tsc")
		if fileExistsAny(root, tsc, tsc+".cmd") {
			cmds = append(cmds, [2]string{"TypeScript types", tsc + " --noEmit -p ."})
		}
	}
	if fs := byExt[".go"]; len(fs) > 0 {
		if _, err := exec.LookPath("gofmt"); err == nil {
			cmds = append(cmds, [2]string{"Go syntax", "gofmt -e -l " + quoted(fs)})
		}
	}
	if fs := byExt[".sh"]; len(fs) > 0 && runtime.GOOS != "windows" {
		var parts []string
		for _, f := range fs {
			parts = append(parts, "sh -n "+quoteFile(f))
		}
		cmds = append(cmds, [2]string{"Shell syntax", strings.Join(parts, " && ")})
	}
	return cmds
}

var esmRe = regexp.MustCompile(`(?m)^\s*(import\s*[\w{*"']|export\s)`)

// nodeCheck builds a syntax check for a JavaScript file. Node's --check
// quietly passes ES module files (import/export) even with syntax errors,
// so those are checked as modules through standard input instead.
func nodeCheck(root, rel, label string) string {
	b, _ := os.ReadFile(filepath.Join(root, rel))
	if strings.HasSuffix(strings.ToLower(rel), ".js") && esmRe.Match(b) {
		return "node --input-type=module --check < " + quoteFile(rel)
	}
	return "node --check " + quoteFile(rel)
}

type inlineScript struct {
	code   string
	line   int
	module bool
}

var scriptTagRe = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)

// inlineScripts returns the JavaScript written directly in a page's
// <script> tags (not ones loaded with src=, and not JSON or templates).
// Each is padded with blank lines so error line numbers match the page.
func inlineScripts(path string) []inlineScript {
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 2<<20 {
		return nil
	}
	src := string(b)
	var out []inlineScript
	for _, m := range scriptTagRe.FindAllStringSubmatchIndex(src, 20) {
		attrs := strings.ToLower(src[m[2]:m[3]])
		code := src[m[4]:m[5]]
		if strings.Contains(attrs, "src=") || strings.TrimSpace(code) == "" {
			continue
		}
		module := strings.Contains(attrs, "module")
		if strings.Contains(attrs, "type=") && !module && !strings.Contains(attrs, "javascript") {
			continue // e.g. application/json, text/template
		}
		line := 1 + strings.Count(src[:m[4]], "\n")
		out = append(out, inlineScript{strings.Repeat("\n", line-1) + code, line, module})
	}
	return out
}

func fileExistsAny(root string, names ...string) bool {
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(root, n)); err == nil {
			return true
		}
	}
	return false
}

// jsonProblems checks changed .json files without running anything.
func jsonProblems(root string, changed []string) []string {
	var out []string
	for _, f := range changed {
		low := strings.ToLower(f)
		if !strings.HasSuffix(low, ".json") || strings.HasSuffix(low, "tsconfig.json") || strings.Contains(low, ".vscode/") {
			continue // tsconfig and VS Code settings allow comments
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			msg := err.Error()
			if se, ok := err.(*json.SyntaxError); ok {
				line := 1 + strings.Count(string(b[:min(int(se.Offset), len(b))]), "\n")
				msg = fmt.Sprintf("line %d: %s", line, se.Error())
			}
			out = append(out, f+": "+msg)
		}
	}
	return out
}

// runChecks checks a project after the assistant changed files.
func (a *App) runChecks(ctx context.Context, p *Project, changed []string) checkResult {
	res := checkResult{OK: true}
	var out strings.Builder
	if probs := jsonProblems(p.Path, changed); len(probs) > 0 {
		res.OK = false
		res.Ran = append(res.Ran, "JSON")
		out.WriteString("JSON problems:\n" + strings.Join(probs, "\n") + "\n")
	} else {
		for _, f := range changed {
			if strings.HasSuffix(strings.ToLower(f), ".json") {
				res.Ran = append(res.Ran, "JSON")
				break
			}
		}
	}
	var cmds [][2]string
	if c := strings.TrimSpace(p.CheckCommand); c != "" {
		risk := classifyCommandAt(c, p.Path, normIsolation(p.Isolation))
		if risk.Level == "" || risk.Level == "network" {
			cmds = append(cmds, [2]string{"your check command", c})
		} else {
			out.WriteString("(Skipped your check command: " + risk.Reason + ")\n")
		}
	} else {
		cmds = autoChecks(p.Path, changed)
	}
	for _, c := range cmds {
		short, label, _ := strings.Cut(c[0], "|")
		if label == "" {
			label = short
		}
		res.Ran = append(res.Ran, short)
		o, code, err := a.runShellExit(ctx, p.Path, c[1], 90*time.Second)
		if ctx.Err() != nil {
			return res
		}
		o = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(o), "(finished with no output)"))
		o = trimToolNoise(o)
		// gofmt -l lists files but exits 0; syntax errors exit non-zero.
		if err != nil || code != 0 {
			// Name the real file in errors (not standard input or a temp copy).
			fields := strings.Fields(c[1])
			target := strings.Trim(fields[len(fields)-1], `"'`)
			name := target
			if strings.Contains(target, sandboxDir) {
				name = label
				o = strings.ReplaceAll(o, filepath.Join(p.Path, target), name)
				o = strings.ReplaceAll(o, target, name)
			}
			o = strings.ReplaceAll(o, "[stdin]", name)
			res.OK = false
			fmt.Fprintf(&out, "%s failed:\n%s\n", label, tail(o, 4000))
		}
	}
	res.Output = strings.TrimSpace(out.String())
	return res
}

// trimToolNoise drops lines that only describe the checker's own insides
// (Node's internal stack frames and version banner).
func trimToolNoise(o string) string {
	var keep []string
	for _, l := range strings.Split(o, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "at ") && (strings.Contains(t, "node:internal") || strings.Contains(t, "node:events") || strings.Contains(t, "(node:")) {
			continue
		}
		if strings.HasPrefix(t, "Node.js v") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
