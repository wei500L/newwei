package extract

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// ChallengeVerdict reports whether a fetched page is an anti-bot challenge
// instead of the real content. Reason is a stable lower_snake key.
type ChallengeVerdict struct {
	Detected bool
	Reason   string
}

// challengeSignals maps a stable reason to the lower-case substrings that mark
// a specific anti-bot vendor or interstitial. A single strong phrase is enough.
var challengeSignals = []struct {
	reason  string
	phrases []string
}{
	{"cloudflare_challenge", []string{
		"just a moment", "attention required", "checking your browser before accessing",
		"cf-challenge", "cf_chl_opt", "cf_chl_prog", "turnstile", "please enable cookies",
		"enable javascript and cookies to continue",
		"please enable js and disable any ad blocker", "please enable javascript",
	}},
	{"akamai_challenge", []string{
		"access denied", "reference #", "akamai", "ak_bmsc",
	}},
	{"perimeterx_challenge", []string{
		"perimeterx", "px-captcha", "please verify you are a human",
	}},
	{"datadome_challenge", []string{
		"datadome", "geo.captcha-delivery", "captcha-delivery.com",
	}},
	{"captcha_challenge", []string{
		"recaptcha", "hcaptcha", "g-recaptcha", "verify you are human",
		"are you human", "verification required", "you are being rate limited",
		"automated requests", "bot detection", "security check",
	}},
}

// jsRedirectShellPattern detects a nearly empty page that only bounces the client
// through JavaScript or a meta refresh.
var jsRedirectShellPattern = regexp.MustCompile(`(?i)(?:window\.location|location\.href|location\.replace|http-equiv\s*=\s*["']?refresh)`)

// DetectChallenge classifies a fetch result as an anti-bot challenge. Transport
// status 403/429/503 and known vendor interstitials are reported so the engine
// can back off instead of treating the challenge page as a thin article.
func DetectChallenge(statusCode int, title, markdown, htmlSnippet string) ChallengeVerdict {
	switch statusCode {
	case 403:
		return ChallengeVerdict{Detected: true, Reason: "http_status_403"}
	case 429:
		return ChallengeVerdict{Detected: true, Reason: "http_status_429"}
	case 503:
		return ChallengeVerdict{Detected: true, Reason: "http_status_503"}
	}

	haystack := strings.ToLower(strings.Join([]string{title, markdown, htmlSnippet}, "\n"))
	for _, group := range challengeSignals {
		for _, phrase := range group.phrases {
			if strings.Contains(haystack, phrase) {
				return ChallengeVerdict{Detected: true, Reason: group.reason}
			}
		}
	}

	if isJSRedirectShell(markdown, htmlSnippet) {
		return ChallengeVerdict{Detected: true, Reason: "js_redirect_shell"}
	}

	return ChallengeVerdict{}
}

// isJSRedirectShell reports a very short page whose only content is a script or
// meta redirect, a classic soft anti-bot interstitial.
func isJSRedirectShell(markdown, htmlSnippet string) bool {
	if !jsRedirectShellPattern.MatchString(htmlSnippet) && !jsRedirectShellPattern.MatchString(markdown) {
		return false
	}
	visible := strings.TrimSpace(markdown)
	if visible == "" {
		visible = strings.TrimSpace(htmlSnippet)
	}
	return utf8.RuneCountInString(visible) < 400
}
