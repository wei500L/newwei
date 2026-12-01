package engine

// fetcher.go implements domain.Fetcher against the two existing zero-LLM
// factories: the crawl4ai /crawl pipeline for deterministic page fetches and
// crawlmetadata.Discovery for the Sitemap/RSS seed fast-path. It never forwards
// an extraction_strategy or llm_config to crawl4ai (the request only carries a
// normalized CrawlOptions), and it enforces the mission's RobotsPolicy and
// per-fetch timeout.
//
// Ownership: this file owns seed enumeration (mode selection with the degraded
// fallback to auto, sitemap/RSS fast-paths merged with the operator's seed URLs,
// canonicalization/scope dedup) and page fetch normalization (markdown, links,
// title, status -> domain.PageFetchResult). Anything AI related happens later in
// planner/reflect via litellmcompat, never here.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/crawl4ai"
	"github.com/wei500L/newwei/apps/api-go/internal/crawlmetadata"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/extract"
)

// ErrRobotsDisallowed marks a URL the mission's RobotsPolicy forbade. The engine
// records the node as skipped rather than failed so the frontier does not treat a
// policy decision as a crawl error.
var ErrRobotsDisallowed = errors.New("engine: robots policy disallows url")

// PipelineCrawler is the narrow crawl4ai capability the fetcher needs. The real
// implementation is *crawl4ai.Client; tests inject a fake.
type PipelineCrawler interface {
	CrawlPipeline(ctx context.Context, request crawl4ai.PipelineRequest, settings crawl4ai.Settings) (crawl4ai.PipelineResponse, error)
}

// SitemapDiscoverer is the narrow crawlmetadata capability the fetcher needs.
// *crawlmetadata.Discovery satisfies it.
type SitemapDiscoverer interface {
	DiscoverSitemapCandidatesForSeed(ctx context.Context, options crawlmetadata.SitemapDiscoveryOptions) (crawlmetadata.SitemapDiscoveryResult, error)
	DiscoverRSSCandidates(ctx context.Context, input crawlmetadata.RSSDiscoveryInput) ([]crawlmetadata.DiscoveryCandidate, error)
}

// CrawlSettingsProvider resolves the crawl client settings once per request.
type CrawlSettingsProvider func(ctx context.Context) crawl4ai.Settings

// RobotsGate decides whether pageURL is fetchable under a robots policy. It is
// only consulted when the request's RobotsPolicy is "respect"; a nil gate (or
// "ignore") allows every fetch.
type RobotsGate interface {
	Allows(ctx context.Context, pageURL string, timeout time.Duration) bool
}

// UnifiedFetcherOptions wires the UnifiedFetcher dependencies.
type UnifiedFetcherOptions struct {
	Crawler                PipelineCrawler
	Settings               CrawlSettingsProvider
	Discovery              SitemapDiscoverer
	Robots                 RobotsGate
	Now                    func() time.Time
	DefaultTimeoutSeconds  int
	DiscoveryTimeoutMillis int
}

// UnifiedFetcher implements domain.Fetcher.
type UnifiedFetcher struct {
	crawler                PipelineCrawler
	settings               CrawlSettingsProvider
	discovery              SitemapDiscoverer
	robots                 RobotsGate
	now                    func() time.Time
	defaultTimeoutSeconds  int
	discoveryTimeoutMillis int
}

// NewUnifiedFetcher builds the fetcher.
func NewUnifiedFetcher(opts UnifiedFetcherOptions) *UnifiedFetcher {
	fetcher := &UnifiedFetcher{
		crawler:                opts.Crawler,
		settings:               opts.Settings,
		discovery:              opts.Discovery,
		robots:                 opts.Robots,
		now:                    opts.Now,
		defaultTimeoutSeconds:  opts.DefaultTimeoutSeconds,
		discoveryTimeoutMillis: opts.DiscoveryTimeoutMillis,
	}
	if fetcher.now == nil {
		fetcher.now = time.Now
	}
	if fetcher.defaultTimeoutSeconds <= 0 {
		fetcher.defaultTimeoutSeconds = 30
	}
	if fetcher.discoveryTimeoutMillis <= 0 {
		fetcher.discoveryTimeoutMillis = 15000
	}
	return fetcher
}

var _ domain.Fetcher = (*UnifiedFetcher)(nil)

// DiscoverSeeds enumerates the run's initial seeds. The blueprint's SeedMode
// selects the fast-path; a degraded blueprint always falls back to auto so a site
// revision cannot keep feeding stale URL/DOM constraints. User SeedURLs are
// always merged in, then everything is canonicalized and scope-filtered.
func (f *UnifiedFetcher) DiscoverSeeds(ctx context.Context, req domain.SeedFetchRequest) (domain.SeedFetchResult, error) {
	host, origin := seedHostOrigin(req.SeedURLs, req.Blueprint)
	scope := scopePolicyFor(req.Blueprint, host, req.Guardrails)
	rules := heuristicRulesFor(req.Blueprint, req.TopicKeywords, req.Guardrails)
	mode := seedModeFor(req.Blueprint)

	maxSeeds := req.Guardrails.MaxPages
	if maxSeeds <= 0 {
		maxSeeds = 40
	}

	type rawSeed struct {
		url    string
		source domain.SeedSource
	}
	candidates := make([]rawSeed, 0, maxSeeds)
	for _, seedURL := range req.SeedURLs {
		candidates = append(candidates, rawSeed{url: seedURL, source: domain.SeedSourceUser})
	}

	if f.discovery != nil && origin != "" && mode != domain.SeedModeManual {
		timeoutMs := f.discoveryTimeoutMillis
		limit := maxSeeds
		if seedModeAllowsSitemap(req.Blueprint, mode) {
			result, err := f.discovery.DiscoverSitemapCandidatesForSeed(ctx, crawlmetadata.SitemapDiscoveryOptions{
				Domain:            origin,
				MaxURLs:           &limit,
				RequestTimeoutMs:  &timeoutMs,
				DiscoveryMode:     crawlmetadata.SitemapDiscoveryModeRobots,
				FreshnessCutoffTs: freshnessCutoff(req.Guardrails.FreshnessWindowHours, f.now()),
			})
			if err == nil {
				for _, candidate := range result.Candidates {
					candidates = append(candidates, rawSeed{url: candidate.URL, source: domain.SeedSourceSitemap})
				}
			}
		}
		if seedModeAllowsRSS(req.Blueprint, mode) {
			for _, feedURL := range feedURLs(req.SeedURLs, req.Blueprint) {
				rssLimit := maxSeeds
				rssTimeout := f.discoveryTimeoutMillis
				items, err := f.discovery.DiscoverRSSCandidates(ctx, crawlmetadata.RSSDiscoveryInput{
					FeedURL:          feedURL,
					MaxURLs:          &rssLimit,
					RequestTimeoutMs: &rssTimeout,
				})
				if err != nil {
					continue
				}
				for _, item := range items {
					candidates = append(candidates, rawSeed{url: item.URL, source: domain.SeedSourceRSS})
				}
			}
		}
	}

	now := f.now()
	seen := make(map[string]domain.SeedCandidate, len(candidates))
	for _, raw := range candidates {
		canon, ok := extract.CanonicalizeURL(raw.url, origin, nil)
		if !ok {
			continue
		}
		if verdict := extract.CheckScope(canon, scope); !verdict.Allowed {
			continue
		}
		scored := extract.ScoreCandidate(extract.CandidateInput{Canon: canon, Now: now}, rules)
		kind := nodeKindOrUnknown(scored.InferredKind)
		if raw.source == domain.SeedSourceUser || raw.source == domain.SeedSourceSitemap || raw.source == domain.SeedSourceRSS {
			// Seed discovery produces entry points, not classified landing pages;
			// the planner re-classifies them after the first fetch.
			kind = domain.NodeKindSeed
		}
		candidate := domain.SeedCandidate{
			URL:            raw.url,
			CanonicalURL:   canon.Canonical,
			URLFingerprint: canon.Fingerprint,
			Host:           canon.Host,
			Kind:           kind,
			Source:         raw.source,
			FreshnessScore: scored.FreshnessScore,
		}
		if existing, ok := seen[canon.Fingerprint]; !ok || candidate.FreshnessScore > existing.FreshnessScore {
			seen[canon.Fingerprint] = candidate
		}
	}

	seeds := make([]domain.SeedCandidate, 0, len(seen))
	for _, candidate := range seen {
		seeds = append(seeds, candidate)
	}
	sort.Slice(seeds, func(left, right int) bool {
		if seeds[left].FreshnessScore != seeds[right].FreshnessScore {
			return seeds[left].FreshnessScore > seeds[right].FreshnessScore
		}
		return seeds[left].CanonicalURL < seeds[right].CanonicalURL
	})
	if len(seeds) > maxSeeds {
		seeds = seeds[:maxSeeds]
	}
	return domain.SeedFetchResult{Seeds: seeds}, nil
}

// FetchPage fetches one page deterministically and normalizes the crawl4ai result
// into a domain.PageFetchResult. It refuses closed frames when the mission
// respects robots and always applies the per-fetch timeout.
func (f *UnifiedFetcher) FetchPage(ctx context.Context, req domain.PageFetchRequest) (domain.PageFetchResult, error) {
	if f.crawler == nil {
		return domain.PageFetchResult{URL: req.URL, FetchedAt: f.now()}, errors.New("engine: crawl4ai pipeline is not configured")
	}
	timeoutSeconds := req.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = f.defaultTimeoutSeconds
	}
	timeout := time.Duration(timeoutSeconds) * time.Second

	if req.RobotsPolicy == domain.RobotsPolicyRespect && f.robots != nil {
		if !f.robots.Allows(ctx, req.URL, timeout) {
			return domain.PageFetchResult{URL: req.URL, FetchedAt: f.now()}, ErrRobotsDisallowed
		}
	}

	options := crawl4ai.NormalizeOptions(nil)
	// Extraction must stay deterministic: only links/markdown are requested, no
	// extraction_strategy or llm_config ever reaches crawl4ai.
	options.ExtractLinks = true
	options.OnlyMainContent = false

	settings := crawl4ai.DefaultSettings()
	if f.settings != nil {
		settings = f.settings(ctx)
	}

	response, err := f.crawler.CrawlPipeline(ctx, crawl4ai.PipelineRequest{
		URL:              req.URL,
		URLs:             []string{req.URL},
		Options:          options,
		RequestTimeoutMs: timeoutSeconds * 1000,
	}, settings)
	if err != nil {
		return domain.PageFetchResult{URL: req.URL, FetchedAt: f.now()}, err
	}

	article, ok := selectPipelineArticle(response.Results, req.URL)
	if !ok {
		return domain.PageFetchResult{URL: req.URL, FetchedAt: f.now()}, fmt.Errorf("engine: crawl4ai returned no result for %s", req.URL)
	}

	status := 0
	if article.StatusCode != nil {
		status = *article.StatusCode
	}
	markdown := decodePipelineMarkdown(article.Markdown)
	finalURL := strings.TrimSpace(article.URL)
	if finalURL == "" {
		finalURL = req.URL
	}
	return domain.PageFetchResult{
		URL:         req.URL,
		FinalURL:    finalURL,
		HTTPStatus:  status,
		Title:       decodePipelineTitle(article.Metadata),
		Markdown:    markdown,
		ContentText: markdownToPlainText(markdown),
		Links:       decodePipelineLinks(article.Links),
		FetchedAt:   f.now(),
	}, nil
}

// selectPipelineArticle picks the result matching the requested URL, falling
// back to the first entry the server returned.
func selectPipelineArticle(results []crawl4ai.PipelineArticle, target string) (crawl4ai.PipelineArticle, bool) {
	if len(results) == 0 {
		return crawl4ai.PipelineArticle{}, false
	}
	trimmedTarget := strings.TrimSpace(target)
	for _, article := range results {
		if strings.TrimSpace(article.URL) == trimmedTarget {
			return article, true
		}
	}
	for _, article := range results {
		if strings.TrimSpace(article.URL) != "" {
			return article, true
		}
	}
	return results[0], true
}

var (
	pipelineMarkdownImagePattern = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	pipelineMarkdownLinkPattern  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	pipelineHTMLTagPattern       = regexp.MustCompile(`<[^>]+>`)
)

// decodePipelineMarkdown accepts both the crawl4ai string and object markdown
// shapes, preferring the raw body then the filtered variants.
func decodePipelineMarkdown(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if strings.HasPrefix(trimmed, "\"") {
		var value string
		if err := json.Unmarshal(raw, &value); err == nil {
			return value
		}
		return ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		return ""
	}
	var record struct {
		RawMarkdown      string `json:"raw_markdown"`
		RawMarkdownCamel string `json:"rawMarkdown"`
		Markdown         string `json:"markdown"`
		FitMarkdown      string `json:"fit_markdown"`
		FitMarkdownCamel string `json:"fitMarkdown"`
		Text             string `json:"text"`
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return ""
	}
	for _, value := range []string{record.RawMarkdown, record.RawMarkdownCamel, record.Markdown, record.FitMarkdown, record.FitMarkdownCamel, record.Text} {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// pipelineLinkEntry is one crawl4ai link object (keys vary by server version).
type pipelineLinkEntry struct {
	Href  string `json:"href"`
	URL   string `json:"url"`
	Text  string `json:"text"`
	Title string `json:"title"`
}

// decodePipelineLinks flattens the crawl4ai link buckets (an object of arrays) or
// a bare array into domain.FetchedLink values. Bucket keys are sorted so the
// output order is deterministic across map iteration.
func decodePipelineLinks(raw json.RawMessage) []domain.FetchedLink {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var buckets map[string][]pipelineLinkEntry
		if err := json.Unmarshal(raw, &buckets); err != nil {
			return nil
		}
		keys := make([]string, 0, len(buckets))
		for key := range buckets {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make([]domain.FetchedLink, 0, len(buckets))
		for _, key := range keys {
			out = append(out, convertPipelineLinks(buckets[key], key)...)
		}
		return out
	}
	if strings.HasPrefix(trimmed, "[") {
		var entries []pipelineLinkEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil
		}
		return convertPipelineLinks(entries, "")
	}
	return nil
}

// convertPipelineLinks turns decoded entries into domain links, skipping entries
// without an href and tagging the bucket as the section hint.
func convertPipelineLinks(entries []pipelineLinkEntry, group string) []domain.FetchedLink {
	out := make([]domain.FetchedLink, 0, len(entries))
	for _, entry := range entries {
		href := entry.Href
		if href == "" {
			href = entry.URL
		}
		if strings.TrimSpace(href) == "" {
			continue
		}
		out = append(out, domain.FetchedLink{Href: href, Text: entry.Text, Title: entry.Title, Group: group})
	}
	return out
}

// decodePipelineTitle reads the page title from the crawl4ai metadata leaf.
func decodePipelineTitle(raw json.RawMessage) string {
	if len(strings.TrimSpace(string(raw))) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return ""
	}
	var record struct {
		Title   string `json:"title"`
		OgTitle string `json:"og:title"`
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return ""
	}
	if strings.TrimSpace(record.Title) != "" {
		return record.Title
	}
	return record.OgTitle
}

// markdownToPlainText strips markdown/html markup so the delivery quality gate
// can measure the article's visible character count.
func markdownToPlainText(markdown string) string {
	if strings.TrimSpace(markdown) == "" {
		return ""
	}
	text := pipelineMarkdownImagePattern.ReplaceAllString(markdown, " ")
	text = pipelineMarkdownLinkPattern.ReplaceAllString(text, "$1")
	text = pipelineHTMLTagPattern.ReplaceAllString(text, " ")
	text = strings.NewReplacer("#", " ", "*", " ", "_", " ", "`", " ", ">", " ").Replace(text)
	return strings.Join(strings.Fields(text), " ")
}

// seedHostOrigin returns the seed host and its origin URL from the operator seeds
// or, failing that, the blueprint match host.
func seedHostOrigin(seeds []string, blueprint *domain.ExplorationBlueprint) (string, string) {
	for _, seed := range seeds {
		parsed, err := url.Parse(strings.TrimSpace(seed))
		if err != nil || parsed.Host == "" {
			continue
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			continue
		}
		return strings.ToLower(parsed.Hostname()), scheme + "://" + parsed.Host
	}
	if blueprint != nil && strings.TrimSpace(blueprint.MatchHost) != "" {
		host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(blueprint.MatchHost)), "*.")
		return host, "https://" + host
	}
	return "", ""
}

// seedModeFor resolves the discovery mode, forcing auto whenever the blueprint is
// degraded so stale URL/DOM constraints from a previous site revision are
// dropped.
func seedModeFor(blueprint *domain.ExplorationBlueprint) domain.SeedMode {
	if blueprint == nil {
		return domain.SeedModeAuto
	}
	if blueprint.Status == domain.BlueprintStatusDegraded {
		return domain.SeedModeAuto
	}
	mode := blueprint.Config.EntryStrategy.SeedMode
	if !mode.Valid() {
		return domain.SeedModeAuto
	}
	return mode
}

// seedModeAllowsSitemap reports whether the sitemap fast-path runs.
func seedModeAllowsSitemap(blueprint *domain.ExplorationBlueprint, mode domain.SeedMode) bool {
	if mode == domain.SeedModeSitemap {
		return true
	}
	if mode != domain.SeedModeAuto {
		return false
	}
	return blueprint == nil || blueprint.Config.EntryStrategy.UseSitemap
}

// seedModeAllowsRSS reports whether the RSS fast-path runs.
func seedModeAllowsRSS(blueprint *domain.ExplorationBlueprint, mode domain.SeedMode) bool {
	if mode == domain.SeedModeRSS {
		return true
	}
	if mode != domain.SeedModeAuto {
		return false
	}
	return blueprint == nil || blueprint.Config.EntryStrategy.UseRSS
}

// feedURLs collects feed-looking URLs from the blueprint and operator seeds.
func feedURLs(seeds []string, blueprint *domain.ExplorationBlueprint) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(seeds))
	appendFeed := func(value string) {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || !looksLikeFeed(trimmed) {
			return
		}
		if _, ok := seen[trimmed]; ok {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if blueprint != nil {
		for _, value := range blueprint.Config.EntryStrategy.Seeds {
			appendFeed(value)
		}
	}
	for _, value := range seeds {
		appendFeed(value)
	}
	return out
}

// looksLikeFeed reports whether a URL points at an RSS/Atom feed.
func looksLikeFeed(rawURL string) bool {
	lowered := strings.ToLower(rawURL)
	return strings.Contains(lowered, "/feed") ||
		strings.Contains(lowered, "/rss") ||
		strings.Contains(lowered, "/atom") ||
		strings.HasSuffix(lowered, ".rss") ||
		strings.HasSuffix(lowered, ".xml")
}

// freshnessCutoff converts a freshness window into the epoch-second lower bound
// the sitemap discovery understands. A non-positive window disables the filter.
func freshnessCutoff(windowHours int, now time.Time) *int64 {
	if windowHours <= 0 {
		return nil
	}
	cutoff := now.Add(-time.Duration(windowHours) * time.Hour).Unix()
	return &cutoff
}

// HTTPRobotsGate is a small robots.txt gate used when a mission respects robots.
// It fetches and caches one robots.txt per host and applies only the
// User-agent: * Disallow rules, which is enough to honour a crawl boundary
// without pulling in a full robots parser.
type HTTPRobotsGate struct {
	client *http.Client
	mu     sync.Mutex
	cache  map[string]robotsRules
}

type robotsRules struct {
	fetched  bool
	disallow []string
}

// NewHTTPRobotsGate builds a robots gate. A nil client uses a bounded default.
func NewHTTPRobotsGate(client *http.Client) *HTTPRobotsGate {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &HTTPRobotsGate{client: client, cache: map[string]robotsRules{}}
}

// Allows reports whether pageURL is allowed by the host's robots.txt.
func (g *HTTPRobotsGate) Allows(ctx context.Context, pageURL string, timeout time.Duration) bool {
	parsed, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil || parsed.Host == "" {
		return true
	}
	origin := parsed.Scheme + "://" + parsed.Host
	rules := g.rulesFor(ctx, origin, timeout)
	if len(rules.disallow) == 0 {
		return true
	}
	requestPath := parsed.EscapedPath()
	if requestPath == "" {
		requestPath = "/"
	}
	for _, prefix := range rules.disallow {
		if prefix == "" {
			continue
		}
		if strings.HasPrefix(requestPath, prefix) {
			return false
		}
	}
	return true
}

// rulesFor fetches and caches the robots rules for one origin.
func (g *HTTPRobotsGate) rulesFor(ctx context.Context, origin string, timeout time.Duration) robotsRules {
	g.mu.Lock()
	if cached, ok := g.cache[origin]; ok {
		g.mu.Unlock()
		return cached
	}
	g.mu.Unlock()

	client := g.client
	if timeout > 0 && client != nil {
		copied := *client
		copied.Timeout = timeout
		client = &copied
	}
	rules := robotsRules{fetched: true}
	if client != nil {
		rules.disallow = fetchRobotsDisallow(ctx, client, origin)
	}

	g.mu.Lock()
	g.cache[origin] = rules
	g.mu.Unlock()
	return rules
}

// fetchRobotsDisallow GETs robots.txt and returns the Disallow prefixes for the
// wildcard user agent.
func fetchRobotsDisallow(ctx context.Context, client *http.Client, origin string) []string {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/robots.txt", nil)
	if err != nil {
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil
	}
	body := make([]byte, 0, 4096)
	buffer := make([]byte, 4096)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			body = append(body, buffer[:n]...)
		}
		if readErr != nil || len(body) > 1<<20 {
			break
		}
	}
	return parseRobotsDisallow(string(body))
}

// parseRobotsDisallow parses the User-agent: * groups and collects Disallow paths.
func parseRobotsDisallow(body string) []string {
	disallow := make([]string, 0, 8)
	appliesToAll := false
	inAgentBlock := false
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if index := strings.IndexByte(line, ':'); index >= 0 {
			key := strings.ToLower(strings.TrimSpace(line[:index]))
			value := strings.TrimSpace(line[index+1:])
			switch key {
			case "user-agent":
				if value == "*" {
					appliesToAll = true
					inAgentBlock = true
				} else {
					appliesToAll = false
					inAgentBlock = false
				}
			case "disallow":
				if inAgentBlock && appliesToAll && value != "" {
					disallow = append(disallow, value)
				}
			}
		}
	}
	return disallow
}
