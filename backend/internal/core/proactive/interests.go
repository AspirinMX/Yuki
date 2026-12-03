package proactive

import "strings"

// InterestTopic represents one user-selectable interest card presented during onboarding
// and mapped to self-hosted NewsNow source IDs (zero Tavily cost).
type InterestTopic struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Subtitle    string   `json:"subtitle"`
	Icon        string   `json:"icon"`
	NewsSources []string `json:"-"`
}

var catalog = []InterestTopic{
	{
		ID:          "tech_ai",
		Label:       "AI 与科技",
		Subtitle:    "前沿模型、科技动态与产品",
		Icon:        "sparkles",
		NewsSources: []string{"hackernews", "36kr", "ithome"},
	},
	{
		ID:          "dev_code",
		Label:       "编程与开源",
		Subtitle:    "GitHub 热门、极客社区",
		Icon:        "code",
		NewsSources: []string{"github-trending-today", "v2ex", "juejin"},
	},
	{
		ID:          "digital",
		Label:       "数码硬件",
		Subtitle:    "手机、效率工具与好物",
		Icon:        "phone",
		NewsSources: []string{"ithome", "sspai", "coolapk"},
	},
	{
		ID:          "finance",
		Label:       "财经与商业",
		Subtitle:    "市场快讯、创投与经济",
		Icon:        "trending",
		NewsSources: []string{"wallstreetcn-quick", "cls-telegraph", "36kr-quick"},
	},
	{
		ID:          "social",
		Label:       "社会与热榜",
		Subtitle:    "大家正在讨论的新鲜事",
		Icon:        "flame",
		NewsSources: []string{"zhihu", "weibo", "toutiao"},
	},
	{
		ID:          "acg_gaming",
		Label:       "游戏与二次元",
		Subtitle:    "主机、PC、B站热门",
		Icon:        "game",
		NewsSources: []string{"bilibili-hot-search", "steam", "tieba"},
	},
	{
		ID:          "movies_culture",
		Label:       "影视与书单",
		Subtitle:    "高分电影、剧集与热议",
		Icon:        "film",
		NewsSources: []string{"douban", "zhihu", "bilibili-hot-search"},
	},
	{
		ID:          "science",
		Label:       "科学探索",
		Subtitle:    "奇闻趣事、天文与新知",
		Icon:        "planet",
		NewsSources: []string{"solidot", "hackernews", "zhihu"},
	},
	{
		ID:          "lifestyle",
		Label:       "效率与生活",
		Subtitle:    "实用技巧、日常灵感",
		Icon:        "cafe",
		NewsSources: []string{"sspai", "zhihu", "weibo"},
	},
}

var catalogByID = func() map[string]InterestTopic {
	m := make(map[string]InterestTopic, len(catalog))
	for _, t := range catalog {
		m[t.ID] = t
	}
	return m
}()

// InterestCatalog returns a copy of the canonical interest card catalog.
func InterestCatalog() []InterestTopic {
	out := make([]InterestTopic, len(catalog))
	for i, t := range catalog {
		cp := t
		cp.NewsSources = append([]string(nil), t.NewsSources...)
		out[i] = cp
	}
	return out
}

// NormalizeInterests validates and deduplicates interest topic IDs while preserving selection order.
func NormalizeInterests(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		key := strings.ToLower(strings.TrimSpace(item))
		if key == "" {
			continue
		}
		if _, ok := catalogByID[key]; !ok {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	return out
}

// NewsSourcesForInterests resolves unique NewsNow source IDs backing the given user interest IDs.
func NewsSourcesForInterests(interestIDs []string) []string {
	normalized := NormalizeInterests(interestIDs)
	if len(normalized) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	var sources []string
	for _, id := range normalized {
		topic := catalogByID[id]
		for _, src := range topic.NewsSources {
			if _, ok := seen[src]; ok {
				continue
			}
			seen[src] = struct{}{}
			sources = append(sources, src)
		}
	}
	return sources
}

// SourceDisplayName returns a concise human-readable Chinese/platform label for a NewsNow source ID.
func SourceDisplayName(sourceID string) string {
	switch strings.ToLower(strings.TrimSpace(sourceID)) {
	case "hackernews":
		return "Hacker News"
	case "github-trending-today":
		return "GitHub Trending"
	case "36kr", "36kr-quick":
		return "36氪"
	case "ithome":
		return "IT之家"
	case "v2ex":
		return "V2EX"
	case "juejin":
		return "稀土掘金"
	case "sspai":
		return "少数派"
	case "coolapk":
		return "酷安"
	case "wallstreetcn-quick":
		return "华尔街见闻"
	case "cls-telegraph":
		return "财联社"
	case "zhihu":
		return "知乎热榜"
	case "weibo":
		return "微博热搜"
	case "toutiao":
		return "今日头条"
	case "bilibili-hot-search":
		return "B站热搜"
	case "steam":
		return "Steam"
	case "tieba":
		return "百度贴吧"
	case "douban":
		return "豆瓣"
	case "solidot":
		return "Solidot"
	default:
		return sourceID
	}
}
