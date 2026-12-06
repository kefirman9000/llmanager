package main

import "strings"

// CatalogModel is a hand-picked model. Coding models all support tool calling
// (the built-in assistant and OpenCode need it); chat models are for the Chat page.
type CatalogModel struct {
	Name    string   `json:"name"`    // Ollama tag
	Title   string   `json:"title"`   // friendly name
	Blurb   string   `json:"blurb"`   // one line, plain language
	SizeGB  float64  `json:"sizeGB"`  // approximate download size
	MoE     bool     `json:"moe"`     // mixture-of-experts: stays usable when partly in system RAM
	Tier    int      `json:"tier"`    // higher = smarter
	Kind    string   `json:"kind"`    // coding | chat
	Tags    []string `json:"tags"`    // filter tags: uncensored, thinking, vision, tools
	Fit     string   `json:"fit"`     // great | ok | slow | no  (computed)
	FitText string   `json:"fitText"` // computed
}

// Filter tags shown in the Models page.
const (
	tagUncensored = "uncensored" // refusals removed (abliterated / Dolphin-style)
	tagThinking   = "thinking"   // shows its reasoning
	tagVision     = "vision"     // can look at pictures
	tagTools      = "tools"      // can use tools, so it works with the coding assistant
)

func tags(t ...string) []string { return t }

var catalog = []CatalogModel{
	{Name: "qwen3.6:27b", Title: "Qwen 3.6 27B", Blurb: "Best overall quality for coding if your graphics card has 24 GB.", SizeGB: 17, Tier: 6, Tags: tags(tagTools, tagThinking)},
	{Name: "qwen3.6:35b-a3b", Title: "Qwen 3.6 35B-A3B", Blurb: "Nearly as smart as the 27B and much faster, even partly on system memory.", SizeGB: 23, MoE: true, Tier: 5, Tags: tags(tagTools, tagThinking)},
	{Name: "qwen3-coder:30b", Title: "Qwen3 Coder 30B", Blurb: "A coding specialist. Quick, and handles big projects well.", SizeGB: 19, MoE: true, Tier: 4, Tags: tags(tagTools)},
	{Name: "glm-4.7-flash", Title: "GLM 4.7 Flash", Blurb: "Strong all-rounder with a very long memory for large codebases.", SizeGB: 19, MoE: true, Tier: 4, Tags: tags(tagTools, tagThinking)},
	{Name: "devstral:24b", Title: "Devstral 24B", Blurb: "Built specifically for coding agents that edit files.", SizeGB: 14, Tier: 3, Tags: tags(tagTools)},
	{Name: "gpt-oss:20b", Title: "gpt-oss 20B", Blurb: "The best pick for computers with about 16 GB of memory.", SizeGB: 14, MoE: true, Tier: 3, Tags: tags(tagTools, tagThinking)},
	{Name: "qwen3.5:9b", Title: "Qwen 3.5 9B", Blurb: "Small and quick. Good for older or lighter computers.", SizeGB: 6.6, Tier: 1, Tags: tags(tagTools, tagThinking, tagVision)},
}

// chatCatalog holds models picked for talking, writing and questions rather
// than editing files. Sizes are the default download from ollama.com.
var chatCatalog = []CatalogModel{
	// Standard models
	{Name: "qwen3.8:27b", Title: "Qwen 3.8 27B", Blurb: "The newest Qwen. Excellent at almost everything, and can look at pictures.", SizeGB: 18, Tier: 6, Tags: tags(tagThinking, tagVision, tagTools)},
	{Name: "gemma4:31b", Title: "Gemma 4 31B", Blurb: "Google's biggest Gemma. Thoughtful, well-written answers.", SizeGB: 20, Tier: 6, Tags: tags(tagThinking, tagVision, tagTools)},
	{Name: "gemma4:26b", Title: "Gemma 4 26B", Blurb: "Almost as good as the 31B and much faster, even partly on system memory.", SizeGB: 19, MoE: true, Tier: 5, Tags: tags(tagThinking, tagVision, tagTools)},
	{Name: "mistral-small3.2:24b", Title: "Mistral Small 3.2 24B", Blurb: "Friendly, direct writer that follows instructions closely.", SizeGB: 15, Tier: 4, Tags: tags(tagVision, tagTools)},
	{Name: "gemma4:12b", Title: "Gemma 4 12B", Blurb: "A great everyday chat model for graphics cards with 8 to 16 GB.", SizeGB: 8, Tier: 3, Tags: tags(tagThinking, tagVision, tagTools)},
	{Name: "gemma4:e4b", Title: "Gemma 4 E4B", Blurb: "Small and quick. Good for older or lighter computers.", SizeGB: 9.6, Tier: 2, Tags: tags(tagThinking, tagVision, tagTools)},
	// Uncensored models
	{Name: "huihui_ai/Qwen3.8-abliterated:27b", Title: "Qwen 3.8 27B Uncensored", Blurb: "Qwen 3.8 with its refusals removed. Top quality, no lectures.", SizeGB: 18, Tier: 6, Tags: tags(tagUncensored, tagThinking)},
	{Name: "huihui_ai/Qwen3.6-abliterated:35b-a3b", Title: "Qwen 3.6 35B-A3B Uncensored", Blurb: "Fast and smart without refusals, even partly on system memory.", SizeGB: 24, MoE: true, Tier: 5, Tags: tags(tagUncensored, tagThinking, tagVision)},
	{Name: "huihui_ai/gemma-4-abliterated:26b", Title: "Gemma 4 26B Uncensored", Blurb: "Gemma 4 with its refusals removed. Fast for its size.", SizeGB: 18, MoE: true, Tier: 5, Tags: tags(tagUncensored, tagVision)},
	{Name: "huihui_ai/gemma-4-abliterated:12b", Title: "Gemma 4 12B Uncensored", Blurb: "A good uncensored all-rounder for mid-range graphics cards.", SizeGB: 7.6, Tier: 3, Tags: tags(tagUncensored, tagVision)},
	{Name: "abliterant/qwen3.5-rana:9b", Title: "Qwen 3.5 9B Uncensored (Rana)", Blurb: "Small uncensored model that still thinks, sees pictures and uses tools.", SizeGB: 6.5, Tier: 2, Tags: tags(tagUncensored, tagThinking, tagVision, tagTools)},
	{Name: "dolphin3:8b", Title: "Dolphin 3 8B", Blurb: "The classic uncensored chat model. Light and quick.", SizeGB: 4.9, Tier: 1, Tags: tags(tagUncensored)},
}

func init() {
	for i := range catalog {
		catalog[i].Kind = "coding"
	}
	for i := range chatCatalog {
		chatCatalog[i].Kind = "chat"
	}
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

func rateList(list []CatalogModel, vramGB, ramGB float64) []CatalogModel {
	out := make([]CatalogModel, len(list))
	for i, m := range list {
		m.Fit, m.FitText = fitFor(m, vramGB, ramGB)
		out[i] = m
	}
	return out
}

func rateCatalog(vramGB, ramGB float64) []CatalogModel { return rateList(catalog, vramGB, ramGB) }

func rateChatCatalog(vramGB, ramGB float64) []CatalogModel {
	return rateList(chatCatalog, vramGB, ramGB)
}

// recommend picks the smartest coding model that runs well; falls back to the smallest.
func recommend(vramGB, ramGB float64) CatalogModel {
	return bestOf(rateCatalog(vramGB, ramGB))
}

// recommendChat picks the smartest standard (not uncensored) chat model that runs well.
func recommendChat(vramGB, ramGB float64) CatalogModel {
	var std []CatalogModel
	for _, m := range rateChatCatalog(vramGB, ramGB) {
		if !m.Has(tagUncensored) {
			std = append(std, m)
		}
	}
	return bestOf(std)
}

// Has reports whether the model carries a filter tag.
func (m CatalogModel) Has(tag string) bool {
	for _, t := range m.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

func bestOf(rated []CatalogModel) CatalogModel {
	var smallest *CatalogModel
	for i := range rated {
		if smallest == nil || rated[i].SizeGB < smallest.SizeGB {
			smallest = &rated[i]
		}
	}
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
	if smallest == nil {
		return CatalogModel{}
	}
	return *smallest
}

// catalogEntry finds a model in either list. Ollama names are case-insensitive.
func catalogEntry(name string) *CatalogModel {
	name = strings.ToLower(name)
	for _, list := range [][]CatalogModel{catalog, chatCatalog} {
		for i := range list {
			n := strings.ToLower(list[i].Name)
			if n == name || n+":latest" == name {
				return &list[i]
			}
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
