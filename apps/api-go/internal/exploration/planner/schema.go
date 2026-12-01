package planner

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/litellmcompat"
)

// Errors returned by the strongly typed parsers and the learner entry checks.
var (
	// ErrInvalidPlanResponse marks a model response that is not valid JSON for
	// the expected schema, or carries an unknown enum value.
	ErrInvalidPlanResponse = errors.New("planner: invalid model response")
	// ErrUnsafeBlueprintPatch marks a candidate config patch that tries to smuggle
	// executable code, credentials, request headers or model-extraction settings
	// into the blueprint.
	ErrUnsafeBlueprintPatch = errors.New("planner: unsafe blueprint patch rejected")
	// ErrPlannerUnavailable marks a planner without a usable model or client.
	ErrPlannerUnavailable = errors.New("planner: model or client unavailable")
	// ErrCircuitOpen marks a call rejected by the tenant circuit breaker.
	ErrCircuitOpen = errors.New("planner: tenant circuit open")
)

const planSchemaJSON = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["strategyAction", "decisionReason", "confidence", "clusters"],
  "properties": {
    "strategyAction": {
      "type": "string",
      "enum": ["continue", "focus_articles", "expand_hubs", "backoff_challenge", "stop_saturated"]
    },
    "decisionReason": { "type": "string" },
    "confidence": { "type": "number", "minimum": 0, "maximum": 1 },
    "clusters": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["clusterKey", "action", "priority", "selectedUrls", "reason", "confidence"],
        "properties": {
          "clusterKey": { "type": "string" },
          "action": {
            "type": "string",
            "enum": ["expand", "fetch", "skip", "focus_articles", "expand_hubs"]
          },
          "inferredKind": {
            "type": "string",
            "enum": ["seed", "hub", "list", "article", "feed", "unknown"]
          },
          "priority": { "type": "number", "minimum": 0, "maximum": 1 },
          "selectedUrls": { "type": "array", "items": { "type": "string" } },
          "reason": { "type": "string" },
          "confidence": { "type": "number", "minimum": 0, "maximum": 1 }
        }
      }
    }
  }
}`

const reflectSchemaJSON = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["rationale", "confidence", "config"],
  "properties": {
    "rationale": { "type": "string" },
    "confidence": { "type": "number", "minimum": 0, "maximum": 1 },
    "diffSummary": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "addedPatterns": { "type": "array", "items": { "type": "string" } },
        "removedPatterns": { "type": "array", "items": { "type": "string" } },
        "changedFields": { "type": "array", "items": { "type": "string" } },
        "notes": { "type": "string" }
      }
    },
    "config": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "matchHost": { "type": "string" },
        "entryStrategy": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "seedMode": { "type": "string", "enum": ["auto", "sitemap", "rss", "manual"] },
            "seeds": { "type": "array", "items": { "type": "string" } },
            "useSitemap": { "type": "boolean" },
            "useRss": { "type": "boolean" },
            "allowAutoDiscovery": { "type": "boolean" }
          }
        },
        "scope": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "includePatterns": { "type": "array", "items": { "type": "string" } },
            "excludePatterns": { "type": "array", "items": { "type": "string" } },
            "domainScope": { "type": "string", "enum": ["registrable_domain", "host", "any"] },
            "maxDepth": { "type": "integer", "minimum": 1, "maximum": 6 }
          }
        },
        "structure": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "hubPatterns": { "type": "array", "items": { "type": "string" } },
            "listPatterns": { "type": "array", "items": { "type": "string" } },
            "articlePatterns": { "type": "array", "items": { "type": "string" } },
            "paginationPattern": { "type": "string" }
          }
        },
        "fetch": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "respectRobots": { "type": "boolean" },
            "timeoutSeconds": { "type": "integer", "minimum": 1, "maximum": 120 },
            "retryCount": { "type": "integer", "minimum": 0, "maximum": 5 },
            "userAgent": { "type": "string" }
          }
        },
        "autoPromote": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "enabled": { "type": "boolean" },
            "minDeliveredArticles": { "type": "integer", "minimum": 0 },
            "minAverageQualityScore": { "type": "number", "minimum": 0, "maximum": 1 },
            "maxErrorRate": { "type": "number", "minimum": 0, "maximum": 1 }
          }
        }
      }
    }
  }
}`

// PlanResponseFormat returns the strict JSON schema for one plan decision.
func PlanResponseFormat() *litellmcompat.ResponseFormat {
	return &litellmcompat.ResponseFormat{
		Type: "json_schema",
		JSONSchema: &litellmcompat.JSONSchemaFormat{
			Name:   "exploration_plan_decision",
			Schema: json.RawMessage(planSchemaJSON),
		},
	}
}

// ReflectResponseFormat returns the strict JSON schema for one blueprint patch.
func ReflectResponseFormat() *litellmcompat.ResponseFormat {
	return &litellmcompat.ResponseFormat{
		Type: "json_schema",
		JSONSchema: &litellmcompat.JSONSchemaFormat{
			Name:   "exploration_blueprint_patch",
			Schema: json.RawMessage(reflectSchemaJSON),
		},
	}
}

type planDecisionWire struct {
	StrategyAction string                `json:"strategyAction"`
	DecisionReason string                `json:"decisionReason"`
	Confidence     float64               `json:"confidence"`
	Clusters       []clusterDecisionWire `json:"clusters"`
}

type clusterDecisionWire struct {
	ClusterKey   string   `json:"clusterKey"`
	Action       string   `json:"action"`
	InferredKind string   `json:"inferredKind"`
	Priority     float64  `json:"priority"`
	SelectedURLs []string `json:"selectedUrls"`
	Reason       string   `json:"reason"`
	Confidence   float64  `json:"confidence"`
}

// ParsePlanDecision parses and validates one model plan response into the
// strongly typed domain decision. Unknown enum values and malformed JSON are
// reported as ErrInvalidPlanResponse so the caller can trip its circuit and
// degrade to the heuristic fallback.
func ParsePlanDecision(content string) (*domain.PlanDecision, error) {
	raw, err := stripCodeFence(content)
	if err != nil {
		return nil, err
	}
	var wire planDecisionWire
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPlanResponse, err)
	}
	strategy := domain.StrategyAction(strings.TrimSpace(wire.StrategyAction))
	if !strategy.Valid() {
		return nil, fmt.Errorf("%w: unknown strategyAction %q", ErrInvalidPlanResponse, wire.StrategyAction)
	}
	decisions := make([]domain.ClusterDecision, 0, len(wire.Clusters))
	for _, cluster := range wire.Clusters {
		action := domain.DecisionAction(strings.TrimSpace(cluster.Action))
		if !validDecisionAction(action) {
			return nil, fmt.Errorf("%w: unknown cluster action %q", ErrInvalidPlanResponse, cluster.Action)
		}
		kind := domain.NodeKind(strings.TrimSpace(cluster.InferredKind))
		if !kind.Valid() {
			kind = domain.NodeKindUnknown
		}
		decisions = append(decisions, domain.ClusterDecision{
			ClusterKey:   cluster.ClusterKey,
			Action:       action,
			InferredKind: kind,
			Priority:     clamp01(cluster.Priority),
			SelectedURLs: sanitizeURLs(cluster.SelectedURLs),
			Reason:       cluster.Reason,
			Confidence:   clamp01(cluster.Confidence),
		})
	}
	return &domain.PlanDecision{
		StrategyAction:   strategy,
		ClusterDecisions: decisions,
		DecisionSource:   domain.DecisionSourceAIPlanner,
		DecisionReason:   wire.DecisionReason,
		Confidence:       clamp01(wire.Confidence),
	}, nil
}

type blueprintPatchWire struct {
	Rationale   string                      `json:"rationale"`
	Confidence  float64                     `json:"confidence"`
	DiffSummary domain.BlueprintDiffSummary `json:"diffSummary"`
	Config      domain.BlueprintConfig      `json:"config"`
}

// forbiddenPatchTokens are substrings that must never appear in a blueprint
// patch string. They cover executable URLs, credentials, request headers and any
// model-extraction configuration the deterministic fetcher must never carry.
var forbiddenPatchTokens = []string{
	"javascript:",
	"<script",
	"eval(",
	"document.cookie",
	"authorization:",
	"proxy-authorization:",
	"bearer ",
	"api_key",
	"apikey",
	"llm_config",
	"llmconfig",
	"extraction_strategy",
	"extractionstrategy",
	"llmextractionstrategy",
}

// ParseBlueprintPatchProposal parses and validates one reflection response into a
// candidate blueprint patch. The strongly typed config drops any unknown field,
// and every string leaf is checked against the forbidden-token list so an
// injected config can never carry code, credentials or model-extraction settings.
func ParseBlueprintPatchProposal(content string) (*domain.BlueprintPatchProposal, error) {
	raw, err := stripCodeFence(content)
	if err != nil {
		return nil, err
	}
	var wire blueprintPatchWire
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPlanResponse, err)
	}
	if err := checkBlueprintPatchSafety(wire.Config); err != nil {
		return nil, err
	}
	config := wire.Config
	config.Normalize()
	if !config.EntryStrategy.SeedMode.Valid() {
		return nil, fmt.Errorf("%w: invalid seedMode %q", ErrInvalidPlanResponse, config.EntryStrategy.SeedMode)
	}
	if !config.Scope.DomainScope.Valid() {
		return nil, fmt.Errorf("%w: invalid domainScope %q", ErrInvalidPlanResponse, config.Scope.DomainScope)
	}
	return &domain.BlueprintPatchProposal{
		Rationale:       wire.Rationale,
		Config:          config,
		DiffSummary:     wire.DiffSummary,
		Confidence:      clamp01(wire.Confidence),
		Valid:           true,
		EvidenceMetrics: domain.EvidenceMetrics{},
	}, nil
}

// checkBlueprintPatchSafety rejects any string leaf carrying code, credentials,
// headers or model-extraction settings, and any multi-line value (header
// injection). The offending token is named but the value is never echoed.
func checkBlueprintPatchSafety(config domain.BlueprintConfig) error {
	for _, value := range collectConfigStrings(config) {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("%w: multi-line config value", ErrUnsafeBlueprintPatch)
		}
		lower := strings.ToLower(value)
		for _, token := range forbiddenPatchTokens {
			if strings.Contains(lower, token) {
				return fmt.Errorf("%w: forbidden token %q", ErrUnsafeBlueprintPatch, token)
			}
		}
	}
	return nil
}

// collectConfigStrings returns every string leaf of a blueprint config.
func collectConfigStrings(config domain.BlueprintConfig) []string {
	values := []string{
		config.MatchHost,
		config.Structure.PaginationPattern,
		config.Fetch.UserAgent,
	}
	values = append(values, config.EntryStrategy.Seeds...)
	values = append(values, config.Scope.IncludePatterns...)
	values = append(values, config.Scope.ExcludePatterns...)
	values = append(values, config.Structure.HubPatterns...)
	values = append(values, config.Structure.ListPatterns...)
	values = append(values, config.Structure.ArticlePatterns...)
	return values
}

// stripCodeFence removes an optional ```json ... ``` wrapper some models add
// despite the schema instruction, then trims whitespace. An empty body is an
// invalid response.
func stripCodeFence(content string) (string, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty response", ErrInvalidPlanResponse)
	}
	if strings.HasPrefix(trimmed, "```") {
		trimmed = strings.TrimPrefix(trimmed, "```")
		trimmed = strings.TrimPrefix(trimmed, "json")
		if index := strings.Index(trimmed, "```"); index >= 0 {
			trimmed = trimmed[:index]
		}
		trimmed = strings.TrimSpace(trimmed)
	}
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty response body", ErrInvalidPlanResponse)
	}
	return trimmed, nil
}

// validDecisionAction whitelists the per-cluster decision actions.
func validDecisionAction(action domain.DecisionAction) bool {
	switch action {
	case domain.DecisionActionExpand,
		domain.DecisionActionFetch,
		domain.DecisionActionSkip,
		domain.DecisionActionFocusArticle,
		domain.DecisionActionExpandHubs:
		return true
	default:
		return false
	}
}

// sanitizeURLs keeps only absolute http(s) URLs, trims spaces and deduplicates,
// so a model cannot smuggle a non-crawlable or scripted reference into a select
// list.
func sanitizeURLs(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// clamp01 bounds a model-provided confidence or priority to [0, 1].
func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}
