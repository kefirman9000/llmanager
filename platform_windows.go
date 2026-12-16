//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")

	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procSetMenuDefaultItem  = user32.NewProc("SetMenuDefaultItem")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procRegisterWindowMsgW  = user32.NewProc("RegisterWindowMessageW")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procShowWindow          = user32.NewProc("ShowWindow")
	procIsIconic            = user32.NewProc("IsIconic")

	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

const (
	createNoWindow   = 0x08000000
	createNewConsole = 0x00000010
	detachedProcess  = 0x00000008
	newProcessGroup  = 0x00000200
)

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func localAppData() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "AppData", "Local")
}

func appDataDir() string { return filepath.Join(localAppData(), appID) }

func installDir() string { return filepath.Join(localAppData(), "Programs", appID) }

// installedExe is where "Install" puts the app (the shortcuts point here).
func installedExe() string { return filepath.Join(installDir(), "LocalAICodingManager.exe") }

func fatal(msg string) {
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(msg))), uintptr(unsafe.Pointer(u16(appName))), 0x10)
	os.Exit(1)
}

// hidden builds a command that runs without flashing a console window.
func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	low := strings.ToLower(name)
	if strings.HasSuffix(low, ".cmd") || strings.HasSuffix(low, ".bat") {
		// npm installs OpenCode as a .cmd shim, which must run through cmd.exe.
		return hidden("cmd.exe", append([]string{"/c", name}, args...)...)
	}
	return hidden(name, args...)
}

// setExplorerMenu adds "Code with local AI" to the right-click menu of
// folders and folder backgrounds in Explorer.
func setExplorerMenu(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return setExplorerMenuFor(exe, on)
}

func setExplorerMenuFor(exe string, on bool) error {
	keys := map[string]string{
		`Software\Classes\Directory\shell\` + appID:            `"` + exe + `" "%1"`,
		`Software\Classes\Directory\Background\shell\` + appID: `"` + exe + `" "%V"`,
	}
	icon := filepath.Join(filepath.Dir(exe), "icon.ico")
	if !fileExists(icon) {
		icon = filepath.Join(appDataDir(), "icon.ico")
	}
	for k, cmd := range keys {
		if !on {
			regDeleteTree(k)
			continue
		}
		if err := regSet(k, "", "Code with local AI"); err != nil {
			return err
		}
		_ = regSet(k, "Icon", icon)
		if err := regSet(k+`\command`, "", cmd); err != nil {
			return err
		}
	}
	return nil
}

var procRegDeleteTreeW = advapi32.NewProc("RegDeleteTreeW")

func regDeleteTree(path string) {
	procRegDeleteTreeW.Call(hkcu, uintptr(unsafe.Pointer(u16(path))))
}

func killTree(pid int) error {
	return hidden("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
}

func powershell(script string, env ...string) ([]byte, error) {
	c := hidden("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; "+script)
	c.Env = append(os.Environ(), env...)
	return c.Output()
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// ---------- registry ----------

const (
	hkcu        = 0x80000001
	keyRead     = 0x20019
	keyWrite    = 0x20006
	regSZ       = 1
	regExpandSZ = 2
	envKey      = `Environment`
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
)

func regGet(path, name string) string {
	var k syscall.Handle
	if r, _, _ := procRegOpenKeyExW.Call(hkcu, uintptr(unsafe.Pointer(u16(path))), 0, keyRead, uintptr(unsafe.Pointer(&k))); r != 0 {
		return ""
	}
	defer procRegCloseKey.Call(uintptr(k))
	var typ, size uint32
	if r, _, _ := procRegQueryValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(u16(name))), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size))); r != 0 || size == 0 {
		return ""
	}
	buf := make([]uint16, size/2+1)
	if r, _, _ := procRegQueryValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(u16(name))), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r != 0 {
		return ""
	}
	if typ != regSZ && typ != regExpandSZ {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func regSet(path, name, value string) error {
	var k syscall.Handle
	if r, _, _ := procRegCreateKeyExW.Call(hkcu, uintptr(unsafe.Pointer(u16(path))), 0, 0, 0, keyWrite, 0, uintptr(unsafe.Pointer(&k)), 0); r != 0 {
		return fmt.Errorf("couldn't open registry key (%d)", r)
	}
	defer procRegCloseKey.Call(uintptr(k))
	data, _ := syscall.UTF16FromString(value)
	if r, _, _ := procRegSetValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(u16(name))), 0, regSZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2)); r != 0 {
		return fmt.Errorf("couldn't write registry value (%d)", r)
	}
	return nil
}

func regDelete(path, name string) {
	var k syscall.Handle
	if r, _, _ := procRegOpenKeyExW.Call(hkcu, uintptr(unsafe.Pointer(u16(path))), 0, keyWrite, uintptr(unsafe.Pointer(&k))); r != 0 {
		return
	}
	defer procRegCloseKey.Call(uintptr(k))
	procRegDeleteValueW.Call(uintptr(k), uintptr(unsafe.Pointer(u16(name))))
}

func broadcastEnvChange() {
	var res uintptr
	procSendMessageTimeoutW.Call(0xffff, 0x001A, 0, uintptr(unsafe.Pointer(u16("Environment"))), 0x0002, 3000, uintptr(unsafe.Pointer(&res)))
}

// setUserEnv saves a user environment variable (like the System settings
// dialog does) so Ollama sees it however it gets started.
func setUserEnv(name, value string) error {
	if value == "" {
		regDelete(envKey, name)
		os.Unsetenv(name)
	} else {
		if err := regSet(envKey, name, value); err != nil {
			return err
		}
		os.Setenv(name, value)
	}
	go broadcastEnvChange()
	return nil
}

func getUserEnv(name string) string {
	if v := regGet(envKey, name); v != "" {
		return v
	}
	return os.Getenv(name)
}

// ---------- Ollama ----------

func findOllama() (cli, app string) {
	var dirs []string
	if p, err := exec.LookPath("ollama"); err == nil {
		dirs = append(dirs, filepath.Dir(p))
	}
	dirs = append(dirs,
		filepath.Join(localAppData(), "Programs", "Ollama"),
		filepath.Join(os.Getenv("ProgramFiles"), "Ollama"),
	)
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if cli == "" && fileExists(filepath.Join(d, "ollama.exe")) {
			cli = filepath.Join(d, "ollama.exe")
		}
		if app == "" && fileExists(filepath.Join(d, "ollama app.exe")) {
			app = filepath.Join(d, "ollama app.exe")
		}
	}
	return
}

func startOllama(cli, app string, env []string) error {
	var c *exec.Cmd
	if cli != "" {
		// Run the server hidden and detached so it keeps going if we close.
		c = exec.Command(cli, "serve")
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | newProcessGroup}
	} else {
		c = exec.Command(app)
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | newProcessGroup}
	}
	c.Env = env
	c.Dir = filepath.Dir(c.Path)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func stopOllama() error {
	out1, _ := hidden("taskkill", "/F", "/IM", "ollama app.exe").CombinedOutput()
	out2, err := hidden("taskkill", "/F", "/IM", "ollama.exe").CombinedOutput()
	// Ollama started with admin rights (or as a service) can't be closed by
	// a normal app: ask Windows for permission just for this.
	if denied := strings.Contains(strings.ToLower(string(out1)+string(out2)), "access is denied"); denied && !isElevated() {
		_, err = powershell(`$p = Start-Process -FilePath taskkill.exe -ArgumentList '/F','/IM','"ollama app.exe"','/IM','ollama.exe' -Verb RunAs -WindowStyle Hidden -Wait -PassThru; exit $p.ExitCode`)
	}
	return err
}

// isElevated reports whether this app is running as administrator.
func isElevated() bool {
	return hidden("net", "session").Run() == nil
}

func installOllama(ctx context.Context, h *jobHandle) error {
	tmp := filepath.Join(os.TempDir(), "OllamaSetup.exe")
	h.set(0, "Downloading the AI engine…")
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://ollama.com/download/OllamaSetup.exe", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't download Ollama. Check your internet connection (%v)", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 256*1024)
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			done += int64(n)
			if time.Since(last) > 300*time.Millisecond {
				last = time.Now()
				if total > 0 {
					h.set(float64(done)/float64(total)*0.9, fmt.Sprintf("Downloading the AI engine: %s of %s", humanBytes(done), humanBytes(total)))
				} else {
					h.set(-1, "Downloading the AI engine: "+humanBytes(done))
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return fmt.Errorf("download interrupted: %v", rerr)
		}
	}
	f.Close()
	if total > 0 && done < total {
		return fmt.Errorf("the download stopped early (%s of %s). Check your internet connection and press Retry", humanBytes(done), humanBytes(total))
	}
	h.set(0.92, "Installing (this takes a minute or two)…")
	_ = stopOllama() // the installer can't replace files that are in use
	time.Sleep(1500 * time.Millisecond)
	logFile := filepath.Join(os.TempDir(), "ollama-install.log")
	_ = os.Remove(logFile)
	args := []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-", "/CLOSEAPPLICATIONS", "/FORCECLOSEAPPLICATIONS", "/LOG=" + logFile}
	cliPath, _ := findOllama()
	needsAdmin := !isElevated() && cliPath != "" && strings.HasPrefix(strings.ToLower(cliPath), strings.ToLower(os.Getenv("ProgramFiles")))
	if needsAdmin {
		err = errors.New("requires elevation")
	} else {
		c := exec.CommandContext(ctx, tmp, args...)
		err = c.Run()
	}
	if err != nil && ctx.Err() == nil && strings.Contains(strings.ToLower(err.Error()), "elevation") {
		// The installer wants admin rights: ask Windows to show the prompt.
		h.set(0.93, "Windows is asking for permission to install. Click Yes.")
		_, err = powershell(`$p = Start-Process -FilePath $env:AICM_SETUP -ArgumentList $env:AICM_ARGS -Verb RunAs -Wait -PassThru; exit $p.ExitCode`,
			"AICM_SETUP="+tmp, "AICM_ARGS="+strings.Join(args, " "))
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		reason := installerExitReason(err)
		if tail := lastLines(logFile, 4); tail != "" {
			reason += "\nInstaller log:\n" + tail
		}
		return fmt.Errorf("the Ollama installer didn't finish: %s. You can also install it by hand from ollama.com/download", reason)
	}
	_ = os.Remove(tmp)
	for i := 0; i < 20; i++ {
		if cli, app := findOllama(); cli != "" || app != "" {
			h.set(0.97, "Installed")
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("Ollama was installed but couldn't be found. Try restarting your computer")
}

func installerExitReason(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		switch ee.ExitCode() {
		case 1:
			return "it couldn't start (exit code 1)"
		case 2:
			return "it was cancelled (exit code 2)"
		case 3, 4:
			return fmt.Sprintf("it hit an error while preparing (exit code %d)", ee.ExitCode())
		case 5:
			return "it was cancelled or Windows refused permission (exit code 5)"
		case 6:
			return "it was stopped by another program, possibly antivirus (exit code 6)"
		case 7, 8:
			return fmt.Sprintf("Ollama couldn't be closed or files were in use. Restart your computer and try again (exit code %d)", ee.ExitCode())
		}
		return fmt.Sprintf("exit code %d", ee.ExitCode())
	}
	return err.Error()
}

func lastLines(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r", "")), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// setOllamaTrayAutostart enables or disables the Ollama tray app's sign-in
// shortcut (the tray app is what downloads Ollama updates in the background).
func setOllamaTrayAutostart(on bool) {
	startup := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	lnk := filepath.Join(startup, "Ollama.lnk")
	off := lnk + ".disabled-by-ai-coding-manager"
	if on {
		if fileExists(off) && !fileExists(lnk) {
			_ = os.Rename(off, lnk)
		}
		return
	}
	if fileExists(lnk) {
		_ = os.Remove(off)
		_ = os.Rename(lnk, off)
	}
	_ = hidden("taskkill", "/F", "/IM", "ollama app.exe").Run()
}

func ollamaModelsDir() string {
	if d := getUserEnv("OLLAMA_MODELS"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ollama", "models")
}

// ---------- coding agent ----------

func findOpenCode() string {
	if p, err := exec.LookPath("opencode"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".opencode", "bin", "opencode.exe"),
		filepath.Join(os.Getenv("APPDATA"), "npm", "opencode.cmd"),
		filepath.Join(localAppData(), "Microsoft", "WinGet", "Links", "opencode.exe"),
		filepath.Join(home, "scoop", "shims", "opencode.exe"),
		filepath.Join(os.Getenv("ProgramData"), "chocolatey", "bin", "opencode.exe"),
		filepath.Join(localAppData(), "Programs", "opencode", "opencode.exe"),
	} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func findVSCode() string {
	for _, p := range []string{
		filepath.Join(localAppData(), "Programs", "Microsoft VS Code", "Code.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft VS Code", "Code.exe"),
	} {
		if fileExists(p) {
			return p
		}
	}
	if p, err := exec.LookPath("code"); err == nil {
		return p
	}
	return ""
}

func openInVSCode(path string) error {
	c := findVSCode()
	if c == "" {
		return errors.New("VS Code isn't installed")
	}
	if strings.HasSuffix(strings.ToLower(c), ".cmd") {
		return hidden("cmd.exe", "/c", c, path).Start()
	}
	return exec.Command(c, path).Start()
}

func batchSafe(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '"' {
			return -1
		}
		return r
	}, s)
}

func batchText(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("&|<>^\"%\r\n", r) {
			return -1
		}
		return r
	}, s)
}

// launchAgent opens a terminal in the project folder running OpenCode via
// `ollama launch`, which installs and configures OpenCode for Ollama.
func launchAgent(o LaunchOpts) error {
	if err := os.MkdirAll(o.ScriptDir, 0o755); err != nil {
		return err
	}
	script := filepath.Join(o.ScriptDir, "start-coding.cmd")
	body := strings.Join([]string{
		"@echo off",
		"chcp 65001 >nul",
		"title " + batchText(o.Title) + " - AI coding assistant",
		`cd /d "` + batchSafe(o.Dir) + `"`,
		"echo.",
		"echo   Starting your AI coding assistant in: " + batchText(o.Dir),
		"echo   Model: " + o.Model,
		"echo.",
		"echo   First time only: you may be asked to install OpenCode. Press Y or Enter to accept.",
		map[bool]string{false: "echo   Type what you want to build, and press Enter. Press Ctrl+C twice to quit.", true: "echo   This sets up OpenCode once. When it says it's done, close this window and go back to the app."}[o.ConfigOnly],
		"echo.",
		`"` + batchSafe(o.Ollama) + `" launch opencode --model ` + o.Model + map[bool]string{false: "", true: " --config"}[o.ConfigOnly],
		"echo.",
		"echo   Done. You can close this window.",
		"",
	}, "\r\n")
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		return err
	}
	if o.UseWT {
		if wt, err := exec.LookPath("wt.exe"); err == nil {
			c := exec.Command(wt)
			c.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`"%s" -w new --title "%s" -d "%s" cmd.exe /k ""%s""`,
				wt, batchText(o.Title), strings.TrimRight(o.Dir, `\`), script)}
			c.Env = o.Env
			if err := c.Start(); err == nil {
				go c.Wait()
				return nil
			}
		}
	}
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`cmd.exe /k ""%s""`, script), CreationFlags: createNewConsole}
	c.Env = o.Env
	c.Dir = o.Dir
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func pickFolder(title string) (string, error) {
	out, err := powershell(`Add-Type -AssemblyName System.Windows.Forms
$owner = New-Object System.Windows.Forms.Form -Property @{TopMost=$true; ShowInTaskbar=$false}
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = $env:AICM_TITLE
$d.ShowNewFolderButton = $true
if ($d.ShowDialog($owner) -eq [System.Windows.Forms.DialogResult]::OK) { $d.SelectedPath }`, "AICM_TITLE="+title)
	if err != nil {
		return "", errors.New("couldn't open the folder picker")
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return "", errors.New("no folder chosen")
	}
	return p, nil
}

// ---------- system info ----------

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func systemInfo() SysInfo {
	si := SysInfo{OS: "windows"}
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); r != 0 {
		si.RAMGB = float64(m.TotalPhys) / (1 << 30)
	}
	// nvidia-smi is the most accurate source when present.
	if p, err := exec.LookPath("nvidia-smi"); err == nil {
		if out, err := hidden(p, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits").Output(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				parts := strings.Split(line, ",")
				if len(parts) == 2 {
					mb, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
					if mb/1024 > si.VRAMGB {
						si.VRAMGB, si.GPU = mb/1024, strings.TrimSpace(parts[0])
					}
				}
			}
		}
	}
	if si.GPU == "" {
		out, err := powershell(`$ErrorActionPreference='SilentlyContinue'
Get-ChildItem 'HKLM:\SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}' | ForEach-Object {
  $p = Get-ItemProperty $_.PSPath
  if ($p.DriverDesc) {
    $m = $p.'HardwareInformation.qwMemorySize'
    if (-not $m) { $v = $p.'HardwareInformation.MemorySize'; if ($v -is [byte[]]) { $m = [BitConverter]::ToUInt32($v,0) } else { $m = $v } }
    "{0}|{1}" -f $p.DriverDesc, $m
  }
}`)
		if err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				parts := strings.SplitN(strings.TrimSpace(line), "|", 2)
				if len(parts) != 2 {
					continue
				}
				name := parts[0]
				low := strings.ToLower(name)
				if strings.Contains(low, "basic display") || strings.Contains(low, "remote") || strings.Contains(low, "virtual") || strings.Contains(low, "parsec") {
					continue
				}
				b, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				gb := b / (1 << 30)
				if si.GPU == "" || gb > si.VRAMGB {
					si.GPU, si.VRAMGB = name, gb
				}
			}
		}
	}
	if si.VRAMGB < 2 { // integrated graphics: treat as no dedicated memory
		si.VRAMGB = 0
	}
	return si
}

func diskFree(path string) (int64, error) {
	for path != "" {
		var free uint64
		if r, _, _ := procGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(u16(path))), uintptr(unsafe.Pointer(&free)), 0, 0); r != 0 {
			return int64(free), nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	return 0, errors.New("unknown")
}

// ---------- install / shortcuts / startup ----------

func setAutostart(on bool) error {
	if !on {
		regDelete(runKey, appID)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return regSet(runKey, appID, `"`+exe+`" --background`)
}

func createShortcuts(exe, icon string) error {
	_, err := powershell(`$w = New-Object -ComObject WScript.Shell
foreach ($dir in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Programs'))) {
  $s = $w.CreateShortcut((Join-Path $dir ($env:AICM_NAME + '.lnk')))
  $s.TargetPath = $env:AICM_EXE
  $s.WorkingDirectory = Split-Path $env:AICM_EXE
  $s.IconLocation = $env:AICM_ICON
  $s.Description = 'Manage your local AI coding assistant'
  $s.Save()
}`, "AICM_EXE="+exe, "AICM_ICON="+icon, "AICM_NAME="+appName)
	if err != nil {
		return errors.New("couldn't create shortcuts")
	}
	return nil
}

func isInstalled() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(installDir()))
}

// installSelf copies the app into the user's Programs folder, adds Desktop
// and Start menu shortcuts, then restarts from the new location.
func installSelf(icon string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dst := filepath.Join(installDir(), "LocalAICodingManager.exe")
	stableIcon := filepath.Join(installDir(), "icon.ico")
	if !isInstalled() {
		if err := os.MkdirAll(installDir(), 0o755); err != nil {
			return "", err
		}
		in, err := os.Open(exe)
		if err != nil {
			return "", err
		}
		defer in.Close()
		out, err := os.Create(dst + ".new")
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return "", err
		}
		out.Close()
		_ = os.Remove(dst)
		if err := os.Rename(dst+".new", dst); err != nil {
			return "", err
		}
	}
	if b, err := os.ReadFile(icon); err == nil {
		_ = os.WriteFile(stableIcon, b, 0o644)
	}
	if err := createShortcuts(dst, stableIcon); err != nil {
		return dst, err
	}
	if regGet(runKey, appID) != "" {
		_ = regSet(runKey, appID, `"`+dst+`" --background`)
	}
	if !isInstalled() {
		relaunch(dst)
	}
	return dst, nil
}

// relaunch starts exe a couple of seconds after we exit.
func relaunch(exe string) {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | detachedProcess,
		CmdLine: fmt.Sprintf(`cmd.exe /c ping -n 3 127.0.0.1 >nul & start "" "%s"`, exe)}
	_ = c.Start()
	go func() {
		time.Sleep(300 * time.Millisecond)
		if theApp != nil {
			theApp.requestQuit()
		}
	}()
}

func uninstallSelf() error {
	_, _ = powershell(`foreach ($dir in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Programs'))) {
  Remove-Item -LiteralPath (Join-Path $dir ($env:AICM_NAME + '.lnk')) -ErrorAction SilentlyContinue
}`, "AICM_NAME="+appName)
	regDelete(runKey, appID)
	if isInstalled() {
		c := exec.Command("cmd.exe")
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | detachedProcess,
			CmdLine: fmt.Sprintf(`cmd.exe /c ping -n 4 127.0.0.1 >nul & rmdir /s /q "%s"`, installDir())}
		_ = c.Start()
	}
	return nil
}

func openPath(p string) error { return exec.Command("explorer.exe", p).Start() }

func openURL(u string) error {
	return hidden("rundll32.exe", "url.dll,FileProtocolHandler", u).Start()
}

// ---------- window ----------

var enumFound uintptr

var enumCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return 1
	}
	buf := make([]uint16, 256)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 256)
	if syscall.UTF16ToString(buf) == appName {
		enumFound = hwnd
		return 0
	}
	return 1
})

// focusExisting brings our app window to the front if it's already open.
func focusExisting() bool {
	enumFound = 0
	procEnumWindows.Call(enumCB, 0)
	found := enumFound
	if found == 0 {
		return false
	}
	if ic, _, _ := procIsIconic.Call(found); ic != 0 {
		procShowWindow.Call(found, 9) // SW_RESTORE
	}
	procSetForegroundWindow.Call(found)
	return true
}

// findBrowser returns Edge (or Chrome) for checking pages.
func findBrowser() string {
	pf86, pf := os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")
	for _, b := range []string{
		filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(localAppData(), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
	} {
		if fileExists(b) {
			return b
		}
	}
	return ""
}

func openAppWindow(url, dataDir string) error {
	if theApp != nil && url == theApp.url() && focusExisting() {
		return nil
	}
	pf86, pf := os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")
	for _, b := range []string{
		filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(localAppData(), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(localAppData(), "Google", "Chrome", "Application", "chrome.exe"),
	} {
		if fileExists(b) {
			c := exec.Command(b, "--app="+url, "--user-data-dir="+filepath.Join(dataDir, "window"),
				"--window-size=1200,820", "--no-first-run", "--no-default-browser-check",
				"--disable-features=Translate,msEdgeSidebarV2,msHubApps", "--disable-sync",
				"--autoplay-policy=no-user-gesture-required") // the app's own window: sounds and read-aloud may start by themselves
			if err := c.Start(); err == nil {
				go c.Wait()
				return nil
			}
		}
	}
	return openURL(url)
}

// ---------- tray icon ----------

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            [16]byte
	BalloonIcon     uintptr
}

type point struct{ X, Y int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmCommand     = 0x0111
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	wmTray        = 0x8000 + 1
	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nifMessage    = 0x1
	nifIcon       = 0x2
	nifTip        = 0x4
	nifInfo       = 0x10
	mfString      = 0x0
	mfGrayed      = 0x1
	mfSeparator   = 0x800
	tpmReturnCmd  = 0x100
	tpmRightBtn   = 0x2
	tpmNoNotify   = 0x80
	idOpen        = 1
	idStartCoding = 2
	idEngineStart = 3
	idEngineStop  = 4
	idQuit        = 5
)

var (
	trayHwnd   uintptr
	trayData   notifyIconData
	trayReady  bool
	taskbarMsg uintptr
)

func notify(title, text string) {
	if !trayReady {
		return
	}
	d := trayData
	d.Flags = nifInfo
	copy(d.InfoTitle[:63], syscall.StringToUTF16(title))
	copy(d.Info[:255], syscall.StringToUTF16(text))
	d.InfoFlags = 0x1 // NIIF_INFO
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

func showTrayMenu(hwnd uintptr) {
	a := theApp
	running := false
	if _, err := a.ollama.Version(400 * time.Millisecond); err == nil {
		running = true
	}
	m, _, _ := procCreatePopupMenu.Call()
	add := func(id int, label string, flags uintptr) {
		procAppendMenuW.Call(m, mfString|flags, uintptr(id), uintptr(unsafe.Pointer(u16(label))))
	}
	add(idOpen, "Open "+appName, 0)
	coding := "Start coding"
	if p := a.cfg.get().Projects; len(p) > 0 {
		coding = "Start coding in " + p[0].Name
	}
	var codingFlags uintptr
	if a.cfg.get().DefaultModel == "" {
		codingFlags = mfGrayed
	}
	add(idStartCoding, coding, codingFlags)
	procAppendMenuW.Call(m, mfSeparator, 0, 0)
	if running {
		add(idEngineStop, "Stop AI engine (frees memory)", 0)
	} else {
		add(idEngineStart, "Start AI engine", 0)
	}
	procAppendMenuW.Call(m, mfSeparator, 0, 0)
	add(idQuit, "Quit", 0)
	procSetMenuDefaultItem.Call(m, idOpen, 0)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightBtn|tpmNoNotify, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procDestroyMenu.Call(m)
	procPostMessageW.Call(hwnd, 0, 0, 0)

	switch cmd {
	case idOpen:
		go a.showWindow()
	case idStartCoding:
		go func() {
			id := ""
			if p := a.cfg.get().Projects; len(p) > 0 {
				id = p[0].ID
			}
			if err := a.launch(id, "", a.cfg.get().LaunchMode); errors.Is(err, errNeedsOpenCode) {
				go a.showWindow()
			} else if err != nil {
				notify("Couldn't start coding", err.Error())
			}
		}()
	case idEngineStart:
		go func() {
			if err := a.startOllamaAndWait(45 * time.Second); err != nil {
				notify("AI engine", err.Error())
			}
		}()
	case idEngineStop:
		go func() { _ = stopOllama(); a.jobs.log("info", "Stopped the AI engine") }()
	case idQuit:
		a.requestQuit()
	}
}

func addTrayIcon() {
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&trayData)))
	trayReady = true
}

func wndProc(hwnd, message, wparam, lparam uintptr) uintptr {
	switch {
	case message == wmTray:
		switch lparam & 0xffff {
		case wmLButtonUp, wmLButtonDbl:
			go theApp.showWindow()
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case taskbarMsg != 0 && message == taskbarMsg: // Explorer restarted
		addTrayIcon()
		return 0
	case message == wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case message == wmDestroy:
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&trayData)))
		trayReady = false
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wparam, lparam)
	return r
}

func runTray(a *App) {
	done := make(chan struct{})
	go func() {
		// Window messages must be handled on the thread that made the window.
		runtime.LockOSThread()
		defer close(done)
		inst, _, _ := procGetModuleHandleW.Call(0)
		cls := u16("AICMTrayWindow")
		wc := wndClassEx{WndProc: syscall.NewCallback(wndProc), Instance: inst, ClassName: cls}
		wc.Size = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16(appName))), 0, 0, 0, 0, 0, 0, 0, inst, 0)
		if hwnd == 0 {
			<-a.quit
			return
		}
		trayHwnd = hwnd
		taskbarMsg, _, _ = procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
		icon, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(u16(a.iconPath))), 1, 0, 0, 0x10|0x40)
		trayData = notifyIconData{Wnd: hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray, Icon: icon}
		trayData.Size = uint32(unsafe.Sizeof(trayData))
		copy(trayData.Tip[:127], syscall.StringToUTF16(appName))
		addTrayIcon()

		go func() {
			<-a.quit
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		}()
		var m msg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	select {
	case <-a.quit:
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	case <-done:
	}
}
