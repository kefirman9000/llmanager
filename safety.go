package main

// Safety rules: which commands are dangerous, which files the assistant may
// not touch, and which folders are too risky to use as a project.

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ---------- commands ----------

type CommandRisk struct {
	Level  string `json:"level"`  // "" | network | danger | block
	Reason string `json:"reason"` // plain-language explanation
}

type riskRule struct {
	re     *regexp.Regexp
	reason string
}

func rules(pairs ...string) []riskRule {
	var out []riskRule
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, riskRule{regexp.MustCompile(`(?i)` + pairs[i]), pairs[i+1]})
	}
	return out
}

// Never run these, whatever the approval setting.
var blockRules = rules(
	`\bformat(\.com)?\s+[a-z]:`, "formats a whole drive",
	`\bdiskpart\b`, "changes disk partitions",
	`\bmkfs(\.\w+)?\b`, "formats a drive",
	`\bdd\b[^|]*\bof=/dev/`, "writes directly to a disk",
	`\bcipher\s+/w`, "wipes free disk space",
	`\bbcdedit\b`, "changes how Windows starts",
	`\bvssadmin\b.*\bdelete\b`, "deletes system restore points",
	`\bwbadmin\b.*\bdelete\b`, "deletes system backups",
	`\b(shutdown|restart-computer|stop-computer)\b`, "shuts down or restarts the computer",
	`\breg(\.exe)?\s+delete\s+"?hk(lm|ey_local_machine)`, "deletes system registry settings",
	`\brm\s+(-[a-z]*\s+)*-[a-z]*r[a-z]*\s+(-[a-z]+\s+)*("?/"?(\*)?|~/?|\$home/?|/\*)(\s|$)`, "deletes everything on the drive or in your home folder",
	`\b(rd|rmdir)\s+(/[sq]\s+)*/s\s+(/[sq]\s+)*"?[a-z]:\\?"?(\s|$)`, "deletes a whole drive",
	`\bdel\s+(/[a-z]\s+)*"?[a-z]:\\(\*(\.\*)?)?"?(\s|$)`, "deletes files from the root of a drive",
	`\bremove-item\b.*-recurse.*\s"?[a-z]:\\?"?(\s|$)`, "deletes a whole drive",
	`\btakeown\b.*\s/r\b`, "takes ownership of system files",
	`:\(\)\s*\{\s*:\|:&\s*\};:`, "crashes the computer (fork bomb)",
	`\bc:\\windows\\system32\b.*\b(del|rd|rmdir|remove-item|erase)\b|\b(del|rd|rmdir|remove-item|erase)\b.*c:\\windows`, "deletes Windows system files",
)

// Always ask first, even in "Do everything without asking".
var dangerRules = rules(
	`\brm\s+(-[a-z]+\s+)*-[a-z]*r`, "deletes folders and everything in them",
	`\b(rd|rmdir)\s+.*?/s\b`, "deletes folders and everything in them",
	`\b(del|erase)\s+.*?/s\b`, "deletes files in many folders",
	`\b(del|erase)\s+.*\*`, "deletes many files at once",
	`\bremove-item\b.*-recurse`, "deletes folders and everything in them",
	`\bgit\s+push\b.*(--force|\s-f\b)`, "overwrites history on the server",
	`\bgit\s+reset\s+--hard`, "throws away uncommitted changes",
	`\bgit\s+clean\b.*-[a-z]*f`, "deletes files Git isn't tracking",
	`\bgit\s+checkout\s+--?\s*\.`, "throws away uncommitted changes",
	`\breg(\.exe)?\s+(add|delete|import)\b`, "changes Windows registry settings",
	`\b(set-itemproperty|new-itemproperty|remove-itemproperty)\b.*\bhk(lm|cu)`, "changes Windows registry settings",
	`\bsetx\b`, "changes your environment variables permanently",
	`\b(icacls|cacls|takeown|attrib)\b`, "changes file permissions or attributes",
	`\bchmod\s+(-r\s+)?[0-7]*7[0-7]*7\b|\bchmod\s+-r\b|\bchown\b`, "changes file permissions",
	`\b(taskkill|stop-process|pkill|killall)\b`, "closes other programs",
	`\b(sc(\.exe)?\s+(create|delete|config)|new-service|remove-service)\b`, "changes Windows services",
	`\bschtasks\b.*/create|\bregister-scheduledtask\b`, "creates a scheduled task",
	`\bnetsh\b`, "changes network or firewall settings",
	`\b(sudo|runas)\b`, "runs with administrator rights",
	`-verb\s+runas`, "runs with administrator rights",
	`\b(curl|wget|iwr|invoke-webrequest|irm|invoke-restmethod)\b.*\|\s*(sh|bash|zsh|iex|invoke-expression|powershell|pwsh|python)`, "downloads a script and runs it straight away",
	`\b(iex|invoke-expression)\b`, "runs code built on the fly",
	`\bpowershell(\.exe)?\b.*\s-(e|enc|encodedcommand)\s`, "runs hidden (encoded) commands",
	`\bset-executionpolicy\b`, "changes PowerShell's safety setting",
	`\b(npm|yarn|pnpm)\s+publish\b|\btwine\s+upload\b|\bcargo\s+publish\b`, "publishes your code to the internet",
	`\b(winget|choco|scoop)\s+(install|uninstall|upgrade)\b|\bapt(-get)?\s+(install|remove|purge)\b`, "installs or removes programs on your computer",
	`\b(npm|pnpm|yarn)\s+(i|install|add)\b.*\s(-g|--global)\b|\byarn\s+global\b`, globalInstallReason,
	`\bpip3?\s+uninstall\b`, "uninstalls Python packages",
	`>\s*/dev/sd|\b(mv|move)\s+.*\s(/|[a-z]:\\)\s*$`, "moves files to the root of a drive",
)

const globalInstallReason = "installs a program for your whole computer"

// Uses the internet (matters in offline mode).
var networkRules = rules(
	`\b(pip3?|pipx|uv)\s+(install|download)\b|\bpython\s+-m\s+pip\s+install\b|\bpoetry\s+(add|install)\b`, "downloads Python packages",
	`\b(npm|pnpm)\s+(i|install|ci|add|update|exec)\b|\bnpx\b|\byarn(\s+(add|install))?\s*$|\byarn\s+add\b|\bbun\s+(add|install)\b`, "downloads JavaScript packages",
	`\b(curl|wget|iwr|invoke-webrequest|irm|invoke-restmethod|bitsadmin|certutil\s+-urlcache)\b`, "downloads from the internet",
	`\bgit\s+(clone|pull|fetch|push|submodule\s+update)\b`, "talks to a Git server",
	`\bgo\s+(get|install|mod\s+download)\b`, "downloads Go packages",
	`\bcargo\s+(install|add|fetch|update)\b`, "downloads Rust packages",
	`\b(gem|bundle)\s+install\b|\bcomposer\s+(install|require)\b|\bdotnet\s+(add\s+package|restore)\b|\bnuget\b`, "downloads packages",
	`\b(winget|choco|scoop|apt(-get)?|brew)\b`, "downloads programs",
	`\b(ssh|scp|sftp|ftp|telnet|ping|nslookup|tracert|traceroute)\b`, "connects to other computers",
	`\bollama\s+(pull|push)\b`, "downloads or uploads AI models",
	`https?://`, "uses a web address",
)

// classifyCommand rates a command. root is the project folder, used to spot
// commands that reach outside it.
func classifyCommand(cmd, root string) CommandRisk {
	return classifyCommandAt(cmd, root, isoOff)
}

// classifyCommandAt rates a command for a project with the given containment
// level. Contained projects keep "global" installs inside the project, so
// those don't need extra care; locked projects refuse anything that reaches
// outside the folder.
func classifyCommandAt(cmd, root, level string) CommandRisk {
	c := strings.TrimSpace(cmd)
	for _, r := range blockRules {
		if r.re.MatchString(c) {
			return CommandRisk{"block", "This command " + r.reason + "."}
		}
	}
	for _, r := range dangerRules {
		if r.re.MatchString(c) {
			if level != isoOff && r.reason == globalInstallReason {
				continue // goes into the project's .sandbox folder instead
			}
			return CommandRisk{"danger", "This command " + r.reason + "."}
		}
	}
	if outside := outsidePath(c, root); outside != "" {
		if level == isoLocked {
			return CommandRisk{"block", "This project is locked to its own folder, and this command uses " + outside + ", which is outside it."}
		}
		return CommandRisk{"danger", "This command uses " + outside + ", which is outside the project folder."}
	}
	for _, r := range networkRules {
		if r.re.MatchString(c) {
			return CommandRisk{"network", "This command " + r.reason + "."}
		}
	}
	return CommandRisk{}
}

var (
	winAbsRe  = regexp.MustCompile(`(?i)(?:^|[\s"'=(,])([a-z]:[\\/][^\s"'|&;<>,]*)`)
	unixAbsRe = regexp.MustCompile(`(?:^|[\s"'=(])((?:/|~/)[^\s"'|&;<>]*)`)
	// \\server\share or \\?\C:\...
	uncRe = regexp.MustCompile(`(?:^|[\s"'=(])(\\\\[^\s"'|&;<>]+)`)
	// A bare drive change such as "D:" or "cd /d D:".
	driveOnlyRe = regexp.MustCompile(`(?i)(?:^|[\s&|;(])([a-z]:)(?:\s|$|&|\|)`)
	// Relative paths that climb out with "..".
	dotDotRe = regexp.MustCompile(`(?:^|[\s"'=(])([^\s"'|&;<>]*\.\.[^\s"'|&;<>]*)`)
	// Variables that point at folders outside the project.
	outsideVarRe = regexp.MustCompile(`(?i)%(userprofile|homepath|homedrive|appdata|localappdata|programdata|programfiles|programfiles\(x86\)|systemroot|windir|systemdrive|public|onedrive|allusersprofile)%` +
		`|\$env:(userprofile|homepath|appdata|localappdata|programdata|programfiles|systemroot|windir|systemdrive|public|onedrive)` +
		`|\$\{?home\}?\b|(?:^|[\s"'=(])~(?:[\s/\\]|$)` +
		`|\[environment\]::getfolderpath|\bshell:[a-z]`)
)

// outsidePath returns the first absolute path in cmd that isn't inside root.
func outsidePath(cmd, root string) string {
	if root == "" {
		return ""
	}
	rootAbs, _ := filepath.Abs(root)
	if m := outsideVarRe.FindString(cmd); m != "" {
		return strings.TrimSpace(strings.Trim(m, `"'=(`)) + " (a folder outside the project)"
	}
	if m := uncRe.FindStringSubmatch(cmd); m != nil {
		return m[1]
	}
	if runtime.GOOS == "windows" {
		for _, m := range driveOnlyRe.FindAllStringSubmatch(cmd, -1) {
			if !strings.EqualFold(m[1], filepath.VolumeName(rootAbs)) {
				return m[1] + `\`
			}
		}
	}
	var cands []string
	for _, m := range winAbsRe.FindAllStringSubmatch(cmd, -1) {
		cands = append(cands, strings.ReplaceAll(m[1], "/", `\`))
	}
	// ".." paths are taken relative to the project folder (where commands start).
	for _, m := range dotDotRe.FindAllStringSubmatch(cmd, -1) {
		tok := strings.ReplaceAll(m[1], `\`, "/")
		climbs := false
		for _, part := range strings.Split(tok, "/") {
			if part == ".." {
				climbs = true
			}
		}
		if !climbs || strings.Contains(tok, "://") || filepath.IsAbs(filepath.FromSlash(tok)) {
			continue
		}
		if !within(rootAbs, filepath.Join(rootAbs, filepath.FromSlash(tok))) {
			return m[1]
		}
	}
	if runtime.GOOS != "windows" {
		for _, m := range unixAbsRe.FindAllStringSubmatch(cmd, -1) {
			p := m[1]
			// Harmless system paths that commands commonly mention.
			if strings.HasPrefix(p, "/dev/null") || strings.HasPrefix(p, "/usr/bin/") || strings.HasPrefix(p, "/bin/") || strings.HasPrefix(p, "/usr/local/bin/") || strings.HasPrefix(p, "/tmp") {
				continue
			}
			if strings.HasPrefix(p, "~/") {
				home, _ := os.UserHomeDir()
				p = filepath.Join(home, p[2:])
			}
			cands = append(cands, p)
		}
	}
	for _, p := range cands {
		if runtime.GOOS == "windows" {
			if within(strings.ToLower(rootAbs), strings.ToLower(filepath.Clean(p))) {
				continue
			}
		} else if within(rootAbs, filepath.Clean(p)) {
			continue
		}
		return p
	}
	return ""
}

// ---------- protected files ----------

type ProtectRule struct {
	Pattern string `json:"pattern"` // file or folder (ending in /), * wildcards allowed
	Hide    bool   `json:"hide"`    // also hide it from the assistant (no reading)
}

// Files that commonly hold passwords and keys. Hidden from the assistant
// unless the user allows it for a project.
var secretPatterns = []string{
	".env", ".env.*", "*.env", "*.pem", "*.key", "*.pfx", "*.p12", "*.keystore", "*.jks",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", "*.kdbx", "*.ppk",
	"credentials.json", "credentials", "secrets.*", "secret.*", "*.secret", "token.json",
	".npmrc", ".pypirc", ".netrc", ".git-credentials", ".ssh/", ".aws/", ".azure/", ".gnupg/",
}

// matchRule reports whether rel (forward slashes) matches a pattern.
func matchRule(pattern, rel string) bool {
	pattern = strings.TrimSpace(strings.ReplaceAll(pattern, "\\", "/"))
	pattern = strings.TrimPrefix(pattern, "./")
	if pattern == "" {
		return false
	}
	rel = strings.TrimPrefix(rel, "./")
	lrel, lpat := strings.ToLower(rel), strings.ToLower(pattern)
	if strings.HasSuffix(lpat, "/") { // folder: anything inside it, at any depth if no slash before
		dir := strings.TrimSuffix(lpat, "/")
		parts := strings.Split(lrel, "/")
		if strings.Contains(dir, "/") {
			return lrel == dir || strings.HasPrefix(lrel, dir+"/")
		}
		for i := 0; i < len(parts); i++ {
			if ok, _ := path.Match(dir, parts[i]); ok {
				return true
			}
		}
		return false
	}
	if strings.Contains(lpat, "/") { // path pattern from the project root
		if ok, _ := path.Match(lpat, lrel); ok {
			return true
		}
		return strings.HasPrefix(lrel, lpat+"/")
	}
	// name pattern: matches the file name, or any folder on the way
	for _, part := range strings.Split(lrel, "/") {
		if ok, _ := path.Match(lpat, part); ok {
			return true
		}
	}
	return false
}

type Protection struct {
	Locked bool   // the assistant may not change it
	Hidden bool   // the assistant may not read it
	Why    string // which rule
}

func (a *App) protectionFor(projectID, rel string) Protection {
	rel = filepath.ToSlash(rel)
	var pr Protection
	if rel == ".git" || strings.HasPrefix(rel, ".git/") {
		return Protection{Locked: true, Why: "Git's internal folder"}
	}
	if rel == sandboxDir || strings.HasPrefix(rel, sandboxDir+"/") {
		return Protection{Locked: true, Why: "the project's own temp and cache folder"}
	}
	p := a.project(projectID)
	if p == nil {
		p = &Project{} // unknown project: still hide password and key files
	}
	for _, r := range p.Protected {
		if matchRule(r.Pattern, rel) {
			pr.Locked = true
			pr.Why = r.Pattern
			if r.Hide {
				pr.Hidden = true
			}
		}
	}
	if !p.AllowSecrets {
		for _, pat := range secretPatterns {
			if matchRule(pat, rel) {
				pr.Locked, pr.Hidden = true, true
				if pr.Why == "" {
					pr.Why = "password/key file (" + pat + ")"
				}
				break
			}
		}
	}
	return pr
}

// ---------- risky project folders ----------

// folderRisk says whether a folder is unsafe ("refuse") or very broad
// ("warn") to use as a project, with a reason.
func folderRisk(dir string) (string, string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", ""
	}
	clean := filepath.Clean(abs)
	low := strings.ToLower(clean)
	home, _ := os.UserHomeDir()
	eq := func(a, b string) bool {
		return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	under := func(base string) bool {
		if base == "" {
			return false
		}
		return within(strings.ToLower(filepath.Clean(base)), low)
	}
	if filepath.Dir(clean) == clean { // drive root or /
		return "refuse", "This is the top of a whole drive. The assistant could change anything on it."
	}
	if runtime.GOOS == "windows" {
		for _, env := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "ProgramW6432"} {
			if under(os.Getenv(env)) {
				return "refuse", "This is a Windows system or programs folder. Changing files here can break Windows or installed programs."
			}
		}
		if under(os.Getenv("APPDATA")) || under(os.Getenv("LOCALAPPDATA")) {
			return "refuse", "This is a hidden folder where programs keep their settings. Changing it can break other programs."
		}
		if eq(clean, filepath.Join(filepath.VolumeName(clean)+`\`, "Users")) {
			return "refuse", "This folder holds every user's files on this computer."
		}
	} else {
		for _, sys := range []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/boot", "/sys", "/proc", "/dev", "/var", "/opt", "/System", "/Library", "/Applications"} {
			if under(sys) {
				return "refuse", "This is a system folder. Changing files here can break your computer."
			}
		}
	}
	if eq(clean, home) {
		return "warn", "This is your whole user folder, with all your documents, pictures and settings. The assistant could change any of them. A smaller folder for just this project is much safer."
	}
	for _, name := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos", "OneDrive"} {
		if eq(clean, filepath.Join(home, name)) {
			return "warn", "This is your whole " + name + " folder, not a single project. The assistant could change anything in it. A folder for just this project is safer."
		}
	}
	return "", ""
}

// urlLikeRe matches a plain web address (for links in replies).
func urlLikeRe() *regexp.Regexp { return regexp.MustCompile(`^https?://[^\s"'<>]+$`) }
