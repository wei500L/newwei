package extract

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// RawLink is one anchor discovered on a page before scope filtering.
type RawLink struct {
	Href        string
	Text        string
	Title       string
	Group       string
	SectionHint string
}

// RawPageInput is the fetched page handed to BuildPageDigest. FinalURL is the
// URL after redirects and, when set, is the base for resolving relative hrefs.
type RawPageInput struct {
	URL         string
	FinalURL    string
	Title       string
	Markdown    string
	HTMLSnippet string
	StatusCode  int
	Links       []RawLink
	Now         time.Time
}

// LinkCluster is a set of links that share a (host, path-template) shape. The
// planner reasons over clusters instead of hundreds of raw URLs.
type LinkCluster struct {
	ClusterKey        string
	PathTemplate      string
	InferredKind      string
	TotalCount        int
	AvgHeuristicScore float64
	AvgFreshnessScore float64
	TopSamples        []ScoredCandidate
	AllCandidates     []ScoredCandidate
}

// PageStructuralDigest is the compressed page summary the AI planner consumes.
type PageStructuralDigest struct {
	CanonicalURL     string
	Title            string
	DetectedLanguage string
	PlainTextChars   int
	LinkCount        int
	LinkDensity      float64
	LikelyPageKind   string
	Challenge        ChallengeVerdict
	Clusters         []LinkCluster
	DroppedByReason  map[string]int
}

// maxClusters caps the digest so a page of hundreds of links compresses to the
// handful of highest-value clusters the planner can reason about.
const maxClusters = 12

// topSampleCount is how many representative candidates each cluster keeps.
const topSampleCount = 5

var (
	markdownImagePattern = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	markdownLinkPattern  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	htmlTagPattern       = regexp.MustCompile(`<[^>]+>`)

	// dateSegmentPattern matches a whole segment that is a date.
	dateSegmentPattern = regexp.MustCompile(`^(?:19|20)\d{2}[-./]\d{1,2}[-./]\d{1,2}$|^(?:19|20)\d{2}\d{2}\d{2}$`)
	// yearSegmentPattern matches a bare 4-digit year segment.
	yearSegmentPattern = regexp.MustCompile(`^(?:19|20)\d{2}$`)
	// shortNumberPattern matches a 1-2 digit month/day segment.
	shortNumberPattern = regexp.MustCompile(`^\d{1,2}$`)
	// longIDPattern matches a long numeric id, optionally before an extension or
	// after a content/article prefix.
	longIDPattern = regexp.MustCompile(`^(?:(?:content|article|p|id|post)[_-]?)?\d{4,}(?:\.html?)?$`)
	// slugPattern matches a multi-token slug (or a long hyphenated token).
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:[-_][a-z0-9]+){2,}$`)
)

// BuildPageDigest canonicalizes, scope-filters, scores and clusters every link
// on a page, and computes the structural signals (text size, link density,
// language, page kind, challenge verdict) the AI planner uses in place of a raw
// link dump. Allowed links are deduplicated by Fingerprint keeping the highest
// scoring candidate; rejected links are tallied in DroppedByReason.
func BuildPageDigest(input RawPageInput, scope ScopePolicy, rules HeuristicRules) PageStructuralDigest {
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	base := input.FinalURL
	if strings.TrimSpace(base) == "" {
		base = input.URL
	}

	digest := PageStructuralDigest{
		Title:           input.Title,
		LinkCount:       len(input.Links),
		DroppedByReason: map[string]int{},
		Challenge:       DetectChallenge(input.StatusCode, input.Title, input.Markdown, input.HTMLSnippet),
	}
	if canon, ok := CanonicalizeURL(input.URL, base, scope.QueryParamAllowlist); ok {
		digest.CanonicalURL = canon.Canonical
	}

	plainChars, linkChars, plainText := analyzeText(input.Markdown, input.HTMLSnippet)
	digest.PlainTextChars = plainChars
	digest.DetectedLanguage = detectLanguage(plainText)
	if plainChars > 0 {
		digest.LinkDensity = round4(clamp01(float64(linkChars) / float64(plainChars)))
	}

	deduped := make(map[string]ScoredCandidate, len(input.Links))
	for _, link := range input.Links {
		canon, ok := CanonicalizeURL(link.Href, base, scope.QueryParamAllowlist)
		if !ok {
			digest.DroppedByReason["invalid_url"]++
			continue
		}
		if verdict := CheckScope(canon, scope); !verdict.Allowed {
			digest.DroppedByReason[verdict.RejectReason]++
			continue
		}
		// Only the anchor's own title feeds the heuristic. Falling back to the
		// page-level title would leak its keywords (e.g. "Breaking") into every
		// child link and inflate scores uniformly, so it is intentionally not used.
		title := link.Title
		sectionHint := link.SectionHint
		if sectionHint == "" {
			sectionHint = link.Group
		}
		scored := ScoreCandidate(CandidateInput{
			Canon:       canon,
			LinkText:    link.Text,
			Title:       title,
			SectionHint: sectionHint,
			Now:         now,
		}, rules)
		if existing, ok := deduped[canon.Fingerprint]; ok && existing.HeuristicScore >= scored.HeuristicScore {
			continue
		}
		deduped[canon.Fingerprint] = scored
	}

	digest.Clusters = buildClusters(deduped)
	digest.LikelyPageKind = classifyPageKind(digest)
	return digest
}

// buildClusters groups scored candidates by (host, path-template), computes
// aggregate scores and keeps the highest-value top samples and clusters.
func buildClusters(candidates map[string]ScoredCandidate) []LinkCluster {
	type bucket struct {
		template string
		values   []ScoredCandidate
	}
	groups := make(map[string]*bucket, len(candidates))
	for _, candidate := range candidates {
		template := templatizePath(candidate.Canon.Path)
		key := candidate.Canon.Host + "|" + template
		entry, ok := groups[key]
		if !ok {
			entry = &bucket{template: template}
			groups[key] = entry
		}
		entry.values = append(entry.values, candidate)
	}

	clusters := make([]LinkCluster, 0, len(groups))
	for key, entry := range groups {
		sortCandidatesByScore(entry.values)
		heuristicSum := 0.0
		freshnessSum := 0.0
		for _, candidate := range entry.values {
			heuristicSum += candidate.HeuristicScore
			freshnessSum += candidate.FreshnessScore
		}
		kind := dominantKind(entry.values)
		top := entry.values
		if len(top) > topSampleCount {
			top = top[:topSampleCount]
		}
		clusters = append(clusters, LinkCluster{
			ClusterKey:        key,
			PathTemplate:      entry.template,
			InferredKind:      kind,
			TotalCount:        len(entry.values),
			AvgHeuristicScore: round4(heuristicSum / float64(len(entry.values))),
			AvgFreshnessScore: round4(freshnessSum / float64(len(entry.values))),
			TopSamples:        top,
			AllCandidates:     entry.values,
		})
	}

	sort.Slice(clusters, func(left, right int) bool {
		leftScore := 0.7*clusters[left].AvgHeuristicScore + 0.3*clusters[left].AvgFreshnessScore
		rightScore := 0.7*clusters[right].AvgHeuristicScore + 0.3*clusters[right].AvgFreshnessScore
		if leftScore != rightScore {
			return leftScore > rightScore
		}
		if clusters[left].TotalCount != clusters[right].TotalCount {
			return clusters[left].TotalCount > clusters[right].TotalCount
		}
		return clusters[left].ClusterKey < clusters[right].ClusterKey
	})

	if len(clusters) > maxClusters {
		clusters = clusters[:maxClusters]
	}
	return clusters
}

// sortCandidatesByScore orders candidates by combined score descending.
func sortCandidatesByScore(values []ScoredCandidate) {
	sort.SliceStable(values, func(left, right int) bool {
		leftScore := values[left].CombinedScore()
		rightScore := values[right].CombinedScore()
		if leftScore != rightScore {
			return leftScore > rightScore
		}
		return values[left].Canon.Canonical < values[right].Canon.Canonical
	})
}

// dominantKind returns the most common inferred kind in a cluster, breaking ties
// in a fixed kind order for determinism.
func dominantKind(values []ScoredCandidate) string {
	counts := map[string]int{}
	for _, value := range values {
		counts[value.InferredKind]++
	}
	order := []string{KindArticle, KindList, KindHub, KindFeed, KindUnknown}
	best := KindUnknown
	bestCount := -1
	for _, kind := range order {
		if counts[kind] > bestCount {
			best = kind
			bestCount = counts[kind]
		}
	}
	return best
}

// templatizePath replaces date runs, long numeric ids and long slugs with
// {date}/{id}/{slug} so links that differ only by those tokens collapse into one
// template (e.g. /world/2026/11/29/slug-a and /world/2026/11/30/slug-b both
// become /world/{date}/{slug}).
func templatizePath(path string) string {
	segments := splitPathSegments(path)
	if len(segments) == 0 {
		return "/"
	}
	out := make([]string, 0, len(segments))
	for index := 0; index < len(segments); index++ {
		segment := strings.ToLower(segments[index])
		if dateSegmentPattern.MatchString(segment) {
			out = append(out, "{date}")
			continue
		}
		if yearSegmentPattern.MatchString(segment) &&
			index+1 < len(segments) && shortNumberPattern.MatchString(segments[index+1]) {
			out = append(out, "{date}")
			if index+2 < len(segments) && shortNumberPattern.MatchString(segments[index+2]) {
				index += 2
			} else {
				index++
			}
			continue
		}
		if longIDPattern.MatchString(segment) {
			out = append(out, "{id}")
			continue
		}
		if slugPattern.MatchString(segment) || (len(segment) >= 30 && strings.Contains(segment, "-")) {
			out = append(out, "{slug}")
			continue
		}
		out = append(out, segment)
	}
	return "/" + strings.Join(out, "/")
}

// classifyPageKind infers what kind of page this digest describes from the
// challenge verdict and link density, so the planner knows whether it is on a
// thin challenge shell, an article body or a link-rich index.
func classifyPageKind(digest PageStructuralDigest) string {
	if digest.Challenge.Detected {
		return "challenge"
	}
	switch {
	case digest.PlainTextChars >= 1200 && digest.LinkDensity < 0.15:
		return "article"
	case digest.LinkDensity >= 0.35:
		return "list"
	case digest.LinkDensity >= 0.2:
		return "hub"
	default:
		return "unknown"
	}
}

// analyzeText strips markdown/html markup and returns the visible character
// count, the anchor-text character count and the plain text used for language
// detection.
func analyzeText(markdown, htmlSnippet string) (plainChars, linkChars int, plainText string) {
	source := markdown
	if strings.TrimSpace(source) == "" {
		source = htmlSnippet
	}
	if strings.TrimSpace(source) == "" {
		return 0, 0, ""
	}
	source = htmlTagPattern.ReplaceAllString(source, " ")
	source = markdownImagePattern.ReplaceAllString(source, " ")
	source = markdownLinkPattern.ReplaceAllStringFunc(source, func(match string) string {
		sub := markdownLinkPattern.FindStringSubmatch(match)
		if len(sub) > 1 {
			linkChars += utf8.RuneCountInString(sub[1])
			return " " + sub[1] + " "
		}
		return " "
	})
	source = strings.NewReplacer("#", " ", "*", " ", "_", " ", "`", " ", ">", " ").Replace(source)

	var builder strings.Builder
	for _, r := range source {
		if unicode.IsSpace(r) {
			continue
		}
		plainChars++
		builder.WriteRune(r)
	}
	return plainChars, linkChars, builder.String()
}

// detectLanguage classifies text as zh / en / mixed / unknown by the CJK rune
// ratio over letters only.
func detectLanguage(text string) string {
	cjkCount := 0
	latinCount := 0
	for _, r := range text {
		switch {
		case isCJK(r):
			cjkCount++
		case unicode.IsLetter(r):
			latinCount++
		}
	}
	total := cjkCount + latinCount
	if total == 0 {
		return "unknown"
	}
	cjkRatio := float64(cjkCount) / float64(total)
	switch {
	case cjkRatio >= 0.3:
		return "zh"
	case cjkRatio <= 0.05 && latinCount > 0:
		return "en"
	case cjkCount > 0 && latinCount > 0:
		return "mixed"
	case latinCount > 0:
		return "en"
	default:
		return "unknown"
	}
}
