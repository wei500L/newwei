package delivery

import (
	"fmt"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// NewsSourceSnapshot is the minimal projection of a news source required to
// start an exploration run. It is intentionally decoupled from the legacy
// newssourcescheduler package so Wave 3A/Wave 4 can feed it from any source.
type NewsSourceSnapshot struct {
	ID                   string
	OrgID                string
	Name                 string
	URL                  string
	Language             string
	Keywords             []string
	ExplorationMissionID *string
	MaxPages             int
	MaxDepth             int
}

// BuildStartRunRequest turns a news source into a standard ExplorationRun start
// request. Auto-ingest is forced on and the source id is bound as the delivery
// target so the resulting articles flow straight into newspipeline.
func BuildStartRunRequest(actorID string, source NewsSourceSnapshot) domain.StartRunRequest {
	guardrails := domain.DefaultBudgetGuardrails()
	if source.MaxPages > 0 {
		guardrails.MaxPages = source.MaxPages
	}
	if source.MaxDepth > 0 {
		guardrails.MaxDepth = source.MaxDepth
	}
	guardrails.Normalize()

	sourceID := strings.TrimSpace(source.ID)
	policy := domain.DefaultDeliveryPolicy()
	policy.AutoIngestToItems = true
	if sourceID != "" {
		policy.NewsSourceID = &sourceID
	}

	name := strings.TrimSpace(source.Name)
	url := strings.TrimSpace(source.URL)

	return domain.StartRunRequest{
		OrgID:          source.OrgID,
		MissionID:      source.ExplorationMissionID,
		Mode:           domain.RunModeProduction,
		GoalPrompt:     buildGoalPrompt(name, url, source.Language),
		SeedURLs:       seedURLs(url),
		TopicKeywords:  append([]string(nil), source.Keywords...),
		Guardrails:     guardrails,
		DeliveryPolicy: policy,
		NewsSourceID:   sourceIDPointer(sourceID),
		CreatedByID:    actorID,
	}
}

// NewsSourceTriggerAdapter is the seam Wave 3A and Wave 4 use to replace the
// legacy newssourcescheduler CompileNewsSourceOverlay compiler. It exposes the
// same snapshot to start-request conversion as a method for dependency wiring.
type NewsSourceTriggerAdapter struct{}

// BuildStartRunRequest implements the snapshot to start-request conversion.
func (NewsSourceTriggerAdapter) BuildStartRunRequest(actorID string, source NewsSourceSnapshot) domain.StartRunRequest {
	return BuildStartRunRequest(actorID, source)
}

// buildGoalPrompt renders the human/AI-readable exploration goal for a source.
func buildGoalPrompt(name, url, language string) string {
	target := name
	if target == "" {
		target = url
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "zh") {
		if url != "" && name != "" {
			return fmt.Sprintf("探索 %s（%s）并采集其最新文章。", name, url)
		}
		return fmt.Sprintf("探索 %s 并采集其最新文章。", target)
	}
	if url != "" && name != "" {
		return fmt.Sprintf("Explore %s (%s) and collect its latest articles.", name, url)
	}
	return fmt.Sprintf("Explore %s and collect its latest articles.", target)
}

// seedURLs returns the single seed URL when present, otherwise an empty slice.
func seedURLs(url string) []string {
	if url == "" {
		return []string{}
	}
	return []string{url}
}

// sourceIDPointer returns a pointer to the trimmed source id, or nil when empty.
func sourceIDPointer(sourceID string) *string {
	if sourceID == "" {
		return nil
	}
	return &sourceID
}
