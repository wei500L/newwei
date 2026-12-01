package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

const stepColumns = "`id`, `runId`, `orgId`, `sequence`, `phase`, `nodeId`, `title`, `summary`, `decisionPayload`, `metrics`, `durationMs`, `error`, `createdAt`"

func scanStep(row rowScanner) (*domain.ExplorationStep, error) {
	var (
		id, runID, orgID, phase, title, summary string
		sequence                                int
		nodeID, lastError                       sql.NullString
		decisionPayload, metrics                []byte
		durationMs                              int
		createdAt                               sql.NullTime
	)
	err := row.Scan(
		&id, &runID, &orgID, &sequence, &phase, &nodeID, &title, &summary,
		&decisionPayload, &metrics, &durationMs, &lastError, &createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFoundError("exploration step")
	}
	if err != nil {
		return nil, err
	}
	step := &domain.ExplorationStep{
		ID:         id,
		RunID:      runID,
		OrgID:      orgID,
		Sequence:   sequence,
		Phase:      domain.StepPhase(phase),
		NodeID:     stringPtr(nodeID),
		Title:      title,
		Summary:    summary,
		DurationMs: durationMs,
		Error:      stringPtr(lastError),
	}
	if step.DecisionPayload, err = decodeStepDecision(decisionPayload); err != nil {
		return nil, err
	}
	if step.Metrics, err = decodeStepMetrics(metrics); err != nil {
		return nil, err
	}
	if createdAt.Valid {
		step.CreatedAt = createdAt.Time.UTC()
	}
	return step, nil
}

// AppendStep inserts a timeline entry. When Sequence <= 0 the next sequence is
// allocated inside a transaction that first locks the parent run row, so two
// concurrent steps can never reserve the same sequence.
func (s *MySQLStore) AppendStep(ctx context.Context, step *domain.ExplorationStep) (*domain.ExplorationStep, error) {
	if step == nil || step.RunID == "" || step.OrgID == "" {
		return nil, domain.InvalidInput("step runId and orgId are required")
	}
	if step.ID == "" {
		id, err := newRowID()
		if err != nil {
			return nil, dbError(err)
		}
		step.ID = id
	}
	now := nowUTC()
	step.CreatedAt = now
	var decisionPayload, metrics []byte
	var err error
	if step.DecisionPayload != nil {
		if decisionPayload, err = json.Marshal(step.DecisionPayload); err != nil {
			return nil, domain.InvalidInput("decisionPayload must be serialisable")
		}
	}
	if step.Metrics != nil {
		if metrics, err = json.Marshal(step.Metrics); err != nil {
			return nil, domain.InvalidInput("metrics must be serialisable")
		}
	}
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		var lockedID string
		if err := tx.QueryRowContext(ctx, "SELECT `id` FROM `ExplorationRun` WHERE `id` = ? AND `orgId` = ? FOR UPDATE", step.RunID, step.OrgID).Scan(&lockedID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("exploration run")
			}
			return err
		}
		if step.Sequence <= 0 {
			var nextSequence int
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(`sequence`), 0) + 1 FROM `ExplorationStep` WHERE `runId` = ?", step.RunID).Scan(&nextSequence); err != nil {
				return err
			}
			step.Sequence = nextSequence
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO `ExplorationStep` ("+stepColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)",
			step.ID, step.RunID, step.OrgID, step.Sequence, string(step.Phase), nullString(step.NodeID),
			step.Title, step.Summary, nullableBytes(decisionPayload), nullableBytes(metrics),
			step.DurationMs, nullString(step.Error), now)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return step, nil
}

// ListSteps returns the timeline for a run in ascending sequence order.
func (s *MySQLStore) ListSteps(ctx context.Context, filter domain.StepFilter) ([]*domain.ExplorationStep, error) {
	where := []string{"`orgId` = ?", "`runId` = ?"}
	args := []any{filter.OrgID, filter.RunID}
	if filter.Phase != nil {
		where = append(where, "`phase` = ?")
		args = append(args, string(*filter.Phase))
	}
	query := "SELECT " + stepColumns + " FROM `ExplorationStep` WHERE " + strings.Join(where, " AND ") + " ORDER BY `sequence` ASC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	out := []*domain.ExplorationStep{}
	for rows.Next() {
		step, err := scanStep(rows)
		if err != nil {
			return nil, dbError(err)
		}
		out = append(out, step)
	}
	if err := rows.Err(); err != nil {
		return nil, dbError(err)
	}
	return out, nil
}
