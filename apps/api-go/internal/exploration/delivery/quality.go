// Package delivery gates extracted articles by body quality and bridges the
// accepted ones into the existing itemsingest pipeline. It is the only seam that
// turns Exploration Engine V2 output into news items, replacing the legacy
// crawlexecution path that hard-coded ingestToItems = false.
package delivery

import (
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// cjkWeight is how many Latin characters one CJK ideograph is worth when
// measuring effective content length. A 100-character Chinese flash bulletin
// would otherwise fall below MinContentChars=200 even though it carries a full
// story; the weight keeps such pieces while still letting a 200-char English
// body pass.
const cjkWeight = 2.2

// linkDensityLimit is the anchor/body ratio above which a page is treated as a
// link list or navigation hub rather than an article body.
const linkDensityLimit = 0.55

// markdownLinkPattern matches inline Markdown links and images so the visible
// label can be kept while the "(url)" plumbing is stripped from the body.
var markdownLinkPattern = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)

// paywallKeywords are the login/subscription walls that must never reach the
// news library. English entries are lower-cased; Chinese entries are compared
// verbatim because ToLower leaves them unchanged.
var paywallKeywords = []string{
	"subscribe to read",
	"subscribe to continue",
	"subscribe to keep reading",
	"to continue reading",
	"this article is for subscribers",
	"subscriber-only",
	"subscribers only",
	"already a subscriber",
	"sign in to read",
	"sign in to continue",
	"log in to read",
	"log in to continue",
	"create an account to continue",
	"paywall",
	"premium content",
	"members only",
	"登录后查看全文",
	"登录后阅读",
	"登录后继续",
	"登录后查看",
	"请先登录",
	"订阅后查看",
	"订阅后阅读",
	"订阅继续阅读",
	"付费阅读",
	"付费查看",
	"会员专享",
	"成为会员",
	"开通会员",
}

// EvaluateArticleQuality scores one extracted article against the delivery
// policy. It never mutates the article and has no side effects, so the same
// function serves the automatic ingest path and the manual re-delivery preview.
//
// The gate combines four independent signals: effective content length (with
// CJK weighting), link density (link lists vs article bodies), title presence
// and login/subscription wall keywords. Passed is true only when no signal
// rejects the article and the resulting score clears the policy threshold.
func EvaluateArticleQuality(article domain.ExtractedArticle, policy domain.DeliveryPolicy) domain.ArticleQualityReport {
	body := strings.TrimSpace(article.ContentText)
	if body == "" {
		body = article.Markdown
	}

	cleaned := stripNavigationNoise(stripMarkdownLinks(body))
	effectiveChars := effectiveCharCount(cleaned)

	density := article.LinkDensity
	if markdownDensity := markdownLinkDensity(body); markdownDensity > density {
		density = markdownDensity
	}

	titleMissing := strings.TrimSpace(article.Title) == ""
	paywall := containsPaywall(body, article.Title)

	reasons := make([]string, 0, 5)
	if strings.TrimSpace(article.URL) == "" {
		reasons = append(reasons, "missing_url")
	}
	if effectiveChars == 0 {
		reasons = append(reasons, "empty_content")
	}
	if policy.MinContentChars > 0 && effectiveChars < policy.MinContentChars {
		reasons = append(reasons, "content_below_min_chars")
	}
	if policy.RequireTitle && titleMissing {
		reasons = append(reasons, "missing_title")
	}
	if density > linkDensityLimit {
		reasons = append(reasons, "high_link_density")
	}
	if paywall {
		reasons = append(reasons, "paywall_detected")
	}

	score := qualityScore(effectiveChars, policy, density, titleMissing, paywall)
	return domain.ArticleQualityReport{
		Score:          score,
		Passed:         len(reasons) == 0 && score >= policy.MinArticleQualityScore,
		EffectiveChars: effectiveChars,
		RejectReasons:  reasons,
	}
}

// qualityScore blends the sub-signals into a [0,1] score. Content adequacy is
// the base; a link-heavy page, a missing title and a paywall each reduce it so
// a rejected article never reads as high quality even when a single check fires.
func qualityScore(effectiveChars int, policy domain.DeliveryPolicy, density float64, titleMissing, paywall bool) float64 {
	score := 1.0
	if policy.MinContentChars > 0 {
		if ratio := float64(effectiveChars) / float64(policy.MinContentChars); ratio < 1 {
			score = ratio
		}
	} else if effectiveChars == 0 {
		score = 0
	}
	if density > linkDensityLimit {
		penalty := 1 - (density-linkDensityLimit)/(1-linkDensityLimit)
		if penalty < 0 {
			penalty = 0
		}
		score *= penalty
	}
	if policy.RequireTitle && titleMissing {
		score *= 0.5
	}
	if paywall {
		score *= 0.1
	}
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}

// effectiveCharCount counts non-space runes, weighting CJK ideographs so a short
// Chinese bulletin is compared on the same scale as English prose.
func effectiveCharCount(text string) int {
	total := 0.0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		if isCJK(r) {
			total += cjkWeight
		} else {
			total += 1
		}
	}
	return int(math.Round(total))
}

// isCJK reports whether the rune belongs to a dense CJK script (Han, Hiragana,
// Katakana or Hangul) that should use the CJK character weight.
func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// stripMarkdownLinks rewrites [label](url) to label and ![alt](url) to alt so the
// URL plumbing never inflates the effective character count.
func stripMarkdownLinks(text string) string {
	if text == "" {
		return ""
	}
	return markdownLinkPattern.ReplaceAllString(text, "$1")
}

// markdownLinkDensity is the fraction of non-space runes that belong to Markdown
// link syntax. It complements the DOM-derived LinkDensity for callers that only
// have the Markdown body.
func markdownLinkDensity(text string) float64 {
	total := countNonSpaceRunes(text)
	if total == 0 {
		return 0
	}
	linkChars := 0
	for _, match := range markdownLinkPattern.FindAllString(text, -1) {
		linkChars += countNonSpaceRunes(match)
	}
	return float64(linkChars) / float64(total)
}

// countNonSpaceRunes counts every non-space rune in text.
func countNonSpaceRunes(text string) int {
	count := 0
	for _, r := range text {
		if !unicode.IsSpace(r) {
			count++
		}
	}
	return count
}

// stripNavigationNoise drops rows that look like menus, breadcrumbs or bullet
// link lists so their text cannot pad a list page into passing the length gate.
func stripNavigationNoise(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if isNavigationLine(trimmed) {
			continue
		}
		kept = append(kept, trimmed)
	}
	return strings.Join(kept, "\n")
}

// isNavigationLine reports whether a single line is menu/navigation furniture.
func isNavigationLine(line string) bool {
	runes := utf8.RuneCountInString(line)
	if runes <= 2 {
		return true
	}
	if strings.Count(line, "|") >= 2 {
		return true
	}
	if strings.Count(line, "»")+strings.Count(line, "›") >= 2 {
		return true
	}
	if (strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ")) &&
		runes < 24 && !strings.ContainsAny(line, "。.!?！？,，;；") {
		return true
	}
	return false
}

// containsPaywall reports whether the body or title carries a login or
// subscription wall marker.
func containsPaywall(body, title string) bool {
	haystack := strings.ToLower(body + "\n" + title)
	for _, keyword := range paywallKeywords {
		if strings.Contains(haystack, keyword) {
			return true
		}
	}
	return false
}
