package extract

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FreshnessBucket names the freshness band of a candidate. It is a stable
// lower_snake value the planner can branch on.
type FreshnessBucket string

const (
	FreshnessBreaking24h FreshnessBucket = "breaking_24h"
	FreshnessRecent72h   FreshnessBucket = "recent_72h"
	FreshnessWeek        FreshnessBucket = "week"
	FreshnessMonth       FreshnessBucket = "month"
	FreshnessStale       FreshnessBucket = "stale"
	FreshnessUnknown     FreshnessBucket = "unknown"
)

// DefaultFreshnessWindowHours is the anchor for the smooth decay when the caller
// does not supply a window.
const DefaultFreshnessWindowHours = 72

// FreshnessResult is EstimateFreshness's output. Score is a smoothed [0,1]
// freshness prior, DetectedAt is the parsed publication instant when one was
// found, and Bucket labels the band.
type FreshnessResult struct {
	Score      float64
	DetectedAt *time.Time
	Bucket     string
}

var (
	// urlPathDatePattern matches a /YYYY/MM/DD/ style dated path segment.
	urlPathDatePattern = regexp.MustCompile(`/(20\d{2})/(\d{1,2})/(\d{1,2})(?:/|$)`)
	// urlDashDatePattern matches YYYY-MM-DD anywhere in the path.
	urlDashDatePattern = regexp.MustCompile(`(20\d{2})-(\d{1,2})-(\d{1,2})`)
	// urlCompactDatePattern matches a bare YYYYMMDD run of digits, guarded by
	// word boundaries so it does not fire inside a longer numeric id.
	urlCompactDatePattern = regexp.MustCompile(`\b(20\d{2})(\d{2})(\d{2})\b`)
	// textChineseDatePattern matches YYYY年MM月DD日 in anchor/title text.
	textChineseDatePattern = regexp.MustCompile(`(20\d{2})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日`)
	// relativeChinesePattern captures "N分钟前" and "N小时前".
	relativeChinesePattern = regexp.MustCompile(`(\d+)\s*(分钟|小時|小时|天)\s*前`)
	// relativeEnglishPattern captures "N mins ago" / "N hours ago" / "N days ago".
	relativeEnglishPattern = regexp.MustCompile(`(?i)(\d+)\s*(min|mins|minute|minutes|hour|hours|hr|hrs|day|days)\s+ago`)
)

// EstimateFreshness estimates how fresh an article is from its URL path and
// anchor text. A dated path or an explicit Chinese/relative time yields a
// smoothly decaying score tied to windowHours; when no date exists it returns a
// neutral prior of 0.45 with the "unknown" bucket rather than a death sentence,
// because plenty of fresh articles have undated slugs.
func EstimateFreshness(urlPath, linkText string, now time.Time, windowHours int) FreshnessResult {
	window := float64(windowHours)
	if window <= 0 {
		window = DefaultFreshnessWindowHours
	}

	if detected, ok := detectURLDate(urlPath); ok {
		return freshnessFromInstant(detected, now, window)
	}
	if detected, ok := detectTextDate(linkText); ok {
		return freshnessFromInstant(detected, now, window)
	}
	if ageHours, ok := detectRelativeTime(linkText); ok {
		detected := now.Add(-time.Duration(ageHours * float64(time.Hour)))
		return freshnessFromAge(ageHours, detected, window)
	}

	return FreshnessResult{Score: 0.45, Bucket: string(FreshnessUnknown)}
}

// detectURLDate extracts a publication date from a URL path, trying the dotted,
// dash and compact forms in order.
func detectURLDate(urlPath string) (time.Time, bool) {
	if match := urlPathDatePattern.FindStringSubmatch(urlPath); match != nil {
		return dateFromParts(match[1], match[2], match[3])
	}
	if match := urlDashDatePattern.FindStringSubmatch(urlPath); match != nil {
		return dateFromParts(match[1], match[2], match[3])
	}
	if match := urlCompactDatePattern.FindStringSubmatch(urlPath); match != nil {
		return dateFromParts(match[1], match[2], match[3])
	}
	return time.Time{}, false
}

// detectTextDate extracts YYYY年MM月DD日 from anchor or title text.
func detectTextDate(linkText string) (time.Time, bool) {
	if match := textChineseDatePattern.FindStringSubmatch(linkText); match != nil {
		return dateFromParts(match[1], match[2], match[3])
	}
	return time.Time{}, false
}

// dateFromParts builds a UTC midnight instant, rejecting impossible dates.
func dateFromParts(yearStr, monthStr, dayStr string) (time.Time, bool) {
	year, err := strconv.Atoi(yearStr)
	if err != nil {
		return time.Time{}, false
	}
	month, err := strconv.Atoi(monthStr)
	if err != nil || month < 1 || month > 12 {
		return time.Time{}, false
	}
	day, err := strconv.Atoi(dayStr)
	if err != nil || day < 1 || day > 31 {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC), true
}

// detectRelativeTime converts "刚刚" / "N分钟前" / "N小时前" / "N天前" / "just now"
// / "N mins ago" / "N hours ago" into an age in hours.
func detectRelativeTime(linkText string) (float64, bool) {
	lowered := strings.ToLower(strings.TrimSpace(linkText))
	if lowered == "" {
		return 0, false
	}
	if strings.Contains(lowered, "刚刚") || strings.Contains(lowered, "just now") {
		return 0, true
	}
	if strings.Contains(lowered, "今天") || strings.Contains(lowered, "today") {
		return 2, true
	}
	if match := relativeChinesePattern.FindStringSubmatch(lowered); match != nil {
		value, err := strconv.Atoi(match[1])
		if err != nil {
			return 0, false
		}
		switch match[2] {
		case "分钟":
			return float64(value) / 60, true
		case "小時", "小时":
			return float64(value), true
		case "天":
			return float64(value) * 24, true
		}
	}
	if match := relativeEnglishPattern.FindStringSubmatch(lowered); match != nil {
		value, err := strconv.Atoi(match[1])
		if err != nil {
			return 0, false
		}
		switch strings.ToLower(match[2]) {
		case "min", "mins", "minute", "minutes":
			return float64(value) / 60, true
		case "hour", "hours", "hr", "hrs":
			return float64(value), true
		case "day", "days":
			return float64(value) * 24, true
		}
	}
	return 0, false
}

// freshnessFromInstant scores an absolute publication instant against now.
func freshnessFromInstant(detected, now time.Time, window float64) FreshnessResult {
	ageHours := now.Sub(detected).Hours()
	stamp := detected
	return freshnessFromAge(ageHours, stamp, window)
}

// freshnessFromAge applies the smooth decay and bucket classification.
func freshnessFromAge(ageHours float64, detected time.Time, window float64) FreshnessResult {
	if ageHours < 0 {
		ageHours = 0
	}
	score := 1.0 / (1.0 + ageHours/window)
	stamp := detected
	return FreshnessResult{
		Score:      round4(score),
		DetectedAt: &stamp,
		Bucket:     string(freshnessBucket(ageHours)),
	}
}

// freshnessBucket maps an age in hours to its band.
func freshnessBucket(ageHours float64) FreshnessBucket {
	switch {
	case ageHours <= 24:
		return FreshnessBreaking24h
	case ageHours <= 72:
		return FreshnessRecent72h
	case ageHours <= 168:
		return FreshnessWeek
	case ageHours <= 720:
		return FreshnessMonth
	default:
		return FreshnessStale
	}
}
