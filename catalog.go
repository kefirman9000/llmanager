package main

import "strings"

// CatalogModel is a hand-picked model known to work well with coding agents
// (all support tool calling, which OpenCode needs).
type CatalogModel struct {
	Name    string  `json:"name"`    // Ollama tag
	Title   string  `json:"title"`   // friendly name
	Blurb   string  `json:"blurb"`   // one line, plain language
	SizeGB  float64 `json:"sizeGB"`  // approximate download size
	MoE     bool    `json:"moe"`     // mixture-of-experts: stays usable when partly in system RAM
	Tier    int     `json:"tier"`    // higher = smarter
	Fit     string  `json:"fit"`     // great | ok | slow | no  (computed)
	FitText string  `json:"fitText"` // computed
}

var catalog = []CatalogModel{
	{Name: "qwen3.6:27b", Title: "Qwen 3.6 27B", Blurb: "Best overall quality for coding if your graphics card has 24 GB.", SizeGB: 17, Tier: 6},
	{Name: "qwen3.6:35b-a3b", Title: "Qwen 3.6 35B-A3B", Blurb: "Nearly as smart as the 27B and much faster, even partly on system memory.", SizeGB: 23, MoE: true, Tier: 5},
	{Name: "qwen3-coder:30b", Title: "Qwen3 Coder 30B", Blurb: "A coding specialist. Quick, and handles big projects well.", SizeGB: 19, MoE: true, Tier: 4},
	{Name: "glm-4.7-flash", Title: "GLM 4.7 Flash", Blurb: "Strong all-rounder with a very long memory for large codebases.", SizeGB: 19, MoE: true, Tier: 4},
	{Name: "devstral:24b", Title: "Devstral 24B", Blurb: "Built specifically for coding agents that edit files.", SizeGB: 14, Tier: 3},
	{Name: "gpt-oss:20b", Title: "gpt-oss 20B", Blurb: "The best pick for computers with about 16 GB of memory.", SizeGB: 14, MoE: true, Tier: 3},
	{Name: "qwen3.5:9b", Title: "Qwen 3.5 9B", Blurb: "Small and quick. Good for older or lighter computers.", SizeGB: 6.6, Tier: 1},
}

// fitFor rates how well a model will run given GPU memory and system RAM (GB).
func fitFor(m CatalogModel, vramGB, ramGB float64) (string, string) {
	need := m.SizeGB + 2.5 // weights + working memory for a coding-size context
	switch {
	case vramGB >= need:
		return "great", "Runs fully on your graphics card. Fast."
	case vramGB+ramGB*0.7 >= need && m.MoE:
		if vramGB >= 6 {
			return "ok", "Shares your graphics card and system memory. Still fairly quick."
		}
		return "ok", "Runs on system memory. Usable speed thanks to its design."
	case vramGB+ramGB*0.7 >= need:
		return "slow", "Too big for your graphics card, so it will be slow."
	default:
		return "no", "Too big for this computer's memory."
	}
}

func rateCatalog(vramGB, ramGB float64) []CatalogModel {
	out := make([]CatalogModel, len(catalog))
	for i, m := range catalog {
		m.Fit, m.FitText = fitFor(m, vramGB, ramGB)
		out[i] = m
	}
	return out
}

// recommend picks the smartest model that runs well; falls back to the smallest.
func recommend(vramGB, ramGB float64) CatalogModel {
	rated := rateCatalog(vramGB, ramGB)
	var best *CatalogModel
	for _, want := range []string{"great", "ok"} {
		for i := range rated {
			m := &rated[i]
			if m.Fit == want && (best == nil || m.Tier > best.Tier) {
				best = m
			}
		}
		if best != nil {
			return *best
		}
	}
	return rated[len(rated)-1]
}

func catalogEntry(name string) *CatalogModel {
	for i := range catalog {
		if catalog[i].Name == name || catalog[i].Name+":latest" == name {
			return &catalog[i]
		}
	}
	return nil
}

// validModelName keeps names safe to pass on a command line.
func validModelName(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:/-", r)) {
			return false
		}
	}
	return !strings.HasPrefix(s, "-")
}
