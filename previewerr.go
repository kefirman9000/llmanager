package main

// Catching errors in web pages: every page the preview shows gets a tiny
// script that reports JavaScript errors, failed promises, console.error
// messages and files that didn't load back to the app. The Code page shows
// them with an "Ask the assistant to fix this" button, the assistant can read
// them (preview_errors tool), and after the assistant changes a web page,
// Auto-check opens it in a hidden browser for a few seconds to catch errors
// that only happen when the page runs.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type PreviewError struct {
	Time    int64  `json:"time"`
	Page    string `json:"page"`
	Kind    string `json:"kind"` // error | rejection | console | resource
	Message string `json:"message"`
	Source  string `json:"source,omitempty"` // project file
	Line    int    `json:"line,omitempty"`
	Col     int    `json:"col,omitempty"`
	Stack   string `json:"stack,omitempty"`
	Count   int    `json:"count"`
	Run     string `json:"-"` // which automatic check caught it ("" = the user's preview)
}

type previewErrLog struct {
	mu    sync.Mutex
	items []PreviewError
	seq   int
}

var (
	prevErrMu sync.Mutex
	prevErrs  = map[string]*previewErrLog{}
)

func errLogFor(projectID string) *previewErrLog {
	prevErrMu.Lock()
	defer prevErrMu.Unlock()
	l := prevErrs[projectID]
	if l == nil {
		l = &previewErrLog{}
		prevErrs[projectID] = l
	}
	return l
}

func (l *previewErrLog) add(e PreviewError) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.items {
		it := &l.items[i]
		if it.Run == e.Run && it.Page == e.Page && it.Message == e.Message && it.Source == e.Source && it.Line == e.Line {
			it.Count++
			it.Time = e.Time
			l.seq++
			return
		}
	}
	e.Count = 1
	l.items = append(l.items, e)
	if len(l.items) > 60 {
		l.items = l.items[len(l.items)-60:]
	}
	l.seq++
}

// list returns errors from one automatic check run, or from the user's own
// preview when run is "".
func (l *previewErrLog) list(run string) ([]PreviewError, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []PreviewError{}
	for _, e := range l.items {
		if e.Run == run {
			out = append(out, e)
		}
	}
	return out, l.seq
}

func (l *previewErrLog) clear(run string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := l.items[:0]
	for _, e := range l.items {
		if e.Run != run {
			keep = append(keep, e)
		}
	}
	l.items = keep
	l.seq++
}

const reporterJS = `<script>/* added by the preview to catch errors; not part of your file */(function(){var K=%q,n=0;
function s(o){if(n++>40)return;o.href=location.href;var b=JSON.stringify(o);try{if(!(navigator.sendBeacon&&navigator.sendBeacon(K,b)))fetch(K,{method:"POST",body:b,keepalive:true,mode:"no-cors"})}catch(e){}}
function t(a){try{return a instanceof Error?(a.stack||a.message):typeof a==="object"?JSON.stringify(a):String(a)}catch(e){return String(a)}}
addEventListener("error",function(e){var g=e.target;if(g&&g!==window&&g.nodeType===1){var u=g.src||g.href||"";if(u)s({kind:"resource",message:"Couldn't load "+g.tagName.toLowerCase()+" "+u,source:u});return}
s({kind:"error",message:e.message||"Script error",source:e.filename||"",line:e.lineno||0,col:e.colno||0,stack:e.error&&e.error.stack||""})},true);
addEventListener("unhandledrejection",function(e){var r=e.reason;s({kind:"rejection",message:"Unhandled promise rejection: "+(r&&r.message||t(r)),stack:r&&r.stack||""})});
var ce=console.error;console.error=function(){try{s({kind:"console",message:[].map.call(arguments,t).join(" ").slice(0,2000)})}catch(e){}return ce.apply(console,arguments)};})();</script>`

var headRe = regexp.MustCompile(`(?i)<head[^>]*>`)

// injectReporter adds the error reporter at the very top of a page, so it
// catches errors from every script that follows.
func injectReporter(html []byte, reportURL string) []byte {
	js := []byte(fmt.Sprintf(reporterJS, reportURL))
	if loc := headRe.FindIndex(html); loc != nil {
		out := append([]byte{}, html[:loc[1]]...)
		out = append(out, js...)
		return append(out, html[loc[1]:]...)
	}
	return append(js, html...)
}

// handlePreviewReport receives a report from a page in the preview.
// Path: /<key>/__report/<projectID>
func (a *App) handlePreviewReport(w http.ResponseWriter, r *http.Request, projectID string) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method != "POST" || a.project(projectID) == nil {
		w.WriteHeader(204)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	var e struct {
		Kind, Message, Source, Stack, Href string
		Line, Col                          int
	}
	if json.Unmarshal(body, &e) != nil || e.Message == "" {
		w.WriteHeader(204)
		return
	}
	base := fmt.Sprintf("http://127.0.0.1:%d/%s/%s/", a.previewPort, a.previewKey, projectID)
	rel := func(u string) string {
		u = strings.SplitN(strings.SplitN(u, "?", 2)[0], "#", 2)[0]
		if strings.HasPrefix(u, base) {
			return strings.TrimPrefix(u, base)
		}
		return u
	}
	page := rel(e.Href)
	if page == "" {
		page = "index.html"
	}
	run := ""
	if m := regexp.MustCompile(`aicm_check=([0-9a-f]+)`).FindStringSubmatch(e.Href); m != nil {
		run = m[1]
	}
	clip := func(s string, n int) string {
		if len(s) > n {
			return s[:n] + "…"
		}
		return s
	}
	msg := e.Message
	for _, u := range []string{base} {
		msg = strings.ReplaceAll(msg, u, "")
	}
	stack := strings.ReplaceAll(e.Stack, base, "")
	noRun := regexp.MustCompile(`\?aicm_check=[0-9a-f]+`)
	stack, msg = noRun.ReplaceAllString(stack, ""), noRun.ReplaceAllString(msg, "")
	errLogFor(projectID).add(PreviewError{Time: time.Now().UnixMilli(), Page: page, Kind: e.Kind, Message: clip(msg, 600),
		Source: rel(e.Source), Line: e.Line, Col: e.Col, Stack: clip(stack, 1500), Run: run})
	w.WriteHeader(204)
}

// formatPreviewErrors turns errors into text for the assistant.
func formatPreviewErrors(errs []PreviewError) string {
	var b strings.Builder
	for _, e := range errs {
		where := ""
		if e.Source != "" {
			where = " (" + e.Source
			if e.Line > 0 {
				where += fmt.Sprintf(":%d:%d", e.Line, e.Col)
			}
			where += ")"
		}
		times := ""
		if e.Count > 1 {
			times = fmt.Sprintf(" [%d times]", e.Count)
		}
		fmt.Fprintf(&b, "- %s: %s%s%s\n", e.Page, e.Message, where, times)
		if e.Stack != "" && e.Kind != "console" {
			lines := strings.Split(strings.TrimSpace(e.Stack), "\n")
			if len(lines) > 5 {
				lines = lines[:5]
			}
			for _, l := range lines {
				if l = strings.TrimSpace(l); l != "" && !strings.Contains(e.Message, l) {
					b.WriteString("    " + l + "\n")
				}
			}
		}
	}
	return b.String()
}

// pageCheck opens web pages in a hidden browser for a few seconds and
// returns the errors they report. Skipped if no browser is found.
func (a *App) pageCheck(ctx context.Context, p *Project, pages []string) (ran bool, errs []PreviewError) {
	browser := findBrowser()
	if browser == "" || a.previewPort == 0 || len(pages) == 0 {
		return false, nil
	}
	run := newToken()[:12]
	log := errLogFor(p.ID)
	defer log.clear(run)
	profile := filepath.Join(a.dataDir, "page-check-browser")
	for _, page := range pages {
		if ctx.Err() != nil {
			return false, nil
		}
		u := a.previewURL(p.ID, page) + "?aicm_check=" + run
		c := hiddenCmd(browser, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
			"--mute-audio", "--disable-extensions", "--disable-sync", "--user-data-dir="+profile, "--window-size=1280,800", u)
		c.Stdout, c.Stderr = io.Discard, io.Discard
		g, err := startGrouped(c)
		if err != nil {
			return false, nil
		}
		ran = true
		done := make(chan struct{})
		go func() { _ = c.Wait(); close(done) }()
		select {
		case <-time.After(4500 * time.Millisecond):
		case <-ctx.Done():
		case <-done:
		}
		g.Close()
		<-done
	}
	time.Sleep(200 * time.Millisecond) // let the last reports arrive
	errs, _ = log.list(run)
	return ran, errs
}

// pagesToCheck picks which web pages to open after a change: changed pages,
// or index.html if scripts or styles changed.
func pagesToCheck(root string, changed []string) []string {
	// Pages built by a bundler (Vite, webpack, Next...) only work through
	// their dev server, not as plain files.
	if b, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		for _, k := range []string{`"vite"`, `"webpack"`, `"next"`, `"parcel"`, `"react-scripts"`, `"@angular/core"`, `"svelte"`, `"astro"`} {
			if strings.Contains(string(b), k) {
				return nil
			}
		}
	}
	var pages []string
	web := false
	for _, f := range changed {
		low := strings.ToLower(f)
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
			continue
		}
		switch filepath.Ext(low) {
		case ".html", ".htm":
			if !strings.Contains(low, "node_modules/") {
				pages = append(pages, f)
			}
		case ".js", ".mjs", ".css", ".json", ".svg":
			web = true
		}
	}
	if len(pages) == 0 && web {
		if _, err := os.Stat(filepath.Join(root, "index.html")); err == nil {
			pages = []string{"index.html"}
		}
	}
	if len(pages) > 3 {
		pages = pages[:3]
	}
	return pages
}
