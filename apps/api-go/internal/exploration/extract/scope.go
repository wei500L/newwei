package extract

import (
	"regexp"
	"strings"
	"sync"
)

// ScopePolicy is the crawl boundary for one exploration mission: which hosts
// are reachable, which domains are forbidden, which path patterns are excluded
// and which query parameters survive canonicalization for dedup.
type ScopePolicy struct {
	SeedHost            string
	DomainScope         string // "strict_hosts" or "registrable_domain" (default)
	AllowedHosts        []string
	BlockedDomains      []string
	ExcludePatterns     []string
	QueryParamAllowlist []string
}

// ScopeVerdict is CheckScope's result. RejectReason is a stable lower_snake key
// the digest aggregates into DroppedByReason.
type ScopeVerdict struct {
	Allowed      bool
	RejectReason string
}

// staticResourceExtensions are never crawlable pages.
var staticResourceExtensions = map[string]struct{}{
	".jpg": {}, ".jpeg": {}, ".png": {}, ".webp": {}, ".gif": {}, ".svg": {},
	".css": {}, ".js": {}, ".pdf": {}, ".mp4": {}, ".mp3": {}, ".zip": {},
	".woff2": {}, ".woff": {}, ".ico": {},
}

// utilityPathPrefixes are obvious non-news tool pages rejected by path prefix.
var utilityPathPrefixes = []string{
	"/login", "/signin", "/sign-in", "/signup", "/sign-up", "/register",
	"/account", "/privacy", "/terms", "/cookie", "/cookies", "/contact",
	"/about", "/advertise", "/advertising", "/subscribe", "/subscription",
	"/cart", "/checkout", "/wp-admin", "/wp-login", "/cdn-cgi/", "/help",
	"/support", "/faq", "/careers", "/jobs", "/sitemap",
}

// exclusionRegexCache memoizes compiled user ExcludePatterns so a digest over
// several hundred links compiles each pattern only once.
var exclusionRegexCache sync.Map // map[string]*regexp.Regexp

// CheckScope validates a canonical URL against the mission scope. The checks
// run in a fixed order so the first failing rule names the rejection reason:
// non-web extensions, host/domain boundary, blocked domains, utility tool paths
// and finally the caller's ExcludePatterns.
func CheckScope(canon CanonicalURL, policy ScopePolicy) ScopeVerdict {
	lowerPath := strings.ToLower(canon.Path)
	if ext := pathExtension(lowerPath); ext != "" {
		if _, blocked := staticResourceExtensions[ext]; blocked {
			return ScopeVerdict{RejectReason: "blocked_extension"}
		}
	}

	if !hostInScope(canon, policy) {
		return ScopeVerdict{RejectReason: "cross_domain"}
	}

	host := strings.ToLower(canon.Host)
	for _, domain := range policy.BlockedDomains {
		normalized := strings.Trim(strings.ToLower(strings.TrimSpace(domain)), ".")
		if normalized == "" {
			continue
		}
		if host == normalized || strings.HasSuffix(host, "."+normalized) {
			return ScopeVerdict{RejectReason: "blocked_domain"}
		}
	}

	for _, prefix := range utilityPathPrefixes {
		if lowerPath == prefix || strings.HasPrefix(lowerPath, prefix+"/") {
			return ScopeVerdict{RejectReason: "utility_path"}
		}
	}

	for _, pattern := range policy.ExcludePatterns {
		if matchExclude(lowerPath, canon.Canonical, pattern) {
			return ScopeVerdict{RejectReason: "excluded_pattern"}
		}
	}

	return ScopeVerdict{Allowed: true}
}

// hostInScope applies AllowedHosts when present, otherwise SeedHost with the
// configured DomainScope. AllowedHosts supports "*.example.com" wildcards.
func hostInScope(canon CanonicalURL, policy ScopePolicy) bool {
	host := strings.ToLower(canon.Host)
	if len(policy.AllowedHosts) > 0 {
		for _, entry := range policy.AllowedHosts {
			if matchHostPattern(host, entry) {
				return true
			}
		}
		if policy.SeedHost != "" && host == normalizeHost(policy.SeedHost) {
			return true
		}
		return false
	}
	if policy.SeedHost == "" {
		return true
	}
	seedHost := normalizeHost(policy.SeedHost)
	if policy.DomainScope == "strict_hosts" {
		return host == seedHost
	}
	seedDomain := registrableDomain(seedHost)
	return canon.RegistrableDomain != "" && canon.RegistrableDomain == seedDomain
}

// matchHostPattern matches host against an exact host or a "*.suffix" wildcard.
func matchHostPattern(host, pattern string) bool {
	normalized := normalizeHost(pattern)
	if normalized == "" {
		return false
	}
	if strings.HasPrefix(normalized, "*.") {
		suffix := normalized[1:] // ".example.com"
		return host == normalized[2:] || strings.HasSuffix(host, suffix)
	}
	return host == normalized
}

// normalizeHost lowercases and trims dots from a host pattern.
func normalizeHost(value string) string {
	return strings.Trim(strings.ToLower(strings.TrimSpace(value)), ".")
}

// pathExtension returns the lower-case file extension of a path, if any.
func pathExtension(path string) string {
	base := path
	if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
		base = base[slash+1:]
	}
	dot := strings.LastIndexByte(base, '.')
	if dot < 0 {
		return ""
	}
	return strings.ToLower(base[dot:])
}

// matchExclude treats a pattern as a regex (compiled and cached) and falls back
// to a plain substring when it is not a valid regexp.
func matchExclude(lowerPath, canonical, pattern string) bool {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return false
	}
	if compiled, ok := cachedExclusion(trimmed); ok {
		return compiled.MatchString(canonical)
	}
	return strings.Contains(lowerPath, strings.ToLower(trimmed)) ||
		strings.Contains(strings.ToLower(canonical), strings.ToLower(trimmed))
}

// cachedExclusion compiles and memoizes an exclusion regexp.
func cachedExclusion(pattern string) (*regexp.Regexp, bool) {
	if cached, ok := exclusionRegexCache.Load(pattern); ok {
		if compiled, ok := cached.(*regexp.Regexp); ok {
			return compiled, true
		}
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, false
	}
	exclusionRegexCache.Store(pattern, compiled)
	return compiled, true
}
