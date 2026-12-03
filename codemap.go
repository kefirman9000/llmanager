package main

// Code map: a compact list of the functions, classes and types in each file,
// with line numbers. The assistant gets a short version with every message
// and can ask for a detailed one (code_map tool), so it can go straight to
// the right place instead of reading files one by one.

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type symRule struct {
	re   *regexp.Regexp
	kind string // "class" opens a scope for following indented methods
}

func symRules(pairs ...string) []symRule {
	var out []symRule
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, symRule{regexp.MustCompile(pairs[i]), pairs[i+1]})
	}
	return out
}

var (
	pyRules = symRules(`^(\s*)class\s+(\w+)`, "class", `^(\s*)(?:async\s+)?def\s+(\w+)`, "func")
	jsRules = symRules(
		`^(\s*)(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+(\w+)`, "class",
		`^(\s*)(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*(\w+)`, "func",
		`^(\s*)(?:export\s+)?(?:const|let|var)\s+(\w+)\s*=\s*(?:async\s+)?(?:function\b|\([^)]*\)\s*(?::[^=]+)?=>|\w+\s*=>)`, "func",
		`^(\s*)(?:export\s+)?(?:interface|type|enum)\s+(\w+)`, "type",
		`^(\s+)(?:(?:public|private|protected|static|async|get|set|readonly|override)\s+)*(\w+)\s*\([^)]*\)\s*(?::\s*[^{]+)?\{\s*$`, "method",
	)
	goRules    = symRules(`^()func\s+(?:\([^)]*\)\s*)?(\w+)`, "func", `^()type\s+(\w+)`, "type")
	rsRules    = symRules(`^(\s*)(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+(\w+)`, "func", `^(\s*)(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|mod)\s+(\w+)`, "type", `^(\s*)impl(?:<[^>]*>)?\s+(?:\w+\s+for\s+)?(\w+)`, "class")
	clikeRules = symRules(
		`^(\s*)(?:(?:public|private|protected|internal|static|abstract|final|sealed|partial)\s+)*(?:class|interface|enum|struct|record)\s+(\w+)`, "class",
		`^(\s+)(?:(?:public|private|protected|internal|static|virtual|override|async|final|synchronized|abstract)\s+)+[\w<>\[\],.?\s]*?\s(\w+)\s*\([^;]*$`, "method",
	)
	cRules   = symRules(`^()(?:static\s+|inline\s+|extern\s+)*[A-Za-z_][\w\s\*:<>,]*?[\s\*&](\w+)\s*\([^;]*$`, "func", `^()(?:typedef\s+)?(?:struct|class|enum|union)\s+(\w+)\s*\{?\s*$`, "type")
	phpRules = symRules(`^(\s*)(?:abstract\s+|final\s+)?class\s+(\w+)`, "class", `^(\s*)(?:(?:public|private|protected|static)\s+)*function\s+(\w+)`, "func")
	rbRules  = symRules(`^(\s*)(?:class|module)\s+([\w:]+)`, "class", `^(\s*)def\s+(?:self\.)?(\w+[?!]?)`, "func")
	luaRules = symRules(`^(\s*)(?:local\s+)?function\s+([\w.:]+)`, "func")
	gdRules  = symRules(`^()class_name\s+(\w+)`, "class", `^(\s*)(?:static\s+)?func\s+(\w+)`, "func")

	notMethod = map[string]bool{"if": true, "for": true, "while": true, "switch": true, "catch": true, "return": true, "function": true, "else": true, "do": true, "try": true, "with": true, "sizeof": true, "elif": true}
)

func rulesFor(ext string) []symRule {
	switch ext {
	case ".py", ".pyw":
		return pyRules
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".vue", ".svelte":
		return jsRules
	case ".go":
		return goRules
	case ".rs":
		return rsRules
	case ".java", ".cs", ".kt", ".scala", ".swift", ".dart":
		return clikeRules
	case ".c", ".h", ".cpp", ".cc", ".hpp", ".cxx":
		return cRules
	case ".php":
		return phpRules
	case ".rb":
		return rbRules
	case ".lua":
		return luaRules
	case ".gd":
		return gdRules
	}
	return nil
}

type fileSymbols struct {
	rel  string
	syms []string
}

// fileSymbolList finds symbols in one file: "App(12)", "App.run(30)".
func fileSymbolList(path string, rules []symRule) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	var out []string
	type scope struct {
		name   string
		indent int
		member int // indent of the class's own methods (-1 = not seen yet)
	}
	var cls *scope
	line := 0
	for sc.Scan() {
		line++
		if line > 20000 || len(out) > 300 {
			break
		}
		text := sc.Text()
		if strings.TrimSpace(text) == "" {
			continue
		}
		indent := len(text) - len(strings.TrimLeft(text, " \t"))
		if cls != nil && indent <= cls.indent && !strings.HasPrefix(strings.TrimSpace(text), "}") && !strings.HasPrefix(strings.TrimSpace(text), "@") {
			cls = nil
		}
		for _, r := range rules {
			m := r.re.FindStringSubmatch(text)
			if m == nil {
				continue
			}
			name := m[2]
			if notMethod[name] {
				break
			}
			ind := len(m[1])
			switch r.kind {
			case "class":
				cls = &scope{name, ind, -1}
				out = append(out, fmt.Sprintf("%s(%d)", name, line))
			case "method", "func":
				if r.kind == "method" && cls == nil {
					break
				}
				if cls != nil && ind > cls.indent {
					if cls.member < 0 {
						cls.member = ind
					}
					if ind == cls.member { // skip functions nested inside methods
						out = append(out, fmt.Sprintf("%s.%s(%d)", cls.name, name, line))
					}
				} else if ind == 0 {
					out = append(out, fmt.Sprintf("%s(%d)", name, line))
				}
			default:
				out = append(out, fmt.Sprintf("%s(%d)", name, line))
			}
			break
		}
	}
	return out
}

// buildCodeMap lists symbols for files under rel, up to maxChars.
func buildCodeMap(root, rel string, maxChars int, prot func(string) Protection) (string, error) {
	base, err := safeJoin(root, rel)
	if err != nil {
		return "", err
	}
	var files []fileSymbols
	count := 0
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != base && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if count > 5000 {
			return filepath.SkipAll
		}
		rules := rulesFor(strings.ToLower(filepath.Ext(p)))
		if rules == nil {
			return nil
		}
		r := relTo(root, p)
		if prot != nil && prot(r).Hidden {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > 512<<10 || strings.Contains(d.Name(), ".min.") {
			return nil
		}
		if syms := fileSymbolList(p, rules); len(syms) > 0 {
			files = append(files, fileSymbols{r, syms})
		}
		return nil
	})
	if len(files) == 0 {
		return "", nil
	}
	// Shallow files first: they're usually the entry points.
	sort.SliceStable(files, func(i, j int) bool {
		di, dj := strings.Count(files[i].rel, "/"), strings.Count(files[j].rel, "/")
		if di != dj {
			return di < dj
		}
		return files[i].rel < files[j].rel
	})
	var b strings.Builder
	shown := 0
	for _, f := range files {
		line := f.rel + ": " + strings.Join(f.syms, ", ") + "\n"
		if b.Len()+len(line) > maxChars {
			// Try a shortened line before giving up on this file.
			short := f.syms
			for len(short) > 3 && b.Len()+len(f.rel)+len(strings.Join(short, ", "))+12 > maxChars {
				short = short[:len(short)/2]
			}
			line = f.rel + ": " + strings.Join(short, ", ") + ", …\n"
			if b.Len()+len(line) > maxChars {
				break
			}
		}
		b.WriteString(line)
		shown++
	}
	if shown < len(files) {
		fmt.Fprintf(&b, "…(%d more files; use code_map on a folder to see them)\n", len(files)-shown)
	}
	return b.String(), nil
}
