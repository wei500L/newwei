package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

const blueprintColumns = "`id`, `orgId`, `name`, `description`, `matchHost`, `status`, `activeVersion`, `config`, `reliabilityScore`, `consecutiveFailures`, `lastVerifiedAt`, `createdById`, `updatedById`, `createdAt`, `updatedAt`"

const blueprintVersionColumns = "`id`, `blueprintId`, `orgId`, `version`, `status`, `sourceRunId`, `rationale`, `evidenceMetrics`, `config`, `diffSummary`, `createdById`, `approvedById`, `approvedAt`, `createdAt`"

func scanBlueprint(row rowScanner) (*domain.ExplorationBlueprint, error) {
	var (
		id, orgID, name, matchHost, status, createdByID string
		description, updatedByID                        sql.NullString
		activeVersion                                   sql.NullInt64
		config                                          []byte
		reliabilityScore                                float64
		consecutiveFailures                             int
		lastVerifiedAt                                  sql.NullTime
		createdAt, updatedAt                            sql.NullTime
	)
	err := row.Scan(
		&id, &orgID, &name, &description, &matchHost, &status, &activeVersion, &config,
		&reliabilityScore, &consecutiveFailures, &lastVerifiedAt, &createdByID, &updatedByID,
		&createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFoundError("exploration blueprint")
	}
	if err != nil {
		return nil, err
	}
	decodedConfig, err := decodeBlueprintConfig(config)
	if err != nil {
		return nil, err
	}
	blueprint := &domain.ExplorationBlueprint{
		ID:                  id,
		OrgID:               orgID,
		Name:                name,
		Description:         stringPtr(description),
		MatchHost:           matchHost,
		Status:              domain.BlueprintStatus(status),
		ActiveVersion:       intPtr(activeVersion),
		Config:              decodedConfig,
		ReliabilityScore:    reliabilityScore,
		ConsecutiveFailures: consecutiveFailures,
		LastVerifiedAt:      timePtr(lastVerifiedAt),
		CreatedByID:         createdByID,
		UpdatedByID:         stringPtr(updatedByID),
	}
	if createdAt.Valid {
		blueprint.CreatedAt = createdAt.Time.UTC()
	}
	if updatedAt.Valid {
		blueprint.UpdatedAt = updatedAt.Time.UTC()
	}
	return blueprint, nil
}

func scanBlueprintVersion(row rowScanner) (*domain.ExplorationBlueprintVersion, error) {
	var (
		id, blueprintID, orgID, status, createdByID string
		version                                     int
		sourceRunID, rationale, approvedByID        sql.NullString
		evidenceMetrics, config, diffSummary        []byte
		approvedAt, createdAt                       sql.NullTime
	)
	err := row.Scan(
		&id, &blueprintID, &orgID, &version, &status, &sourceRunID, &rationale,
		&evidenceMetrics, &config, &diffSummary, &createdByID, &approvedByID, &approvedAt, &createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFoundError("exploration blueprint version")
	}
	if err != nil {
		return nil, err
	}
	decodedConfig, err := decodeBlueprintConfig(config)
	if err != nil {
		return nil, err
	}
	metrics, err := decodeEvidenceMetrics(evidenceMetrics)
	if err != nil {
		return nil, err
	}
	diff, err := decodeDiffSummary(diffSummary)
	if err != nil {
		return nil, err
	}
	versionRow := &domain.ExplorationBlueprintVersion{
		ID:              id,
		BlueprintID:     blueprintID,
		OrgID:           orgID,
		Version:         version,
		Status:          domain.BlueprintStatus(status),
		SourceRunID:     stringPtr(sourceRunID),
		Rationale:       stringPtr(rationale),
		EvidenceMetrics: metrics,
		Config:          decodedConfig,
		DiffSummary:     diff,
		CreatedByID:     createdByID,
		ApprovedByID:    stringPtr(approvedByID),
		ApprovedAt:      timePtr(approvedAt),
	}
	if createdAt.Valid {
		versionRow.CreatedAt = createdAt.Time.UTC()
	}
	return versionRow, nil
}

// CreateBlueprint inserts a blueprint and returns the stored row.
func (s *MySQLStore) CreateBlueprint(ctx context.Context, blueprint *domain.ExplorationBlueprint) (*domain.ExplorationBlueprint, error) {
	if blueprint == nil {
		return nil, domain.InvalidInput("blueprint is required")
	}
	if strings.TrimSpace(blueprint.OrgID) == "" {
		return nil, domain.InvalidInput("orgId is required")
	}
	if blueprint.ID == "" {
		id, err := newRowID()
		if err != nil {
			return nil, dbError(err)
		}
		blueprint.ID = id
	}
	if blueprint.Status == "" {
		blueprint.Status = domain.BlueprintStatusDraft
	}
	if blueprint.ReliabilityScore == 0 {
		blueprint.ReliabilityScore = 0.5
	}
	now := nowUTC()
	blueprint.CreatedAt = now
	blueprint.UpdatedAt = now
	config, err := json.Marshal(blueprint.Config)
	if err != nil {
		return nil, domain.InvalidInput("config must be serialisable")
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO `ExplorationBlueprint` ("+blueprintColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		blueprint.ID, blueprint.OrgID, blueprint.Name, nullString(blueprint.Description), blueprint.MatchHost,
		string(blueprint.Status), nullInt(blueprint.ActiveVersion), config, blueprint.ReliabilityScore,
		blueprint.ConsecutiveFailures, nullTime(blueprint.LastVerifiedAt), blueprint.CreatedByID,
		nullString(blueprint.UpdatedByID), now, now)
	if err != nil {
		return nil, dbError(err)
	}
	return blueprint, nil
}

// GetBlueprint loads one blueprint by id, scoped to orgId.
func (s *MySQLStore) GetBlueprint(ctx context.Context, orgID, id string) (*domain.ExplorationBlueprint, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+blueprintColumns+" FROM `ExplorationBlueprint` WHERE `id` = ? AND `orgId` = ? LIMIT 1", id, orgID)
	blueprint, err := scanBlueprint(row)
	if err != nil {
		return nil, dbError(err)
	}
	return blueprint, nil
}

// ListBlueprints returns blueprints for one org with optional filters.
func (s *MySQLStore) ListBlueprints(ctx context.Context, filter domain.BlueprintFilter) ([]*domain.ExplorationBlueprint, error) {
	where := []string{"`orgId` = ?"}
	args := []any{filter.OrgID}
	if term := strings.TrimSpace(filter.Search); term != "" {
		where = append(where, "(`name` LIKE ? OR `description` LIKE ? OR `matchHost` LIKE ?)")
		pattern := likePattern(term)
		args = append(args, pattern, pattern, pattern)
	}
	if filter.Status != nil {
		where = append(where, "`status` = ?")
		args = append(args, string(*filter.Status))
	}
	if host := strings.TrimSpace(filter.MatchHost); host != "" {
		where = append(where, "`matchHost` = ?")
		args = append(args, host)
	}
	query := "SELECT " + blueprintColumns + " FROM `ExplorationBlueprint` WHERE " + strings.Join(where, " AND ") +
		" ORDER BY `updatedAt` DESC, `createdAt` DESC" + limitClause(filter.Limit, filter.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	out := []*domain.ExplorationBlueprint{}
	for rows.Next() {
		blueprint, err := scanBlueprint(rows)
		if err != nil {
			return nil, dbError(err)
		}
		out = append(out, blueprint)
	}
	if err := rows.Err(); err != nil {
		return nil, dbError(err)
	}
	return out, nil
}

// UpdateBlueprint edits a blueprint's mutable fields, scoped to its org.
func (s *MySQLStore) UpdateBlueprint(ctx context.Context, blueprint *domain.ExplorationBlueprint) (*domain.ExplorationBlueprint, error) {
	if blueprint == nil || blueprint.ID == "" {
		return nil, domain.InvalidInput("blueprint id is required")
	}
	now := nowUTC()
	config, err := json.Marshal(blueprint.Config)
	if err != nil {
		return nil, domain.InvalidInput("config must be serialisable")
	}
	result, err := s.db.ExecContext(ctx,
		"UPDATE `ExplorationBlueprint` SET `name` = ?, `description` = ?, `matchHost` = ?, `status` = ?, `activeVersion` = ?, `config` = ?, `reliabilityScore` = ?, `consecutiveFailures` = ?, `lastVerifiedAt` = ?, `updatedById` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?",
		blueprint.Name, nullString(blueprint.Description), blueprint.MatchHost, string(blueprint.Status),
		nullInt(blueprint.ActiveVersion), config, blueprint.ReliabilityScore, blueprint.ConsecutiveFailures,
		nullTime(blueprint.LastVerifiedAt), nullString(blueprint.UpdatedByID), now, blueprint.ID, blueprint.OrgID)
	if err != nil {
		return nil, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, dbError(err)
	}
	if affected == 0 {
		return nil, domain.NotFoundError("exploration blueprint")
	}
	blueprint.UpdatedAt = now
	return blueprint, nil
}

// MatchBlueprintForHost finds the best non-archived blueprint for a host. A
// degraded blueprint is still returned so the engine can detect drift and fall
// back to auto-discovery. Lookup first tries an exact host match, then a single
// wildcard fallback on the parent host (news.example.com -> *.example.com).
func (s *MySQLStore) MatchBlueprintForHost(ctx context.Context, orgID, host string) (*domain.ExplorationBlueprint, error) {
	normalized := strings.ToLower(strings.TrimSpace(host))
	blueprint, err := s.matchBlueprintByHost(ctx, orgID, normalized)
	if err == nil {
		return blueprint, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	wildcard := wildcardForHost(normalized)
	if wildcard == "" {
		return nil, err
	}
	return s.matchBlueprintByHost(ctx, orgID, wildcard)
}

// matchBlueprintByHost runs one exact matchHost lookup scoped to orgId.
func (s *MySQLStore) matchBlueprintByHost(ctx context.Context, orgID, matchHost string) (*domain.ExplorationBlueprint, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+blueprintColumns+" FROM `ExplorationBlueprint` WHERE `orgId` = ? AND `matchHost` = ? AND `status` IN ('active', 'degraded') ORDER BY (`status` = 'active') DESC, `updatedAt` DESC LIMIT 1",
		orgID, matchHost)
	blueprint, err := scanBlueprint(row)
	if err != nil {
		return nil, dbError(err)
	}
	return blueprint, nil
}

// wildcardForHost derives a single-label wildcard key from a concrete host:
// news.example.com -> *.example.com. Apex hosts (example.com) and single-label
// hosts (localhost) have no meaningful parent, so they return "".
func wildcardForHost(host string) string {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	idx := strings.Index(host, ".")
	if idx <= 0 {
		return ""
	}
	parent := host[idx+1:]
	if parent == "" || !strings.Contains(parent, ".") {
		return ""
	}
	return "*." + parent
}

// CreateBlueprintVersion inserts a candidate/canonical version. When version <= 0
// it allocates the next version number for the blueprint inside a transaction.
func (s *MySQLStore) CreateBlueprintVersion(ctx context.Context, version *domain.ExplorationBlueprintVersion) (*domain.ExplorationBlueprintVersion, error) {
	if version == nil {
		return nil, domain.InvalidInput("blueprint version is required")
	}
	if version.BlueprintID == "" || version.OrgID == "" {
		return nil, domain.InvalidInput("blueprintId and orgId are required")
	}
	if version.ID == "" {
		id, err := newRowID()
		if err != nil {
			return nil, dbError(err)
		}
		version.ID = id
	}
	if version.Status == "" {
		version.Status = domain.BlueprintStatusCandidate
	}
	config, err := json.Marshal(version.Config)
	if err != nil {
		return nil, domain.InvalidInput("config must be serialisable")
	}
	var evidenceMetrics, diffSummary []byte
	if version.EvidenceMetrics != nil {
		if evidenceMetrics, err = json.Marshal(version.EvidenceMetrics); err != nil {
			return nil, domain.InvalidInput("evidenceMetrics must be serialisable")
		}
	}
	if version.DiffSummary != nil {
		if diffSummary, err = json.Marshal(version.DiffSummary); err != nil {
			return nil, domain.InvalidInput("diffSummary must be serialisable")
		}
	}
	now := nowUTC()
	version.CreatedAt = now

	err = s.withTx(ctx, func(tx *sql.Tx) error {
		var lockedID string
		if err := tx.QueryRowContext(ctx, "SELECT `id` FROM `ExplorationBlueprint` WHERE `id` = ? AND `orgId` = ? FOR UPDATE", version.BlueprintID, version.OrgID).Scan(&lockedID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("exploration blueprint")
			}
			return err
		}
		if version.Version <= 0 {
			var maxVersion sql.NullInt64
			if err := tx.QueryRowContext(ctx, "SELECT MAX(`version`) FROM `ExplorationBlueprintVersion` WHERE `blueprintId` = ?", version.BlueprintID).Scan(&maxVersion); err != nil {
				return err
			}
			version.Version = int(maxVersion.Int64) + 1
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO `ExplorationBlueprintVersion` ("+blueprintVersionColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			version.ID, version.BlueprintID, version.OrgID, version.Version, string(version.Status),
			nullString(version.SourceRunID), nullString(version.Rationale), nullableBytes(evidenceMetrics), config,
			nullableBytes(diffSummary), version.CreatedByID, nullString(version.ApprovedByID),
			nullTime(version.ApprovedAt), now)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return version, nil
}

// ListBlueprintVersions returns the versions of one blueprint for one org.
func (s *MySQLStore) ListBlueprintVersions(ctx context.Context, filter domain.BlueprintVersionFilter) ([]*domain.ExplorationBlueprintVersion, error) {
	where := []string{"`orgId` = ?"}
	args := []any{filter.OrgID}
	if filter.BlueprintID != "" {
		where = append(where, "`blueprintId` = ?")
		args = append(args, filter.BlueprintID)
	}
	if filter.Status != nil {
		where = append(where, "`status` = ?")
		args = append(args, string(*filter.Status))
	}
	query := "SELECT " + blueprintVersionColumns + " FROM `ExplorationBlueprintVersion` WHERE " + strings.Join(where, " AND ") +
		" ORDER BY `version` DESC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	out := []*domain.ExplorationBlueprintVersion{}
	for rows.Next() {
		version, err := scanBlueprintVersion(rows)
		if err != nil {
			return nil, dbError(err)
		}
		out = append(out, version)
	}
	if err := rows.Err(); err != nil {
		return nil, dbError(err)
	}
	return out, nil
}

// ApproveBlueprintVersion promotes a version to active in a single transaction:
// older active versions are archived, the target becomes active, and the blueprint
// pointer/config advance atomically.
func (s *MySQLStore) ApproveBlueprintVersion(ctx context.Context, orgID, blueprintID string, version int, approvedByID string) (*domain.ExplorationBlueprint, error) {
	now := nowUTC()
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if err := lockBlueprintTx(ctx, tx, orgID, blueprintID); err != nil {
			return err
		}
		var config []byte
		var status string
		if err := tx.QueryRowContext(ctx, "SELECT `config`, `status` FROM `ExplorationBlueprintVersion` WHERE `blueprintId` = ? AND `orgId` = ? AND `version` = ? FOR UPDATE", blueprintID, orgID, version).Scan(&config, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("exploration blueprint version")
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE `ExplorationBlueprintVersion` SET `status` = 'archived' WHERE `blueprintId` = ? AND `orgId` = ? AND `status` = 'active' AND `version` <> ?", blueprintID, orgID, version); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE `ExplorationBlueprintVersion` SET `status` = 'active', `approvedById` = ?, `approvedAt` = ? WHERE `blueprintId` = ? AND `orgId` = ? AND `version` = ?", approvedByID, now, blueprintID, orgID, version); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE `ExplorationBlueprint` SET `status` = 'active', `activeVersion` = ?, `config` = ?, `consecutiveFailures` = 0, `updatedById` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?", version, config, approvedByID, now, blueprintID, orgID)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return s.GetBlueprint(ctx, orgID, blueprintID)
}

// RollbackBlueprintVersion re-activates a previous version in a single transaction.
func (s *MySQLStore) RollbackBlueprintVersion(ctx context.Context, orgID, blueprintID string, targetVersion int, actorID string) (*domain.ExplorationBlueprint, error) {
	now := nowUTC()
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if err := lockBlueprintTx(ctx, tx, orgID, blueprintID); err != nil {
			return err
		}
		var config []byte
		if err := tx.QueryRowContext(ctx, "SELECT `config` FROM `ExplorationBlueprintVersion` WHERE `blueprintId` = ? AND `orgId` = ? AND `version` = ? FOR UPDATE", blueprintID, orgID, targetVersion).Scan(&config); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("exploration blueprint version")
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE `ExplorationBlueprintVersion` SET `status` = 'archived' WHERE `blueprintId` = ? AND `orgId` = ? AND `status` = 'active' AND `version` <> ?", blueprintID, orgID, targetVersion); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE `ExplorationBlueprintVersion` SET `status` = 'active' WHERE `blueprintId` = ? AND `orgId` = ? AND `version` = ?", blueprintID, orgID, targetVersion); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE `ExplorationBlueprint` SET `status` = 'active', `activeVersion` = ?, `config` = ?, `updatedById` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?", targetVersion, config, actorID, now, blueprintID, orgID)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return s.GetBlueprint(ctx, orgID, blueprintID)
}

// RecordBlueprintOutcome folds one run's health outcome into the blueprint's
// reliability score and drift state. Two consecutive failures mark the blueprint
// degraded so the next run falls back to auto-discovery.
func (s *MySQLStore) RecordBlueprintOutcome(ctx context.Context, orgID, blueprintID string, outcome domain.BlueprintOutcome) (*domain.ExplorationBlueprint, error) {
	now := nowUTC()
	var result sql.Result
	var err error
	if outcome.Success {
		result, err = s.db.ExecContext(ctx,
			"UPDATE `ExplorationBlueprint` SET `reliabilityScore` = LEAST(1, `reliabilityScore` + 0.05), `consecutiveFailures` = 0, `lastVerifiedAt` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?",
			outcome.VerifiedAt.UTC(), now, blueprintID, orgID)
	} else {
		result, err = s.db.ExecContext(ctx,
			"UPDATE `ExplorationBlueprint` SET `reliabilityScore` = GREATEST(0, `reliabilityScore` - 0.1), `status` = IF(`consecutiveFailures` + 1 >= 2, 'degraded', `status`), `consecutiveFailures` = `consecutiveFailures` + 1, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?",
			now, blueprintID, orgID)
	}
	if err != nil {
		return nil, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, dbError(err)
	}
	if affected == 0 {
		return nil, domain.NotFoundError("exploration blueprint")
	}
	return s.GetBlueprint(ctx, orgID, blueprintID)
}

// lockBlueprintTx reserves the blueprint row for the rest of the transaction and
// verifies tenant ownership before any version mutation.
func lockBlueprintTx(ctx context.Context, tx *sql.Tx, orgID, blueprintID string) error {
	var lockedID string
	if err := tx.QueryRowContext(ctx, "SELECT `id` FROM `ExplorationBlueprint` WHERE `id` = ? AND `orgId` = ? FOR UPDATE", blueprintID, orgID).Scan(&lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFoundError("exploration blueprint")
		}
		return err
	}
	return nil
}

// nullableBytes returns nil for an empty JSON payload so optional JSON columns
// persist as SQL NULL rather than the literal "null".
func nullableBytes(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}
