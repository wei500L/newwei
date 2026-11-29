package domain

import (
	"fmt"
	"strings"
)

// DomainScope controls how far a run may wander from its seed host.
type DomainScope string

const (
	DomainScopeRegistrableDomain DomainScope = "registrable_domain"
	DomainScopeHost              DomainScope = "host"
	DomainScopeAny               DomainScope = "any"
)

// DomainScopes lists every valid domain scope.
var DomainScopes = []DomainScope{DomainScopeRegistrableDomain, DomainScopeHost, DomainScopeAny}

// Valid reports whether the domain scope is declared.
func (s DomainScope) Valid() bool {
	for _, candidate := range DomainScopes {
		if s == candidate {
			return true
		}
	}
	return false
}

// RobotsPolicy selects whether robots.txt is respected on fetch.
type RobotsPolicy string

const (
	RobotsPolicyRespect RobotsPolicy = "respect"
	RobotsPolicyIgnore  RobotsPolicy = "ignore"
)

// RobotsPolicies lists every valid robots policy.
var RobotsPolicies = []RobotsPolicy{RobotsPolicyRespect, RobotsPolicyIgnore}

// Valid reports whether the robots policy is declared.
func (p RobotsPolicy) Valid() bool {
	for _, candidate := range RobotsPolicies {
		if p == candidate {
			return true
		}
	}
	return false
}

// SeedMode selects how a blueprint discovers its initial seeds.
type SeedMode string

const (
	SeedModeAuto    SeedMode = "auto"
	SeedModeSitemap SeedMode = "sitemap"
	SeedModeRSS     SeedMode = "rss"
	SeedModeManual  SeedMode = "manual"
)

// SeedModes lists every valid seed mode.
var SeedModes = []SeedMode{SeedModeAuto, SeedModeSitemap, SeedModeRSS, SeedModeManual}

// Valid reports whether the seed mode is declared.
func (m SeedMode) Valid() bool {
	for _, candidate := range SeedModes {
		if m == candidate {
			return true
		}
	}
	return false
}

// BudgetGuardrails bounds a single exploration run. The zero value is not
// meaningful; callers start from DefaultBudgetGuardrails and override fields.
type BudgetGuardrails struct {
	MaxPages             int          `json:"maxPages"`
	MaxDepth             int          `json:"maxDepth"`
	MaxLLMCalls          int          `json:"maxLlmCalls"`
	MaxTokens            int          `json:"maxTokens"`
	MaxZeroYieldBatches  int          `json:"maxZeroYieldBatches"`
	MaxConcurrency       int          `json:"maxConcurrency"`
	TimeBudgetSeconds    int          `json:"timeBudgetSeconds"`
	DomainScope          DomainScope  `json:"domainScope"`
	RobotsPolicy         RobotsPolicy `json:"robotsPolicy"`
	FreshnessWindowHours int          `json:"freshnessWindowHours"`
}

// DefaultBudgetGuardrails returns the production defaults approved for V2.
func DefaultBudgetGuardrails() BudgetGuardrails {
	return BudgetGuardrails{
		MaxPages:             40,
		MaxDepth:             3,
		MaxLLMCalls:          12,
		MaxTokens:            40000,
		MaxZeroYieldBatches:  3,
		MaxConcurrency:       3,
		TimeBudgetSeconds:    300,
		DomainScope:          DomainScopeRegistrableDomain,
		RobotsPolicy:         RobotsPolicyRespect,
		FreshnessWindowHours: 72,
	}
}

// Normalize clamps every numeric field into its allowed range and replaces an
// empty enum with its default. It never rejects; call Validate afterwards to
// surface structural errors.
func (g *BudgetGuardrails) Normalize() {
	g.MaxPages = clampInt(g.MaxPages, 1, 500)
	g.MaxDepth = clampInt(g.MaxDepth, 1, 6)
	g.MaxLLMCalls = clampInt(g.MaxLLMCalls, 0, 50)
	g.MaxTokens = clampInt(g.MaxTokens, 0, 200000)
	g.MaxZeroYieldBatches = clampInt(g.MaxZeroYieldBatches, 1, 10)
	g.MaxConcurrency = clampInt(g.MaxConcurrency, 1, 8)
	g.TimeBudgetSeconds = clampInt(g.TimeBudgetSeconds, 10, 1800)
	g.FreshnessWindowHours = clampInt(g.FreshnessWindowHours, 1, 720)
	if g.DomainScope == "" {
		g.DomainScope = DomainScopeRegistrableDomain
	}
	if g.RobotsPolicy == "" {
		g.RobotsPolicy = RobotsPolicyRespect
	}
}

// Validate rejects out-of-range budgets and unknown enum values. Call it on raw
// input before Normalize if the caller wants to fail fast instead of clamping.
func (g BudgetGuardrails) Validate() error {
	if !g.DomainScope.Valid() {
		return InvalidInput(fmt.Sprintf("invalid domainScope %q", g.DomainScope))
	}
	if !g.RobotsPolicy.Valid() {
		return InvalidInput(fmt.Sprintf("invalid robotsPolicy %q", g.RobotsPolicy))
	}
	checks := []struct {
		name     string
		value    int
		min, max int
	}{
		{"maxPages", g.MaxPages, 1, 500},
		{"maxDepth", g.MaxDepth, 1, 6},
		{"maxLlmCalls", g.MaxLLMCalls, 0, 50},
		{"maxTokens", g.MaxTokens, 0, 200000},
		{"maxZeroYieldBatches", g.MaxZeroYieldBatches, 1, 10},
		{"maxConcurrency", g.MaxConcurrency, 1, 8},
		{"timeBudgetSeconds", g.TimeBudgetSeconds, 10, 1800},
		{"freshnessWindowHours", g.FreshnessWindowHours, 1, 720},
	}
	for _, check := range checks {
		if check.value < check.min || check.value > check.max {
			return InvalidInput(fmt.Sprintf("%s must be between %d and %d", check.name, check.min, check.max))
		}
	}
	return nil
}

// DeliveryPolicy governs whether an article that clears the quality gate is
// auto-ingested into the news pipeline. AutoIngestToItems defaults to true.
type DeliveryPolicy struct {
	AutoIngestToItems      bool    `json:"autoIngestToItems"`
	MinArticleQualityScore float64 `json:"minArticleQualityScore"`
	MinContentChars        int     `json:"minContentChars"`
	RequireTitle           bool    `json:"requireTitle"`
	NewsSourceID           *string `json:"newsSourceId"`
}

// DefaultDeliveryPolicy returns the delivery defaults. Auto-ingest is on so
// exploration output flows straight into newspipeline after the quality gate.
func DefaultDeliveryPolicy() DeliveryPolicy {
	return DeliveryPolicy{
		AutoIngestToItems:      true,
		MinArticleQualityScore: 0.55,
		MinContentChars:        200,
		RequireTitle:           true,
	}
}

// Normalize clamps the quality thresholds into their allowed ranges.
func (p *DeliveryPolicy) Normalize() {
	p.MinArticleQualityScore = clampFloat(p.MinArticleQualityScore, 0, 1)
	p.MinContentChars = clampInt(p.MinContentChars, 50, 50000)
}

// Validate rejects thresholds outside their allowed ranges.
func (p DeliveryPolicy) Validate() error {
	if p.MinArticleQualityScore < 0 || p.MinArticleQualityScore > 1 {
		return InvalidInput("minArticleQualityScore must be between 0 and 1")
	}
	if p.MinContentChars < 50 || p.MinContentChars > 50000 {
		return InvalidInput("minContentChars must be between 50 and 50000")
	}
	return nil
}

// EntryStrategy describes how a blueprint bootstraps its frontier.
type EntryStrategy struct {
	SeedMode           SeedMode `json:"seedMode"`
	Seeds              []string `json:"seeds"`
	UseSitemap         bool     `json:"useSitemap"`
	UseRSS             bool     `json:"useRss"`
	AllowAutoDiscovery bool     `json:"allowAutoDiscovery"`
}

// ScopeRules bounds which URLs the blueprint treats as in-scope.
type ScopeRules struct {
	IncludePatterns []string    `json:"includePatterns"`
	ExcludePatterns []string    `json:"excludePatterns"`
	DomainScope     DomainScope `json:"domainScope"`
	MaxDepth        int         `json:"maxDepth"`
}

// StructureRules captures learned URL templates per page role.
type StructureRules struct {
	HubPatterns       []string `json:"hubPatterns"`
	ListPatterns      []string `json:"listPatterns"`
	ArticlePatterns   []string `json:"articlePatterns"`
	PaginationPattern string   `json:"paginationPattern"`
}

// FetchRules captures learned fetch behaviour for the site.
type FetchRules struct {
	RespectRobots  bool   `json:"respectRobots"`
	TimeoutSeconds int    `json:"timeoutSeconds"`
	RetryCount     int    `json:"retryCount"`
	UserAgent      string `json:"userAgent"`
}

// AutoPromoteRules gates automatic promotion of a candidate blueprint version.
type AutoPromoteRules struct {
	Enabled                bool    `json:"enabled"`
	MinDeliveredArticles   int     `json:"minDeliveredArticles"`
	MinAverageQualityScore float64 `json:"minAverageQualityScore"`
	MaxErrorRate           float64 `json:"maxErrorRate"`
}

// BlueprintConfig is the strongly typed body of an ExplorationBlueprint.config
// JSON column. MatchHost is carried here so a candidate version is self-describing.
type BlueprintConfig struct {
	MatchHost     string           `json:"matchHost"`
	EntryStrategy EntryStrategy    `json:"entryStrategy"`
	Scope         ScopeRules       `json:"scope"`
	Structure     StructureRules   `json:"structure"`
	Fetch         FetchRules       `json:"fetch"`
	AutoPromote   AutoPromoteRules `json:"autoPromote"`
}

// DefaultBlueprintConfig returns a minimal auto-discovery config for matchHost.
func DefaultBlueprintConfig(matchHost string) BlueprintConfig {
	return BlueprintConfig{
		MatchHost: matchHost,
		EntryStrategy: EntryStrategy{
			SeedMode:           SeedModeAuto,
			UseSitemap:         true,
			UseRSS:             true,
			AllowAutoDiscovery: true,
		},
		Scope: ScopeRules{
			DomainScope: DomainScopeRegistrableDomain,
			MaxDepth:    3,
		},
		Fetch: FetchRules{
			RespectRobots:  true,
			TimeoutSeconds: 30,
			RetryCount:     1,
		},
		AutoPromote: AutoPromoteRules{
			Enabled:                false,
			MinDeliveredArticles:   3,
			MinAverageQualityScore: 0.6,
			MaxErrorRate:           0.3,
		},
	}
}

// Normalize fills empty enums with defaults and clamps numeric fields.
func (c *BlueprintConfig) Normalize() {
	c.MatchHost = strings.TrimSpace(c.MatchHost)
	if c.EntryStrategy.SeedMode == "" {
		c.EntryStrategy.SeedMode = SeedModeAuto
	}
	if c.Scope.DomainScope == "" {
		c.Scope.DomainScope = DomainScopeRegistrableDomain
	}
	c.Scope.MaxDepth = clampInt(c.Scope.MaxDepth, 1, 6)
	c.Fetch.TimeoutSeconds = clampInt(c.Fetch.TimeoutSeconds, 1, 120)
	c.Fetch.RetryCount = clampInt(c.Fetch.RetryCount, 0, 5)
	c.AutoPromote.MinAverageQualityScore = clampFloat(c.AutoPromote.MinAverageQualityScore, 0, 1)
	c.AutoPromote.MaxErrorRate = clampFloat(c.AutoPromote.MaxErrorRate, 0, 1)
}

// Validate rejects an empty match host, unknown enums and out-of-range timeouts.
func (c BlueprintConfig) Validate() error {
	if strings.TrimSpace(c.MatchHost) == "" {
		return InvalidInput("matchHost is required")
	}
	if !c.EntryStrategy.SeedMode.Valid() {
		return InvalidInput(fmt.Sprintf("invalid seedMode %q", c.EntryStrategy.SeedMode))
	}
	if !c.Scope.DomainScope.Valid() {
		return InvalidInput(fmt.Sprintf("invalid domainScope %q", c.Scope.DomainScope))
	}
	if c.Scope.MaxDepth < 1 || c.Scope.MaxDepth > 6 {
		return InvalidInput("scope.maxDepth must be between 1 and 6")
	}
	if c.Fetch.TimeoutSeconds < 1 || c.Fetch.TimeoutSeconds > 120 {
		return InvalidInput("fetch.timeoutSeconds must be between 1 and 120")
	}
	if c.Fetch.RetryCount < 0 || c.Fetch.RetryCount > 5 {
		return InvalidInput("fetch.retryCount must be between 0 and 5")
	}
	if c.AutoPromote.MinAverageQualityScore < 0 || c.AutoPromote.MinAverageQualityScore > 1 {
		return InvalidInput("autoPromote.minAverageQualityScore must be between 0 and 1")
	}
	if c.AutoPromote.MaxErrorRate < 0 || c.AutoPromote.MaxErrorRate > 1 {
		return InvalidInput("autoPromote.maxErrorRate must be between 0 and 1")
	}
	return nil
}

func clampInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func clampFloat(value, min, max float64) float64 {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
