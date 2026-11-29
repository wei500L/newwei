package extract

import (
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// HeuristicRules is the per-mission tuning for the bilingual heuristic pre-filter.
// The zero value is already useful: the built-in English/Chinese keyword tables
// apply before any caller-supplied keywords.
type HeuristicRules struct {
	PriorityKeywords     []string
	DenyKeywords         []string
	ArticlePatterns      []string
	HubPatterns          []string
	FreshnessWindowHours int
}

// CandidateInput is one link to score.
type CandidateInput struct {
	Canon       CanonicalURL
	LinkText    string
	Title       string
	SectionHint string
	Now         time.Time
}

// ScoredCandidate is one scored link. InferredKind is article/list/hub/feed/
// unknown; HeuristicScore and FreshnessScore are both in [0,1]; MatchedSignals
// lists the signals that fired, for planner explainability.
type ScoredCandidate struct {
	Canon          CanonicalURL
	LinkText       string
	InferredKind   string
	HeuristicScore float64
	FreshnessScore float64
	MatchedSignals []string
}

// InferredKind labels.
const (
	KindArticle = "article"
	KindList    = "list"
	KindHub     = "hub"
	KindFeed    = "feed"
	KindUnknown = "unknown"
)

// builtinPriorityKeywords is the bilingual "this is news worth crawling" table.
var builtinPriorityKeywords = []string{
	// English
	"breaking", "latest", "exclusive", "live", "update", "updates", "world",
	"economy", "politics", "markets", "market", "security", "analysis",
	"opinion", "investigation", "report", "war", "conflict", "election",
	"sanctions", "diplomacy", "business", "technology", "science", "health",
	// Chinese
	"要闻", "时政", "财经", "国际", "快讯", "深度", "滚动", "突发", "独家",
	"专题", "评论", "观察", "调查", "分析", "热点", "头条", "环球", "军事",
	"科技", "社会", "文化", "体育", "健康", "教育", "经济", "金融", "市场",
}

// builtinDenyKeywords is the bilingual "not an article" noise table.
var builtinDenyKeywords = []string{
	// English
	"privacy", "terms", "podcast", "newsletter", "login", "sign in", "signin",
	"sign up", "signup", "register", "subscribe", "about us", "contact us",
	"advertise", "advertisement", "careers", "jobs", "cookie", "disclaimer",
	"download", "rss", "sitemap", "account", "profile", "faq",
	// Chinese
	"关于我们", "联系我们", "隐私政策", "免责声明", "用户协议", "登录", "注册",
	"广告合作", "客户端下载", "招聘", "订阅", "版权声明", "网站地图",
	"意见反馈", "帮助中心", "常见问题",
}

var (
	feedPathPattern = regexp.MustCompile(`(?i)(?:/feed|/rss|/atom|\.rss$|\.xml$|(?:\?|&)(?:feed|format)=rss)`)
	// articleStrongPatterns are high-confidence article URL shapes.
	articleStrongPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)/20\d{2}/\d{1,2}/\d{1,2}/`),
		regexp.MustCompile(`(?i)/20\d{2}\d{2}\d{2}/`),
		regexp.MustCompile(`(?i)\d{4}-\d{2}-\d{2}`),
		regexp.MustCompile(`(?i)/(?:article|articles|story|stories|content|detail|post)/`),
		regexp.MustCompile(`(?i)/content_\d+`),
		regexp.MustCompile(`(?i)/p/\d{4,}`),
		regexp.MustCompile(`(?i)/\d{5,}\.html?$`),
		regexp.MustCompile(`(?i)-\d{4}-\d{2}-\d{2}(?:/|$)`),
	}
	// listPathPattern marks paginated / archive / index pages.
	listPathPattern = regexp.MustCompile(`(?i)(?:[?&](?:page|p|offset|start)=\d+|/page/\d+|/(?:latest|archive|archives|index|list|roll|more|all|ranking|hot)(?:/|$))`)
	// hubPathPattern marks section/channel/topic landing pages.
	hubPathPattern = regexp.MustCompile(`(?i)/(?:section|sections|category|categories|channel|channels|topic|topics|tag|tags|column|columns|desk|desks|world|business|politics|economy|finance|technology|tech|sports|culture|science|health|opinion|information|news)(?:/|$)`)
)

// ScoreCandidate scores one link with the bilingual heuristic tables and infers
// its page kind. The result is deterministic for a given rules + Now so the
// planner can treat heuristic_fallback as a stable decision source.
func ScoreCandidate(input CandidateInput, rules HeuristicRules) ScoredCandidate {
	canon := input.Canon
	lowerPath := strings.ToLower(canon.Path)
	combinedText := strings.ToLower(strings.TrimSpace(input.LinkText + " " + input.Title + " " + input.SectionHint))

	kind, kindSignals := inferKind(canon, rules)
	signals := append([]string{"kind:" + kind}, kindSignals...)

	score := kindBaseScore(kind)

	priorityHits := 0
	for _, keyword := range builtinPriorityKeywords {
		if keywordHits(keyword, lowerPath, combinedText) {
			priorityHits++
			signals = append(signals, "priority:"+keyword)
		}
	}
	for _, keyword := range rules.PriorityKeywords {
		if keywordHits(keyword, lowerPath, combinedText) {
			priorityHits++
			signals = append(signals, "priority:"+strings.ToLower(keyword))
		}
	}
	score += math.Min(0.18, 0.06*float64(priorityHits))

	denyHits := 0
	for _, keyword := range builtinDenyKeywords {
		if keywordHits(keyword, lowerPath, combinedText) {
			denyHits++
			signals = append(signals, "deny:"+keyword)
		}
	}
	for _, keyword := range rules.DenyKeywords {
		if keywordHits(keyword, lowerPath, combinedText) {
			denyHits++
			signals = append(signals, "deny:"+strings.ToLower(keyword))
		}
	}
	score -= math.Min(0.36, 0.12*float64(denyHits))

	anchorLength := effectiveTextLength(input.LinkText)
	switch {
	case anchorLength == 0:
		if kind == KindArticle {
			score -= 0.05
		}
	case anchorLength >= 12:
		score += 0.12
		signals = append(signals, "anchor:rich")
	case anchorLength >= 6:
		score += 0.07
		signals = append(signals, "anchor:medium")
	}

	freshness := EstimateFreshness(canon.Path, input.LinkText, input.Now, rules.FreshnessWindowHours)
	score += 0.2 * freshness.Score
	signals = append(signals, "fresh:"+freshness.Bucket)

	if len(splitPathSegments(canon.Path)) >= 6 {
		score -= 0.05
	}

	return ScoredCandidate{
		Canon:          canon,
		LinkText:       input.LinkText,
		InferredKind:   kind,
		HeuristicScore: round4(clamp01(score)),
		FreshnessScore: freshness.Score,
		MatchedSignals: dedupeStrings(signals),
	}
}

// CombinedScore is the ranking signal used to order samples inside a cluster.
func (c ScoredCandidate) CombinedScore() float64 {
	return round4(0.7*c.HeuristicScore + 0.3*c.FreshnessScore)
}

// inferKind classifies a URL. Caller rules win over path heuristics, then the
// precedence is feed > article > list > hub > unknown so a dated article slug
// nested under /world/ still reads as an article.
func inferKind(canon CanonicalURL, rules HeuristicRules) (string, []string) {
	raw := strings.ToLower(canon.Canonical)
	lowerPath := strings.ToLower(canon.Path)

	if feedPathPattern.MatchString(lowerPath) {
		return KindFeed, []string{"path:feed"}
	}
	for _, pattern := range rules.ArticlePatterns {
		if matchRulePattern(pattern, raw) {
			return KindArticle, []string{"rules:article"}
		}
	}
	for _, pattern := range rules.HubPatterns {
		if matchRulePattern(pattern, raw) {
			return KindHub, []string{"rules:hub"}
		}
	}
	for _, pattern := range articleStrongPatterns {
		if pattern.MatchString(lowerPath) {
			return KindArticle, []string{"path:article"}
		}
	}
	if listPathPattern.MatchString(raw) {
		return KindList, []string{"path:list"}
	}
	if hubPathPattern.MatchString(lowerPath) {
		return KindHub, []string{"path:hub"}
	}
	return KindUnknown, nil
}

// kindBaseScore is the prior heuristic score for each page kind.
func kindBaseScore(kind string) float64 {
	switch kind {
	case KindArticle:
		return 0.55
	case KindList:
		return 0.4
	case KindHub:
		return 0.35
	case KindFeed:
		return 0.5
	default:
		return 0.2
	}
}

// keywordHits reports whether keyword appears in the path or the combined text.
// Empty keywords never match.
func keywordHits(keyword, lowerPath, combinedText string) bool {
	needle := strings.ToLower(strings.TrimSpace(keyword))
	if needle == "" {
		return false
	}
	return strings.Contains(lowerPath, needle) || strings.Contains(combinedText, needle)
}

// matchRulePattern compiles a caller ArticlePattern/HubPattern on demand. These
// lists are tiny (per-mission overrides), so a fresh compile is acceptable and
// keeps the heuristic path dependency-free.
func matchRulePattern(pattern, raw string) bool {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return false
	}
	compiled, err := regexp.Compile(trimmed)
	if err != nil {
		return strings.Contains(raw, strings.ToLower(trimmed))
	}
	return compiled.MatchString(raw)
}

// splitPathSegments splits a canonical path into its non-empty segments.
func splitPathSegments(path string) []string {
	parts := strings.Split(path, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			segments = append(segments, part)
		}
	}
	return segments
}

// effectiveTextLength counts the semantic length of anchor text: every CJK rune
// counts once and every Latin/number word counts once, so short English anchors
// and dense Chinese anchors compare fairly.
func effectiveTextLength(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	cjkCount := 0
	wordCount := 0
	inWord := false
	for _, r := range trimmed {
		if isCJK(r) {
			cjkCount++
			inWord = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				wordCount++
				inWord = true
			}
			continue
		}
		inWord = false
	}
	return cjkCount + wordCount
}

// isCJK reports whether r is a CJK ideograph, kana or hangul rune.
func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// round4 rounds to four decimal places, matching the planner's display
// expectations and the old crawler's toFixed(4) snapshots.
func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// clamp01 bounds a score to [0,1].
func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

// dedupeStrings removes duplicate signals while preserving first-seen order.
func dedupeStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
