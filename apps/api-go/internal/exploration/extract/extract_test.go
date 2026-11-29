package extract

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// fixedNow is the reference clock shared by the freshness and digest tests so
// relative and dated expectations are stable.
var fixedNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// TestCanonicalizeURLTrackingAndSlashes verifies that tracking parameters,
// duplicate slashes, fragments and default ports collapse to one fingerprint,
// that relative hrefs resolve against the base and that non-http schemes and
// compound public suffixes are handled.
func TestCanonicalizeURLTrackingAndSlashes(t *testing.T) {
	a, ok := CanonicalizeURL("https://Example.com/world//2026/11/29/story?utm_source=tw&utm_medium=social&id=42#comments", "", nil)
	if !ok {
		t.Fatalf("canonicalize a failed")
	}
	b, ok := CanonicalizeURL("https://example.com/world/2026/11/29/story?id=42&utm_campaign=spring", "", nil)
	if !ok {
		t.Fatalf("canonicalize b failed")
	}
	if a.Fingerprint != b.Fingerprint {
		t.Fatalf("tracking params changed fingerprint: %q vs %q", a.Fingerprint, b.Fingerprint)
	}
	if a.Canonical != b.Canonical {
		t.Fatalf("tracking params changed canonical: %q vs %q", a.Canonical, b.Canonical)
	}
	if a.Host != "example.com" {
		t.Fatalf("host not lowercased: %q", a.Host)
	}
	if strings.Contains(a.Canonical, "utm_") {
		t.Fatalf("tracking param kept: %q", a.Canonical)
	}
	if strings.Contains(a.Canonical, "#") {
		t.Fatalf("fragment kept: %q", a.Canonical)
	}
	if a.RegistrableDomain != "example.com" {
		t.Fatalf("registrable domain: %q", a.RegistrableDomain)
	}

	c, ok := CanonicalizeURL("https://example.com:443/world/2026/11/29/story?id=42", "", nil)
	if !ok || c.Fingerprint != a.Fingerprint {
		t.Fatalf("default port changed fingerprint")
	}

	d, ok := CanonicalizeURL("/world/2026/11/29/story?id=42", "https://example.com/base/page", nil)
	if !ok {
		t.Fatalf("relative resolve failed")
	}
	if d.Host != "example.com" || d.Fingerprint != a.Fingerprint {
		t.Fatalf("relative resolve mismatch: host=%q", d.Host)
	}

	if _, ok := CanonicalizeURL("mailto:editor@example.com", "", nil); ok {
		t.Fatalf("mailto should be rejected")
	}

	e, ok := CanonicalizeURL("https://news.example.co.uk/a/b", "", nil)
	if !ok || e.RegistrableDomain != "example.co.uk" {
		t.Fatalf("compound suffix: %q", e.RegistrableDomain)
	}
}

// TestScoreCandidateKinds covers English big-site and Chinese media URL shapes
// to confirm article / hub / list are told apart.
func TestScoreCandidateKinds(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		linkText string
		wantKind string
	}{
		{"reuters_article", "https://www.reuters.com/world/china/china-says-economy-grows-2026-11-29/", "China says economy grows", KindArticle},
		{"reuters_hub", "https://www.reuters.com/world/china/", "China", KindHub},
		{"bbc_article", "https://www.bbc.com/news/articles/c1abcd2efgh3", "China economy latest", KindArticle},
		{"bbc_hub", "https://www.bbc.com/news/world", "World", KindHub},
		{"xinhua_article", "https://www.news.cn/politics/20261129/abc123/c.html", "新华社：中国经济稳步增长", KindArticle},
		{"xinhua_hub", "https://www.news.cn/politics/", "时政", KindHub},
		{"caixin_article", "https://www.caixin.com/2026-11-29/102012345.html", "财新：市场观察", KindArticle},
		{"caixin_hub", "https://www.caixin.com/finance/", "金融", KindHub},
		{"36kr_article", "https://36kr.com/p/1234567890", "36氪独家：科技公司融资", KindArticle},
		{"36kr_hub", "https://36kr.com/information/technology/", "科技", KindHub},
		{"reuters_list", "https://www.reuters.com/world/china/?page=2", "More", KindList},
		{"latest_list", "https://example.com/latest/", "Latest", KindList},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			canon, ok := CanonicalizeURL(tc.raw, "", nil)
			if !ok {
				t.Fatalf("canonicalize failed for %s", tc.raw)
			}
			scored := ScoreCandidate(CandidateInput{Canon: canon, LinkText: tc.linkText, Now: fixedNow}, HeuristicRules{})
			if scored.InferredKind != tc.wantKind {
				t.Fatalf("%s: kind = %q, want %q (signals=%v)", tc.raw, scored.InferredKind, tc.wantKind, scored.MatchedSignals)
			}
			if scored.HeuristicScore < 0 || scored.HeuristicScore > 1 {
				t.Fatalf("%s: score out of range: %v", tc.raw, scored.HeuristicScore)
			}
		})
	}

	// A Chinese anchored article should surface a Chinese priority signal.
	canon, _ := CanonicalizeURL("https://www.news.cn/politics/20261129/abc123/c.html", "", nil)
	scored := ScoreCandidate(CandidateInput{Canon: canon, LinkText: "新华社：中国经济稳步增长", Now: fixedNow}, HeuristicRules{})
	if !hasSignalPrefix(scored.MatchedSignals, "priority:") {
		t.Fatalf("expected a priority signal, got %v", scored.MatchedSignals)
	}
}

// TestEstimateFreshness verifies Chinese dates, relative times and the neutral
// unknown prior.
func TestEstimateFreshness(t *testing.T) {
	cases := []struct {
		name       string
		path       string
		text       string
		wantBucket string
		minScore   float64
	}{
		{"url_dated", "/politics/2026/11/29/story", "", string(FreshnessBreaking24h), 0.8},
		{"chinese_date_text", "/article/123", "2026年11月29日 要闻", string(FreshnessBreaking24h), 0.8},
		{"relative_hours", "/article/999", "2小时前", string(FreshnessBreaking24h), 0.9},
		{"unknown", "/article/123", "Read more", string(FreshnessUnknown), 0.0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := EstimateFreshness(tc.path, tc.text, fixedNow, 72)
			if result.Bucket != tc.wantBucket {
				t.Fatalf("bucket = %q, want %q", result.Bucket, tc.wantBucket)
			}
			if result.Score < tc.minScore {
				t.Fatalf("score = %v, want >= %v", result.Score, tc.minScore)
			}
		})
	}

	unknown := EstimateFreshness("/article/123", "Read more", fixedNow, 72)
	if unknown.DetectedAt != nil {
		t.Fatalf("unknown freshness should not invent a timestamp")
	}
	if unknown.Score != 0.45 {
		t.Fatalf("unknown prior = %v, want 0.45", unknown.Score)
	}
}

// TestDetectChallenge covers Cloudflare, HTTP status and CAPTCHA interstitials
// plus a normal page that must not be flagged.
func TestDetectChallenge(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		title       string
		markdown    string
		htmlSnippet string
		want        bool
	}{
		{"just_a_moment", 200, "Just a moment...", "", "", true},
		{"attention_required", 200, "Attention Required! | Cloudflare", "", "", true},
		{"http_403", 403, "Forbidden", "", "", true},
		{"http_429", 429, "Too Many Requests", "", "", true},
		{"recaptcha", 200, "", "verify you are human recaptcha", "", true},
		{"enable_js", 200, "", "Please enable JS and disable any ad blocker", "", true},
		{"datadome", 200, "", "captcha-delivery.com datadome", "", true},
		{"normal", 200, "Breaking news", "China economy grows strongly this quarter with many details for readers.", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verdict := DetectChallenge(tc.status, tc.title, tc.markdown, tc.htmlSnippet)
			if verdict.Detected != tc.want {
				t.Fatalf("detected = %v, want %v (reason=%q)", verdict.Detected, tc.want, verdict.Reason)
			}
			if verdict.Detected && verdict.Reason == "" {
				t.Fatalf("detected challenge must carry a reason")
			}
		})
	}
}

// TestCheckScopeWildcardAndExclude verifies wildcard allowed hosts and regex
// exclusion patterns.
func TestCheckScopeWildcardAndExclude(t *testing.T) {
	allowed, _ := CanonicalizeURL("https://news.example.com/a/b", "", nil)
	if verdict := CheckScope(allowed, ScopePolicy{AllowedHosts: []string{"*.example.com"}}); !verdict.Allowed {
		t.Fatalf("wildcard host should be allowed: %+v", verdict)
	}
	if verdict := CheckScope(allowed, ScopePolicy{AllowedHosts: []string{"*.example.com"}}); verdict.RejectReason != "" {
		t.Fatalf("allowed verdict must not carry a reason")
	}

	out, _ := CanonicalizeURL("https://other.example/a/b", "", nil)
	if verdict := CheckScope(out, ScopePolicy{AllowedHosts: []string{"*.example.com"}}); verdict.Allowed {
		t.Fatalf("out-of-scope host should be rejected")
	}

	excluded, _ := CanonicalizeURL("https://news.example.com/sponsored/promo-post", "", nil)
	if verdict := CheckScope(excluded, ScopePolicy{AllowedHosts: []string{"*.example.com"}, ExcludePatterns: []string{`/sponsored/`}}); verdict.RejectReason != "excluded_pattern" {
		t.Fatalf("exclude pattern reason = %q", verdict.RejectReason)
	}

	utility, _ := CanonicalizeURL("https://news.example.com/login?next=/x", "", nil)
	if verdict := CheckScope(utility, ScopePolicy{AllowedHosts: []string{"*.example.com"}}); verdict.RejectReason != "utility_path" {
		t.Fatalf("utility reason = %q", verdict.RejectReason)
	}

	static, _ := CanonicalizeURL("https://news.example.com/img/hero.jpg", "", nil)
	if verdict := CheckScope(static, ScopePolicy{AllowedHosts: []string{"*.example.com"}}); verdict.RejectReason != "blocked_extension" {
		t.Fatalf("extension reason = %q", verdict.RejectReason)
	}
}

// TestBuildPageDigestCompressesMixedLinks drives a 200-link page through
// BuildPageDigest and confirms it compresses into a few cohesive clusters while
// tool, cross-site and static links land in DroppedByReason.
func TestBuildPageDigestCompressesMixedLinks(t *testing.T) {
	links := make([]RawLink, 0, 200)
	for i := 0; i < 60; i++ {
		links = append(links, RawLink{
			Href: fmt.Sprintf("https://news.example.com/news/2026/11/29/%06d", 100000+i),
			Text: "中国经济稳步增长 专家解读最新数据",
		})
	}
	for i := 0; i < 60; i++ {
		links = append(links, RawLink{
			Href: fmt.Sprintf("https://news.example.com/news/2026/11/28/%06d", 200000+i),
			Text: "World markets rally as investors await policy news",
		})
	}
	for i := 0; i < 20; i++ {
		links = append(links, RawLink{
			Href: fmt.Sprintf("https://news.example.com/section/world/?id=%d", i),
			Text: "World",
		})
	}
	utilityPaths := []string{"/login", "/privacy", "/about", "/contact", "/register"}
	for i := 0; i < 20; i++ {
		links = append(links, RawLink{Href: "https://news.example.com" + utilityPaths[i%len(utilityPaths)], Text: "Account"})
	}
	for i := 0; i < 20; i++ {
		links = append(links, RawLink{Href: fmt.Sprintf("https://other-site.com/a/%d", i), Text: "external"})
	}
	for i := 0; i < 20; i++ {
		links = append(links, RawLink{Href: fmt.Sprintf("https://news.example.com/img/%d.jpg", i), Text: ""})
	}
	if len(links) != 200 {
		t.Fatalf("fixture link count = %d, want 200", len(links))
	}

	digest := BuildPageDigest(RawPageInput{
		URL:         "https://news.example.com/",
		Title:       "World News",
		Markdown:    "Latest breaking headlines and analysis from our global newsroom covering politics and economy.",
		HTMLSnippet: "",
		StatusCode:  200,
		Links:       links,
		Now:         fixedNow,
	}, ScopePolicy{SeedHost: "news.example.com", DomainScope: "registrable_domain"}, HeuristicRules{FreshnessWindowHours: 72})

	if digest.LinkCount != 200 {
		t.Fatalf("LinkCount = %d, want 200", digest.LinkCount)
	}
	if digest.Challenge.Detected {
		t.Fatalf("normal page flagged as challenge: %+v", digest.Challenge)
	}
	if digest.PlainTextChars <= 0 {
		t.Fatalf("PlainTextChars = %d, want > 0", digest.PlainTextChars)
	}

	var templates []string
	total := 0
	var articleCluster *LinkCluster
	for index := range digest.Clusters {
		cluster := &digest.Clusters[index]
		templates = append(templates, cluster.PathTemplate)
		total += cluster.TotalCount
		if cluster.PathTemplate == "/news/{date}/{id}" {
			articleCluster = cluster
		}
	}
	if len(digest.Clusters) != 2 {
		t.Fatalf("clusters = %d (%v), want 2", len(digest.Clusters), templates)
	}
	if total != 140 {
		t.Fatalf("clustered candidates = %d, want 140", total)
	}
	if articleCluster == nil {
		t.Fatalf("missing /news/{date}/{id} cluster, got %v", templates)
	}
	if articleCluster.TotalCount != 120 {
		t.Fatalf("article cluster TotalCount = %d, want 120", articleCluster.TotalCount)
	}
	if len(articleCluster.TopSamples) != 5 {
		t.Fatalf("TopSamples = %d, want 5", len(articleCluster.TopSamples))
	}
	if len(articleCluster.AllCandidates) != 120 {
		t.Fatalf("AllCandidates = %d, want 120", len(articleCluster.AllCandidates))
	}

	if digest.DroppedByReason["utility_path"] != 20 {
		t.Fatalf("utility_path dropped = %d, want 20", digest.DroppedByReason["utility_path"])
	}
	if digest.DroppedByReason["cross_domain"] != 20 {
		t.Fatalf("cross_domain dropped = %d, want 20", digest.DroppedByReason["cross_domain"])
	}
	if digest.DroppedByReason["blocked_extension"] != 20 {
		t.Fatalf("blocked_extension dropped = %d, want 20", digest.DroppedByReason["blocked_extension"])
	}
}

// TestBuildPageDigestDoesNotInheritPageTitleSignals is a regression test for the
// bug where every child link inherited the parent page's title keywords. A page
// titled "Breaking News" must not add a "priority:breaking" signal to links whose
// own anchor text/title do not contain it.
func TestBuildPageDigestDoesNotInheritPageTitleSignals(t *testing.T) {
	digest := BuildPageDigest(RawPageInput{
		URL:        "https://news.example.com/",
		Title:      "Breaking News",
		Markdown:   "Page intro paragraph that is long enough to produce visible text.",
		StatusCode: 200,
		Now:        fixedNow,
		Links: []RawLink{
			{Href: "https://news.example.com/section/sports/", Text: "Sports"},
			{Href: "https://news.example.com/news/2026/11/29/123456", Text: "Local team wins"},
		},
	}, ScopePolicy{SeedHost: "news.example.com", DomainScope: "registrable_domain"}, HeuristicRules{})

	sawCandidate := false
	for _, cluster := range digest.Clusters {
		for _, candidate := range cluster.AllCandidates {
			sawCandidate = true
			if hasSignalPrefix(candidate.MatchedSignals, "priority:breaking") {
				t.Fatalf("child link inherited parent page title signal: %v (href=%s)", candidate.MatchedSignals, candidate.Canon.Canonical)
			}
		}
	}
	if !sawCandidate {
		t.Fatalf("expected at least one scored candidate")
	}

	// Control: a link's own title still contributes its own keyword signal.
	canon, ok := CanonicalizeURL("https://news.example.com/news/2026/11/29/123456", "", nil)
	if !ok {
		t.Fatalf("canonicalize control link failed")
	}
	withOwnTitle := ScoreCandidate(CandidateInput{Canon: canon, LinkText: "Local team wins", Title: "Breaking", Now: fixedNow}, HeuristicRules{})
	if !hasSignalPrefix(withOwnTitle.MatchedSignals, "priority:breaking") {
		t.Fatalf("link-level title should still contribute its own signal, got %v", withOwnTitle.MatchedSignals)
	}
}

// hasSignalPrefix reports whether any signal starts with prefix.
func hasSignalPrefix(signals []string, prefix string) bool {
	for _, signal := range signals {
		if strings.HasPrefix(signal, prefix) {
			return true
		}
	}
	return false
}
