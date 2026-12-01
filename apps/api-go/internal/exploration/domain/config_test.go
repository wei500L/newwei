package domain

import (
	"errors"
	"testing"
)

func TestDefaultBudgetGuardrails(t *testing.T) {
	g := DefaultBudgetGuardrails()
	if g.MaxPages != 40 || g.MaxDepth != 3 || g.MaxLLMCalls != 12 || g.MaxTokens != 40000 {
		t.Fatalf("unexpected core defaults: %+v", g)
	}
	if g.MaxZeroYieldBatches != 3 || g.MaxConcurrency != 3 || g.TimeBudgetSeconds != 300 {
		t.Fatalf("unexpected batch defaults: %+v", g)
	}
	if g.DomainScope != DomainScopeRegistrableDomain {
		t.Fatalf("domainScope = %q", g.DomainScope)
	}
	if g.RobotsPolicy != RobotsPolicyRespect {
		t.Fatalf("robotsPolicy = %q", g.RobotsPolicy)
	}
	if g.FreshnessWindowHours != 72 {
		t.Fatalf("freshnessWindowHours = %d", g.FreshnessWindowHours)
	}
	if err := g.Validate(); err != nil {
		t.Fatalf("defaults must validate: %v", err)
	}
}

func TestBudgetGuardrailsNormalizeClamps(t *testing.T) {
	g := BudgetGuardrails{
		MaxPages:             10000,
		MaxDepth:             99,
		MaxLLMCalls:          -5,
		MaxTokens:            99999999,
		MaxZeroYieldBatches:  0,
		MaxConcurrency:       100,
		TimeBudgetSeconds:    5,
		FreshnessWindowHours: 5000,
	}
	g.Normalize()
	if g.MaxPages != 500 {
		t.Fatalf("maxPages = %d, want clamp to 500", g.MaxPages)
	}
	if g.MaxDepth != 6 {
		t.Fatalf("maxDepth = %d, want clamp to 6", g.MaxDepth)
	}
	if g.MaxLLMCalls != 0 {
		t.Fatalf("maxLLMCalls = %d, want clamp to 0", g.MaxLLMCalls)
	}
	if g.MaxTokens != 200000 {
		t.Fatalf("maxTokens = %d, want clamp to 200000", g.MaxTokens)
	}
	if g.MaxZeroYieldBatches != 1 {
		t.Fatalf("maxZeroYieldBatches = %d, want clamp to 1", g.MaxZeroYieldBatches)
	}
	if g.MaxConcurrency != 8 {
		t.Fatalf("maxConcurrency = %d, want clamp to 8", g.MaxConcurrency)
	}
	if g.TimeBudgetSeconds != 10 {
		t.Fatalf("timeBudgetSeconds = %d, want clamp to 10", g.TimeBudgetSeconds)
	}
	if g.FreshnessWindowHours != 720 {
		t.Fatalf("freshnessWindowHours = %d, want clamp to 720", g.FreshnessWindowHours)
	}
	// Empty enums fall back to their defaults during Normalize.
	if g.DomainScope != DomainScopeRegistrableDomain || g.RobotsPolicy != RobotsPolicyRespect {
		t.Fatalf("empty enums were not defaulted: %+v", g)
	}
}

func TestBudgetGuardrailsValidateRejects(t *testing.T) {
	cases := map[string]BudgetGuardrails{
		"bad domain scope": {MaxPages: 40, MaxDepth: 3, MaxLLMCalls: 12, MaxTokens: 40000, MaxZeroYieldBatches: 3, MaxConcurrency: 3, TimeBudgetSeconds: 300, FreshnessWindowHours: 72, DomainScope: "universe", RobotsPolicy: RobotsPolicyRespect},
		"bad robots":       {MaxPages: 40, MaxDepth: 3, MaxLLMCalls: 12, MaxTokens: 40000, MaxZeroYieldBatches: 3, MaxConcurrency: 3, TimeBudgetSeconds: 300, FreshnessWindowHours: 72, DomainScope: DomainScopeHost, RobotsPolicy: "whatever"},
		"pages zero":       {MaxPages: 0, MaxDepth: 3, MaxLLMCalls: 12, MaxTokens: 40000, MaxZeroYieldBatches: 3, MaxConcurrency: 3, TimeBudgetSeconds: 300, FreshnessWindowHours: 72, DomainScope: DomainScopeHost, RobotsPolicy: RobotsPolicyRespect},
		"depth too deep":   {MaxPages: 40, MaxDepth: 9, MaxLLMCalls: 12, MaxTokens: 40000, MaxZeroYieldBatches: 3, MaxConcurrency: 3, TimeBudgetSeconds: 300, FreshnessWindowHours: 72, DomainScope: DomainScopeHost, RobotsPolicy: RobotsPolicyRespect},
		"time too long":    {MaxPages: 40, MaxDepth: 3, MaxLLMCalls: 12, MaxTokens: 40000, MaxZeroYieldBatches: 3, MaxConcurrency: 3, TimeBudgetSeconds: 5000, FreshnessWindowHours: 72, DomainScope: DomainScopeHost, RobotsPolicy: RobotsPolicyRespect},
	}
	for name, guardrails := range cases {
		if err := guardrails.Validate(); err == nil {
			t.Fatalf("%s: expected validation error", name)
		}
	}
}

func TestDefaultDeliveryPolicyAutoIngestTrue(t *testing.T) {
	p := DefaultDeliveryPolicy()
	if !p.AutoIngestToItems {
		t.Fatal("autoIngestToItems must default to true")
	}
	if p.MinArticleQualityScore != 0.55 {
		t.Fatalf("minArticleQualityScore = %v", p.MinArticleQualityScore)
	}
	if p.MinContentChars != 200 {
		t.Fatalf("minContentChars = %d", p.MinContentChars)
	}
	if !p.RequireTitle {
		t.Fatal("requireTitle must default to true")
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("default policy must validate: %v", err)
	}
}

func TestDeliveryPolicyNormalizeAndValidate(t *testing.T) {
	p := DeliveryPolicy{MinArticleQualityScore: 3, MinContentChars: 10}
	p.Normalize()
	if p.MinArticleQualityScore != 1 {
		t.Fatalf("quality = %v, want clamp to 1", p.MinArticleQualityScore)
	}
	if p.MinContentChars != 50 {
		t.Fatalf("chars = %d, want clamp to 50", p.MinContentChars)
	}
	invalid := DeliveryPolicy{MinArticleQualityScore: 2, MinContentChars: 200}
	if err := invalid.Validate(); err == nil {
		t.Fatal("expected quality range rejection")
	}
	invalidChars := DeliveryPolicy{MinArticleQualityScore: 0.5, MinContentChars: 1}
	if err := invalidChars.Validate(); err == nil {
		t.Fatal("expected content chars range rejection")
	}
}

func TestBlueprintConfigValidate(t *testing.T) {
	valid := DefaultBlueprintConfig("news.example.com")
	valid.Normalize()
	if err := valid.Validate(); err != nil {
		t.Fatalf("default blueprint config must validate: %v", err)
	}

	emptyHost := valid
	emptyHost.MatchHost = "   "
	if err := emptyHost.Validate(); err == nil {
		t.Fatal("empty matchHost must be rejected")
	}

	badSeed := valid
	badSeed.EntryStrategy.SeedMode = "telepathy"
	if err := badSeed.Validate(); err == nil {
		t.Fatal("invalid seedMode must be rejected")
	}

	badScope := valid
	badScope.Scope.DomainScope = "galaxy"
	if err := badScope.Validate(); err == nil {
		t.Fatal("invalid domainScope must be rejected")
	}

	badTimeout := valid
	badTimeout.Fetch.TimeoutSeconds = 999
	if err := badTimeout.Validate(); err == nil {
		t.Fatal("out-of-range timeout must be rejected")
	}
}

func TestBlueprintConfigNormalizeDefaults(t *testing.T) {
	c := BlueprintConfig{MatchHost: " example.com ", Fetch: FetchRules{TimeoutSeconds: 999, RetryCount: 99}}
	c.Normalize()
	if c.MatchHost != "example.com" {
		t.Fatalf("matchHost was not trimmed: %q", c.MatchHost)
	}
	if c.EntryStrategy.SeedMode != SeedModeAuto {
		t.Fatalf("seedMode = %q, want auto", c.EntryStrategy.SeedMode)
	}
	if c.Scope.DomainScope != DomainScopeRegistrableDomain {
		t.Fatalf("domainScope = %q", c.Scope.DomainScope)
	}
	if c.Fetch.TimeoutSeconds != 120 {
		t.Fatalf("timeout = %d, want clamp to 120", c.Fetch.TimeoutSeconds)
	}
	if c.Fetch.RetryCount != 5 {
		t.Fatalf("retry = %d, want clamp to 5", c.Fetch.RetryCount)
	}
}

func TestIsPermanentError(t *testing.T) {
	if IsPermanentError(nil) {
		t.Fatal("nil is not permanent")
	}
	if !IsPermanentError(InvalidInput("bad")) {
		t.Fatal("400 must be permanent")
	}
	if !IsPermanentError(NotFoundError("run")) {
		t.Fatal("404 must be permanent")
	}
	if IsPermanentError(ServiceUnavailable("db down")) {
		t.Fatal("503 must be retryable")
	}
	if !IsPermanentError(Permanent(errors.New("boom"))) {
		t.Fatal("explicit permanent wrapper must be permanent")
	}
	if !errors.Is(NotFoundError("run"), ErrNotFound) {
		t.Fatal("NotFoundError must satisfy errors.Is(ErrNotFound)")
	}
}
