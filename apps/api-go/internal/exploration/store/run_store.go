package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

const runColumns = "`id`, `orgId`, `missionId`, `blueprintId`, `blueprintVersion`, `mode`, `status`, `goalPrompt`, `seedUrls`, `topicKeywords`, `guardrails`, `deliveryPolicy`, `budgetUsage`, `counters`, `pagesFetched`, `articlesFound`, `articlesDelivered`, `llmCallsUsed`, `tokensUsed`, `failedNodes`, `stopReason`, `lastError`, `startedAt`, `finishedAt`, `createdById`, `createdAt`, `updatedAt`"

func scanRun(row rowScanner) (*domain.ExplorationRun, error) {
	var (
		id, orgID, mode, status, goalPrompt, createdByID string
		missionID, blueprintID, stopReason, lastError    sql.NullString
		blueprintVersion                                 sql.NullInt64
		seedURLs, topicKeywords                          []byte
		guardrails, deliveryPolicy                       []byte
		budgetUsage, counters                            []byte
		pagesFetched, articlesFound, articlesDelivered   int
		llmCallsUsed, tokensUsed, failedNodes            int
		startedAt, finishedAt                            sql.NullTime
		createdAt, updatedAt                             sql.NullTime
	)
	err := row.Scan(
		&id, &orgID, &missionID, &blueprintID, &blueprintVersion, &mode, &status, &goalPrompt,
		&seedURLs, &topicKeywords, &guardrails, &deliveryPolicy, &budgetUsage, &counters,
		&pagesFetched, &articlesFound, &articlesDelivered, &llmCallsUsed, &tokensUsed, &failedNodes,
		&stopReason, &lastError, &startedAt, &finishedAt, &createdByID, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFoundError("exploration run")
	}
	if err != nil {
		return nil, err
	}
	run := &domain.ExplorationRun{
		ID:                id,
		OrgID:             orgID,
		MissionID:         stringPtr(missionID),
		BlueprintID:       stringPtr(blueprintID),
		BlueprintVersion:  intPtr(blueprintVersion),
		Mode:              domain.RunMode(mode),
		Status:            domain.RunStatus(status),
		GoalPrompt:        goalPrompt,
		PagesFetched:      pagesFetched,
		ArticlesFound:     articlesFound,
		ArticlesDelivered: articlesDelivered,
		LLMCallsUsed:      llmCallsUsed,
		TokensUsed:        tokensUsed,
		FailedNodes:       failedNodes,
		StopReason:        stringPtr(stopReason),
		LastError:         stringPtr(lastError),
		StartedAt:         timePtr(startedAt),
		FinishedAt:        timePtr(finishedAt),
		CreatedByID:       createdByID,
	}
	if createdAt.Valid {
		run.CreatedAt = createdAt.Time.UTC()
	}
	if updatedAt.Valid {
		run.UpdatedAt = updatedAt.Time.UTC()
	}
	if run.SeedURLs, err = decodeStringSlice(seedURLs); err != nil {
		return nil, err
	}
	if run.TopicKeywords, err = decodeStringSlice(topicKeywords); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(guardrails, &run.Guardrails); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(deliveryPolicy, &run.DeliveryPolicy); err != nil {
		return nil, err
	}
	if run.BudgetUsage, err = decodeBudgetUsage(budgetUsage); err != nil {
		return nil, err
	}
	if run.Counters, err = decodeRunCounters(counters); err != nil {
		return nil, err
	}
	return run, nil
}

// CreateRun inserts a run and returns the stored row.
func (s *MySQLStore) CreateRun(ctx context.Context, run *domain.ExplorationRun) (*domain.ExplorationRun, error) {
	if run == nil {
		return nil, domain.InvalidInput("run is required")
	}
	if strings.TrimSpace(run.OrgID) == "" {
		return nil, domain.InvalidInput("orgId is required")
	}
	if run.ID == "" {
		id, err := newRowID()
		if err != nil {
			return nil, dbError(err)
		}
		run.ID = id
	}
	if run.Mode == "" {
		run.Mode = domain.RunModeProduction
	}
	if run.Status == "" {
		run.Status = domain.RunStatusPending
	}
	now := nowUTC()
	run.CreatedAt = now
	run.UpdatedAt = now
	seedURLs, err := json.Marshal(run.SeedURLs)
	if err != nil {
		return nil, domain.InvalidInput("seedUrls must be serialisable")
	}
	topicKeywords, err := json.Marshal(run.TopicKeywords)
	if err != nil {
		return nil, domain.InvalidInput("topicKeywords must be serialisable")
	}
	guardrails, err := json.Marshal(run.Guardrails)
	if err != nil {
		return nil, domain.InvalidInput("guardrails must be serialisable")
	}
	deliveryPolicy, err := json.Marshal(run.DeliveryPolicy)
	if err != nil {
		return nil, domain.InvalidInput("deliveryPolicy must be serialisable")
	}
	budgetUsage, err := json.Marshal(run.BudgetUsage)
	if err != nil {
		return nil, domain.InvalidInput("budgetUsage must be serialisable")
	}
	counters, err := json.Marshal(run.Counters)
	if err != nil {
		return nil, domain.InvalidInput("counters must be serialisable")
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO `ExplorationRun` ("+runColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		run.ID, run.OrgID, nullString(run.MissionID), nullString(run.BlueprintID), nullInt(run.BlueprintVersion),
		string(run.Mode), string(run.Status), run.GoalPrompt, seedURLs, topicKeywords, guardrails, deliveryPolicy,
		budgetUsage, counters, run.PagesFetched, run.ArticlesFound, run.ArticlesDelivered, run.LLMCallsUsed,
		run.TokensUsed, run.FailedNodes, nullString(run.StopReason), nullString(run.LastError),
		nullTime(run.StartedAt), nullTime(run.FinishedAt), run.CreatedByID, now, now)
	if err != nil {
		return nil, dbError(err)
	}
	return run, nil
}

// GetRun loads one run by id, scoped to orgId.
func (s *MySQLStore) GetRun(ctx context.Context, orgID, id string) (*domain.ExplorationRun, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM `ExplorationRun` WHERE `id` = ? AND `orgId` = ? LIMIT 1", id, orgID)
	run, err := scanRun(row)
	if err != nil {
		return nil, dbError(err)
	}
	return run, nil
}

// ListRuns returns a page of runs and the matching total for one org.
func (s *MySQLStore) ListRuns(ctx context.Context, filter domain.RunFilter) ([]*domain.ExplorationRun, int, error) {
	where := []string{"`orgId` = ?"}
	args := []any{filter.OrgID}
	if filter.MissionID != nil {
		where = append(where, "`missionId` = ?")
		args = append(args, *filter.MissionID)
	}
	if filter.Status != nil {
		where = append(where, "`status` = ?")
		args = append(args, string(*filter.Status))
	}
	if filter.Mode != nil {
		where = append(where, "`mode` = ?")
		args = append(args, string(*filter.Mode))
	}
	if term := strings.TrimSpace(filter.Search); term != "" {
		where = append(where, "`goalPrompt` LIKE ?")
		args = append(args, likePattern(term))
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, countClause("ExplorationRun", clause), args...).Scan(&total); err != nil {
		return nil, 0, dbError(err)
	}
	query := "SELECT " + runColumns + " FROM `ExplorationRun` WHERE " + clause +
		" ORDER BY `createdAt` DESC, `id` DESC" + limitClause(filter.Limit, filter.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, dbError(err)
	}
	defer rows.Close()
	out := []*domain.ExplorationRun{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, 0, dbError(err)
		}
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, dbError(err)
	}
	return out, total, nil
}

// TransitionRunStatus applies a compare-and-set status change. A lost race (or a
// foreign/missing run) updates zero rows; the two cases are then distinguished.
func (s *MySQLStore) TransitionRunStatus(ctx context.Context, orgID, id string, from, to domain.RunStatus, stopReason *string) (*domain.ExplorationRun, error) {
	if !from.Valid() || !to.Valid() {
		return nil, domain.InvalidInput("invalid run status transition")
	}
	now := nowUTC()
	setClauses := []string{
		"`status` = ?",
		"`stopReason` = COALESCE(?, `stopReason`)",
		"`finishedAt` = COALESCE(?, `finishedAt`)",
	}
	args := []any{string(to), nullString(stopReason)}
	var finishedAt any
	if to.IsTerminal() {
		finishedAt = now
	}
	args = append(args, finishedAt)
	// planning/exploring are the run's active phases: record the first time it
	// actually started and never overwrite it on later transitions.
	if to == domain.RunStatusPlanning || to == domain.RunStatusExploring {
		setClauses = append(setClauses, "`startedAt` = COALESCE(`startedAt`, ?)")
		args = append(args, now)
	}
	setClauses = append(setClauses, "`updatedAt` = ?")
	args = append(args, now, id, orgID, string(from))
	query := "UPDATE `ExplorationRun` SET " + strings.Join(setClauses, ", ") + " WHERE `id` = ? AND `orgId` = ? AND `status` = ?"
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, dbError(err)
	}
	if affected == 0 {
		return nil, s.runMissingOrConflict(ctx, orgID, id)
	}
	return s.GetRun(ctx, orgID, id)
}

// IncrementRunCounters applies an atomic counter delta: scalar columns use
// column = column + ?, and the counters JSON is updated in the same statement, so
// concurrent workers never clobber each other's increments.
func (s *MySQLStore) IncrementRunCounters(ctx context.Context, orgID, id string, delta domain.RunCounterDelta) (*domain.ExplorationRun, error) {
	now := nowUTC()
	result, err := s.db.ExecContext(ctx,
		"UPDATE `ExplorationRun` SET `pagesFetched` = `pagesFetched` + ?, `articlesFound` = `articlesFound` + ?, `articlesDelivered` = `articlesDelivered` + ?, `llmCallsUsed` = `llmCallsUsed` + ?, `tokensUsed` = `tokensUsed` + ?, `failedNodes` = `failedNodes` + ?, `counters` = JSON_SET(`counters`, '$.totalNodes', COALESCE(JSON_EXTRACT(`counters`, '$.totalNodes'), 0) + ?, '$.queuedNodes', COALESCE(JSON_EXTRACT(`counters`, '$.queuedNodes'), 0) + ?, '$.completedNodes', COALESCE(JSON_EXTRACT(`counters`, '$.completedNodes'), 0) + ?, '$.failedNodes', COALESCE(JSON_EXTRACT(`counters`, '$.failedNodes'), 0) + ?, '$.skippedNodes', COALESCE(JSON_EXTRACT(`counters`, '$.skippedNodes'), 0) + ?, '$.articlesFound', COALESCE(JSON_EXTRACT(`counters`, '$.articlesFound'), 0) + ?, '$.articlesDelivered', COALESCE(JSON_EXTRACT(`counters`, '$.articlesDelivered'), 0) + ?, '$.articlesRejected', COALESCE(JSON_EXTRACT(`counters`, '$.articlesRejected'), 0) + ?), `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?",
		delta.PagesFetched, delta.ArticlesFound, delta.ArticlesDelivered, delta.LLMCallsUsed, delta.TokensUsed, delta.FailedNodes,
		delta.TotalNodes, delta.QueuedNodes, delta.CompletedNodes, delta.FailedNodes, delta.SkippedNodes,
		delta.ArticlesFound, delta.ArticlesDelivered, delta.ArticlesRejected,
		now, id, orgID)
	if err != nil {
		return nil, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, dbError(err)
	}
	if affected == 0 {
		return nil, s.runMissingOrConflict(ctx, orgID, id)
	}
	return s.GetRun(ctx, orgID, id)
}

// ConsumeBudget debits a run's budget ledger under a row lock. It returns
// ErrBudgetExhausted (without mutating usage) when any guardrail would be crossed.
func (s *MySQLStore) ConsumeBudget(ctx context.Context, orgID, id string, cost domain.BudgetCost) (*domain.ExplorationRun, error) {
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var guardrailsRaw, usageRaw []byte
		var status string
		if err := tx.QueryRowContext(ctx, "SELECT `guardrails`, `budgetUsage`, `status` FROM `ExplorationRun` WHERE `id` = ? AND `orgId` = ? FOR UPDATE", id, orgID).Scan(&guardrailsRaw, &usageRaw, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("exploration run")
			}
			return err
		}
		var guardrails domain.BudgetGuardrails
		if err := json.Unmarshal(guardrailsRaw, &guardrails); err != nil {
			return err
		}
		usage, err := decodeBudgetUsage(usageRaw)
		if err != nil {
			return err
		}
		usage.PagesFetched += cost.Pages
		usage.LLMCallsUsed += cost.LLMCalls
		usage.TokensUsed += cost.Tokens
		usage.ElapsedSeconds += cost.ElapsedSeconds
		if usage.PagesFetched > guardrails.MaxPages {
			return domain.BudgetExhausted("page budget exhausted")
		}
		if usage.LLMCallsUsed > guardrails.MaxLLMCalls {
			return domain.BudgetExhausted("llm call budget exhausted")
		}
		if usage.TokensUsed > guardrails.MaxTokens {
			return domain.BudgetExhausted("token budget exhausted")
		}
		if usage.ElapsedSeconds > guardrails.TimeBudgetSeconds {
			return domain.BudgetExhausted("time budget exhausted")
		}
		encoded, err := json.Marshal(usage)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE `ExplorationRun` SET `budgetUsage` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?", encoded, nowUTC(), id, orgID)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return s.GetRun(ctx, orgID, id)
}

// runMissingOrConflict distinguishes "row does not exist / other tenant" (404)
// from "row exists but the CAS predicate failed" (409).
func (s *MySQLStore) runMissingOrConflict(ctx context.Context, orgID, id string) error {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM `ExplorationRun` WHERE `id` = ? AND `orgId` = ? LIMIT 1", id, orgID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NotFoundError("exploration run")
	}
	if err != nil {
		return dbError(err)
	}
	return domain.StateConflict("run is not in the expected state")
}
