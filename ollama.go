package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// ollamaClient talks to the local Ollama server's HTTP API.
type ollamaClient struct {
	base string
	hc   *http.Client
}

func newOllamaClient() *ollamaClient {
	base := ollamaBaseURL(os.Getenv("OLLAMA_HOST"))
	// Never route local traffic through a system proxy.
	tr := &http.Transport{Proxy: nil}
	return &ollamaClient{base: base, hc: &http.Client{Transport: tr}}
}

// ollamaBaseURL turns OLLAMA_HOST (which may be "0.0.0.0", ":11434",
// "http://0.0.0.0:11434", "localhost" ...) into an address we can connect to.
func ollamaBaseURL(env string) string {
	h := strings.TrimSpace(env)
	scheme := "http"
	if i := strings.Index(h, "://"); i >= 0 {
		scheme, h = h[:i], h[i+3:]
	}
	h = strings.TrimRight(h, "/")
	if i := strings.IndexByte(h, '/'); i >= 0 {
		h = h[:i]
	}
	host, port := h, "11434"
	if i := strings.LastIndexByte(h, ':'); i >= 0 && !strings.HasSuffix(h, "]") {
		host, port = h[:i], h[i+1:]
		if port == "" {
			port = "11434"
		}
	}
	switch strings.Trim(host, "[]") {
	case "", "0.0.0.0", "::", "localhost":
		host = "127.0.0.1"
	}
	if scheme != "https" {
		scheme = "http"
	}
	return scheme + "://" + host + ":" + port
}

func (c *ollamaClient) get(ctx context.Context, path string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", c.base+path, nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return apiError(resp)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func apiError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return errors.New(e.Error)
	}
	return fmt.Errorf("AI engine replied %s", resp.Status)
}

// Version returns the running server's version, or an error if it isn't running.
func (c *ollamaClient) Version(timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var v struct {
		Version string `json:"version"`
	}
	if err := c.get(ctx, "/api/version", &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

type LocalModel struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
	Details    struct {
		Family            string `json:"family"`
		ParameterSize     string `json:"parameter_size"`
		QuantizationLevel string `json:"quantization_level"`
	} `json:"details"`
}

func (c *ollamaClient) Models() ([]LocalModel, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var r struct {
		Models []LocalModel `json:"models"`
	}
	if err := c.get(ctx, "/api/tags", &r); err != nil {
		return nil, err
	}
	return r.Models, nil
}

type RunningModel struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	SizeVRAM  int64     `json:"size_vram"`
	ExpiresAt time.Time `json:"expires_at"`
	Context   int       `json:"context_length"`
}

func (c *ollamaClient) Running() ([]RunningModel, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var r struct {
		Models []RunningModel `json:"models"`
	}
	if err := c.get(ctx, "/api/ps", &r); err != nil {
		return nil, err
	}
	return r.Models, nil
}

// Pull downloads a model, calling progress with (fraction, human text).
func (c *ollamaClient) Pull(ctx context.Context, name string, progress func(float64, string)) error {
	body, _ := json.Marshal(map[string]any{"model": name, "stream": true})
	req, _ := http.NewRequestWithContext(ctx, "POST", c.base+"/api/pull", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return friendlyPullError(name, apiError(resp).Error())
	}
	// Track every layer so the bar reflects the whole download, not one blob.
	type layer struct{ total, done int64 }
	layers := map[string]*layer{}
	var order []string
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	start := time.Now()
	for sc.Scan() {
		var m struct {
			Status    string `json:"status"`
			Digest    string `json:"digest"`
			Total     int64  `json:"total"`
			Completed int64  `json:"completed"`
			Error     string `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if m.Error != "" {
			return friendlyPullError(name, m.Error)
		}
		if m.Digest != "" && m.Total > 0 {
			l, ok := layers[m.Digest]
			if !ok {
				l = &layer{}
				layers[m.Digest] = l
				order = append(order, m.Digest)
			}
			l.total, l.done = m.Total, m.Completed
		}
		var total, done int64
		for _, d := range order {
			total += layers[d].total
			done += layers[d].done
		}
		switch {
		case total > 0 && m.Digest != "":
			text := fmt.Sprintf("Downloading %s of %s", humanBytes(done), humanBytes(total))
			if secs := time.Since(start).Seconds(); secs > 3 && done > 0 {
				rate := float64(done) / secs
				text += fmt.Sprintf(" · %s/s", humanBytes(int64(rate)))
				if rate > 0 && total > done {
					left := time.Duration(float64(total-done)/rate) * time.Second
					if left < time.Minute {
						text += " · less than a minute left"
					} else {
						text += " · about " + humanDuration(left) + " left"
					}
				}
			}
			progress(float64(done)/float64(total), text)
		case strings.HasPrefix(m.Status, "verifying"):
			progress(0.99, "Checking the download…")
		case strings.HasPrefix(m.Status, "writing"), strings.HasPrefix(m.Status, "removing"):
			progress(0.995, "Finishing up…")
		case m.Status == "success":
			progress(1, "Ready")
		case strings.HasPrefix(m.Status, "pulling manifest"):
			progress(-1, "Contacting the model library…")
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the download was interrupted (%v). This happens if the AI engine restarts or the connection drops. Press Retry and it will continue where it stopped", err)
	}
	return nil
}

func friendlyPullError(name, e string) error {
	low := strings.ToLower(e)
	switch {
	case strings.Contains(low, "file does not exist") || strings.Contains(low, "not found"):
		return fmt.Errorf("couldn't find a model called %q in the Ollama library. Check the spelling (for example qwen3.6:27b). Details: %s", name, e)
	case strings.Contains(low, "no space"):
		return errors.New("your disk is full. Free up space or delete a model you no longer use, then try again")
	case strings.Contains(low, "newer version"):
		return fmt.Errorf("this model needs a newer AI engine. Update Ollama on the Health page, then try again. Details: %s", e)
	}
	return fmt.Errorf("the model library said: %s", e)
}

func (c *ollamaClient) Delete(name string) error {
	body, _ := json.Marshal(map[string]string{"model": name})
	req, _ := http.NewRequest("DELETE", c.base+"/api/delete", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return apiError(resp)
	}
	return nil
}

// Unload frees a model from memory right away.
func (c *ollamaClient) Unload(name string) error {
	body, _ := json.Marshal(map[string]any{"model": name, "keep_alive": 0})
	resp, err := c.hc.Post(c.base+"/api/generate", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return apiError(resp)
	}
	return nil
}

type TestResult struct {
	Reply         string  `json:"reply"`
	TokensPerSec  float64 `json:"tokensPerSec"`
	LoadSeconds   float64 `json:"loadSeconds"`
	TotalSeconds  float64 `json:"totalSeconds"`
	Verdict       string  `json:"verdict"`
	OnGPUFraction float64 `json:"onGpuFraction"`
}

// Test sends a tiny coding prompt and measures speed.
func (c *ollamaClient) Test(ctx context.Context, name string) (*TestResult, error) {
	body, _ := json.Marshal(map[string]any{
		"model":   name,
		"prompt":  "Write a Python function that checks whether a number is prime. Reply with only the code.",
		"stream":  false,
		"think":   false,
		"options": map[string]any{"num_predict": 160},
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", c.base+"/api/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		err := apiError(resp)
		// Some models reject the think flag; retry without it.
		if strings.Contains(strings.ToLower(err.Error()), "think") {
			return c.testNoThink(ctx, name)
		}
		return nil, err
	}
	return decodeTest(resp.Body, c, name)
}

func (c *ollamaClient) testNoThink(ctx context.Context, name string) (*TestResult, error) {
	body, _ := json.Marshal(map[string]any{
		"model":   name,
		"prompt":  "Write a Python function that checks whether a number is prime. Reply with only the code.",
		"stream":  false,
		"options": map[string]any{"num_predict": 160},
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", c.base+"/api/generate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, apiError(resp)
	}
	return decodeTest(resp.Body, c, name)
}

func decodeTest(r io.Reader, c *ollamaClient, name string) (*TestResult, error) {
	var g struct {
		Response      string `json:"response"`
		Thinking      string `json:"thinking"`
		EvalCount     int64  `json:"eval_count"`
		EvalDuration  int64  `json:"eval_duration"`
		LoadDuration  int64  `json:"load_duration"`
		TotalDuration int64  `json:"total_duration"`
	}
	if err := json.NewDecoder(r).Decode(&g); err != nil {
		return nil, err
	}
	res := &TestResult{Reply: strings.TrimSpace(g.Response), LoadSeconds: float64(g.LoadDuration) / 1e9, TotalSeconds: float64(g.TotalDuration) / 1e9}
	if res.Reply == "" && g.Thinking != "" {
		res.Reply = "(The model was still thinking when the test ended. That's normal for reasoning models.)"
	}
	if g.EvalDuration > 0 {
		res.TokensPerSec = float64(g.EvalCount) / (float64(g.EvalDuration) / 1e9)
	}
	if run, err := c.Running(); err == nil {
		for _, m := range run {
			if m.Name == name && m.Size > 0 {
				res.OnGPUFraction = float64(m.SizeVRAM) / float64(m.Size)
			}
		}
	}
	switch t := res.TokensPerSec; {
	case t >= 25:
		res.Verdict = "Fast. This model will feel snappy."
	case t >= 10:
		res.Verdict = "Good. Comfortable for everyday coding."
	case t >= 4:
		res.Verdict = "Usable, but you'll be waiting on longer tasks. A smaller model would feel quicker."
	default:
		res.Verdict = "Slow on this computer. Try a smaller model from the recommended list."
	}
	return res, nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func humanDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		m := int(d.Minutes() + 0.5)
		if m == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", m)
	default:
		return fmt.Sprintf("%.1f hours", d.Hours())
	}
}

// versionAtLeast compares dotted versions like "0.15.2" >= "0.15".
func versionAtLeast(have, want string) bool {
	parse := func(s string) []int {
		s = strings.TrimPrefix(strings.TrimSpace(s), "v")
		if i := strings.IndexAny(s, "-+ "); i >= 0 {
			s = s[:i]
		}
		var out []int
		for _, p := range strings.Split(s, ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	h, w := parse(have), parse(want)
	for i := 0; i < len(w) || i < len(h); i++ {
		var a, b int
		if i < len(h) {
			a = h[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return a > b
		}
	}
	return true
}
