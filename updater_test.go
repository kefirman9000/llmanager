package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.5.0", "1.4.0", true}, {"v1.10.0", "1.9.9", true}, {"1.5", "1.5.0", false}, {"1.4.9", "1.5.0", false}, {"2.0.0-beta", "1.9.0", true}} {
		if got := versionNewer(c.a, c.b); got != c.want {
			t.Errorf("versionNewer(%q,%q)=%v", c.a, c.b, got)
		}
	}
}

func TestCheckUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/repos/" + updateRepo + "/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.0.0","body":"- faster","html_url":"x","assets":[{"name":"LocalAICodingManager.exe","browser_download_url":"%s/exe","size":10},{"name":"LocalAICodingManager.exe.sha256","browser_download_url":"%s/sha"}]}`, base, base)
		case "/sha":
			fmt.Fprint(w, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  LocalAICodingManager.exe\n")
		}
	}))
	defer srv.Close()
	old := updateAPI
	updateAPI = srv.URL
	defer func() { updateAPI = old }()
	a := &App{cfg: &configStore{}, jobs: newJobManager()}
	u, err := a.checkUpdate(context.Background())
	if err != nil || !u.Available || u.Latest != "9.0.0" || u.Notes != "- faster" {
		t.Fatalf("%+v %v", u, err)
	}
	updMu.Lock()
	sha := updInfo.assetSHA
	updMu.Unlock()
	if len(sha) != 64 {
		t.Errorf("checksum not read: %q", sha)
	}
	a.cfg.cfg.Offline = true
	if _, err := a.checkUpdate(context.Background()); err == nil {
		t.Error("checked for updates in offline mode")
	}
}

func TestSwapExe(t *testing.T) {
	d := t.TempDir()
	target, nw := filepath.Join(d, "app.exe"), filepath.Join(d, "new.bin")
	os.WriteFile(target, []byte("old"), 0o755)
	os.WriteFile(nw, []byte("new"), 0o644)
	if err := swapExe(nw, target); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target = %q", b)
	}
	if b, _ := os.ReadFile(target + ".old"); string(b) != "old" {
		t.Errorf("old copy = %q", b)
	}
}
