// Package extract is the zero-dependency pre-filter for Exploration Engine V2.
//
// It turns raw discovered links into canonical, deduplicated candidates and
// compresses a whole page of several hundred links into a handful of structured
// LinkCluster values plus a PageStructuralDigest. Nothing here touches the
// database, the network, Redis or any legacy crawlfrontier package: the engine
// and planner in later waves adapt these pure computations to the domain types.
package extract

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
)

// CanonicalURL is the normalized identity of a discovered link. Fingerprint is
// the SHA-256 of Canonical and is the dedup key the planner and node store use;
// RegistrableDomain and Path support scope checks and path-template clustering.
type CanonicalURL struct {
	Raw               string
	Canonical         string
	Fingerprint       string
	Scheme            string
	Host              string
	RegistrableDomain string
	Path              string
}

// compoundPublicSuffixes holds the two-label public suffixes that need three
// labels to form a registrable domain (.co.uk, .com.cn, ...). This is a small
// fixed table, not a full PSL: exploration targets news outlets and rejecting a
// handful of well-known compound suffixes is enough to keep cross-domain scope
// checks honest without pulling in an external dependency.
var compoundPublicSuffixes = map[string]struct{}{
	"co.uk": {}, "org.uk": {}, "gov.uk": {}, "ac.uk": {},
	"com.au": {}, "net.au": {}, "org.au": {},
	"co.nz": {}, "com.br": {}, "com.mx": {}, "com.tr": {},
	"com.cn": {}, "org.cn": {}, "gov.cn": {}, "net.cn": {},
	"com.hk": {}, "com.tw": {}, "com.sg": {},
	"co.jp": {}, "co.kr": {}, "co.in": {}, "co.id": {}, "co.il": {},
	"com.ar": {}, "com.sa": {}, "com.ng": {},
}

// trackingParams is the set of common click-tracking query parameters that never
// change the article identity. utm_* is matched by prefix in isTrackingParam.
var trackingParams = map[string]struct{}{
	"fbclid": {}, "gclid": {}, "gclsrc": {}, "dclid": {}, "msclkid": {},
	"yclid": {}, "gbraid": {}, "wbraid": {}, "mc_cid": {}, "mc_eid": {},
	"_hsenc": {}, "_hsmi": {}, "mkt_tok": {}, "igshid": {}, "spm": {},
	"from": {}, "share": {}, "ref": {}, "ref_src": {}, "source": {},
	"referrer": {}, "campaign": {}, "cmpid": {}, "ocid": {}, "smid": {},
}

// CanonicalizeURL resolves rawURL against baseURL when it is relative, then
// normalizes scheme, host, port, path and query so that one article reached
// through different tracking links yields a single Fingerprint. Only http and
// https are accepted; anything else (mailto, javascript, ftp, ...) reports
// false so the caller can drop it. queryAllowlist names query parameters that
// must be preserved even when they look like tracking parameters.
func CanonicalizeURL(rawURL, baseURL string, queryAllowlist []string) (CanonicalURL, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return CanonicalURL{}, false
	}

	parsed, ok := resolveParse(trimmed, baseURL)
	if !ok {
		return CanonicalURL{}, false
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return CanonicalURL{}, false
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return CanonicalURL{}, false
	}

	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}

	hostForURL := host
	if strings.Contains(host, ":") { // IPv6 literal
		hostForURL = "[" + host + "]"
	}
	if port != "" {
		hostForURL += ":" + port
	}

	path := normalizeURLPath(parsed.EscapedPath())
	query := normalizeQuery(parsed.Query(), queryAllowlist)

	canonical := scheme + "://" + hostForURL + path
	if query != "" {
		canonical += "?" + query
	}

	sum := sha256.Sum256([]byte(canonical))
	return CanonicalURL{
		Raw:               rawURL,
		Canonical:         canonical,
		Fingerprint:       hex.EncodeToString(sum[:]),
		Scheme:            scheme,
		Host:              host,
		RegistrableDomain: registrableDomain(host),
		Path:              path,
	}, true
}

// resolveParse parses trimmed as a URL, first resolving it against baseURL when
// both are parseable so relative hrefs inherit the page scheme and host.
func resolveParse(trimmed, baseURL string) (*url.URL, bool) {
	reference, err := url.Parse(trimmed)
	if err != nil {
		return nil, false
	}
	if reference.IsAbs() {
		return reference, true
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, false
	}
	return base.ResolveReference(reference), true
}

// normalizeURLPath collapses duplicate slashes, guarantees a leading slash and
// trims the trailing slash (except for the root) so /world//2026/ and
// /world/2026 compare equal.
func normalizeURLPath(path string) string {
	if path == "" {
		return "/"
	}
	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if path == "/" {
		return "/"
	}
	return strings.TrimRight(path, "/")
}

// normalizeQuery keeps only non-tracking parameters (unless allowlisted), then
// sorts keys and values and re-encodes so the byte string is deterministic.
func normalizeQuery(values url.Values, allowlist []string) string {
	if len(values) == 0 {
		return ""
	}
	allowed := make(map[string]struct{}, len(allowlist))
	for _, entry := range allowlist {
		key := strings.ToLower(strings.TrimSpace(entry))
		if key != "" {
			allowed[key] = struct{}{}
		}
	}
	type pair struct{ key, value string }
	pairs := make([]pair, 0, len(values))
	for rawKey, entries := range values {
		key := strings.ToLower(rawKey)
		if isTrackingParam(key) {
			if _, keep := allowed[key]; !keep {
				continue
			}
		}
		for _, value := range entries {
			pairs = append(pairs, pair{key: key, value: value})
		}
	}
	if len(pairs) == 0 {
		return ""
	}
	sort.Slice(pairs, func(left, right int) bool {
		if pairs[left].key != pairs[right].key {
			return pairs[left].key < pairs[right].key
		}
		return pairs[left].value < pairs[right].value
	})
	ordered := url.Values{}
	for _, entry := range pairs {
		ordered.Add(entry.key, entry.value)
	}
	return ordered.Encode()
}

// isTrackingParam reports whether key is a click-tracking parameter to strip.
func isTrackingParam(key string) bool {
	if strings.HasPrefix(key, "utm_") {
		return true
	}
	_, ok := trackingParams[key]
	return ok
}

// registrableDomain returns the eTLD+1 of a hostname, keeping three labels for
// the compound suffixes in compoundPublicSuffixes and stripping a leading www.
func registrableDomain(hostname string) string {
	normalized := strings.TrimPrefix(strings.Trim(strings.ToLower(hostname), "."), "www.")
	if normalized == "" || !strings.Contains(normalized, ".") {
		return normalized
	}
	parts := make([]string, 0, 4)
	for _, part := range strings.Split(normalized, ".") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) <= 2 {
		return normalized
	}
	tail := parts[len(parts)-2] + "." + parts[len(parts)-1]
	if _, ok := compoundPublicSuffixes[tail]; ok {
		return parts[len(parts)-3] + "." + tail
	}
	return tail
}
