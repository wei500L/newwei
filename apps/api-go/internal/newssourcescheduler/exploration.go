package newssourcescheduler

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/delivery"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// This file is the minimal Exploration V2 bridge: a source whose config carries a
// non-empty explorationMissionId dispatches a V2 run through the injected
// ExplorationStarter instead of the legacy crawl path. A source without the field
// is dispatched exactly as before, so the addition is inert until an operator
// opts a source in.

// ExplorationStarter starts one Exploration V2 run. The engine's *Runner
// satisfies it; the scheduler depends on this narrow interface so it never
// imports the engine package directly.
type ExplorationStarter interface {
	StartRun(ctx context.Context, req domain.StartRunRequest) (*domain.ExplorationRun, error)
}

// explorationSourceConfig is the subset of NewsSource.config the bridge reads.
// NewsSource.config is an open JSON document, so only the single opted-in key is
// decoded here.
type explorationSourceConfig struct {
	ExplorationMissionID string `json:"explorationMissionId"`
}

// explorationMissionIDFromConfig returns the trimmed explorationMissionId from a
// source config, or "" when absent/malformed. A malformed config is treated as
// "not configured" so dispatch keeps its legacy behaviour.
func explorationMissionIDFromConfig(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var config explorationSourceConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return ""
	}
	return strings.TrimSpace(config.ExplorationMissionID)
}

// dispatchExploration starts a V2 run for an opted-in source and advances its
// schedule exactly like the legacy dispatcher so the cron does not re-dispatch in
// a tight loop. Articles produced by the run flow straight into itemsingest via
// the default delivery policy (autoIngestToItems=true) bound to the source id.
func (s *Service) dispatchExploration(ctx context.Context, source *source, missionID string, scheduledFor, now time.Time) (dispatchOutcome, error) {
	language := ""
	if source.Language != nil {
		language = *source.Language
	}
	snapshot := delivery.NewsSourceSnapshot{
		ID:                   source.ID,
		OrgID:                source.OrgID,
		Name:                 source.Name,
		URL:                  source.URL,
		Language:             language,
		ExplorationMissionID: &missionID,
	}
	request := delivery.BuildStartRunRequest("", snapshot)
	run, err := s.exploration.StartRun(ctx, request)
	if err != nil {
		s.logWarn("exploration v2 run failed to start",
			"sourceId", source.ID, "orgId", source.OrgID, "error", err)
		return dispatchOutcome{}, err
	}
	nextRunAt := s.computeNextRunAt(source, scheduledFor, now, nil)
	if err := s.updateLastRunAndNextRun(ctx, source, scheduledFor, nextRunAt, false); err != nil {
		return dispatchOutcome{}, err
	}
	runID := ""
	if run != nil {
		runID = run.ID
	}
	s.logInfo("dispatched exploration v2 run",
		"sourceId", source.ID, "orgId", source.OrgID, "runId", runID, "missionId", missionID)
	return dispatchOutcome{
		SourceID:        source.ID,
		Mode:            "exploration_v2",
		ScheduledFor:    isoMillis(now),
		NextRunAt:       isoMillis(nextRunAt),
		ScheduledCount:  1,
		SkippedCount:    0,
		EnqueueFailures: 0,
		PipelineJobIDs:  []string{},
		CrawlTaskIDs:    []string{},
		Reason:          pipelineDispatchReasonOK,
	}, nil
}
