package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

const missionColumns = "`id`, `orgId`, `name`, `description`, `goalPrompt`, `seedUrls`, `topicKeywords`, `blueprintId`, `newsSourceId`, `guardrails`, `deliveryPolicy`, `isActive`, `createdById`, `updatedById`, `createdAt`, `updatedAt`"

func scanMission(row rowScanner) (*domain.ExplorationMission, error) {
	var (
		id, orgID, name, goalPrompt, createdByID            string
		description, blueprintID, newsSourceID, updatedByID sql.NullString
		seedURLs, topicKeywords, guardrails, deliveryPolicy []byte
		isActive                                            int
		createdAt, updatedAt                                sql.NullTime
	)
	err := row.Scan(
		&id, &orgID, &name, &description, &goalPrompt, &seedURLs, &topicKeywords,
		&blueprintID, &newsSourceID, &guardrails, &deliveryPolicy, &isActive,
		&createdByID, &updatedByID, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFoundError("exploration mission")
	}
	if err != nil {
		return nil, err
	}
	mission := &domain.ExplorationMission{
		ID:           id,
		OrgID:        orgID,
		Name:         name,
		Description:  stringPtr(description),
		GoalPrompt:   goalPrompt,
		BlueprintID:  stringPtr(blueprintID),
		NewsSourceID: stringPtr(newsSourceID),
		IsActive:     isActive != 0,
		CreatedByID:  createdByID,
		UpdatedByID:  stringPtr(updatedByID),
	}
	if mission.SeedURLs, err = decodeStringSlice(seedURLs); err != nil {
		return nil, err
	}
	if mission.TopicKeywords, err = decodeStringSlice(topicKeywords); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(guardrails, &mission.Guardrails); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(deliveryPolicy, &mission.DeliveryPolicy); err != nil {
		return nil, err
	}
	if createdAt.Valid {
		mission.CreatedAt = createdAt.Time.UTC()
	}
	if updatedAt.Valid {
		mission.UpdatedAt = updatedAt.Time.UTC()
	}
	return mission, nil
}

// CreateMission inserts a mission for its org and returns the stored row.
func (s *MySQLStore) CreateMission(ctx context.Context, mission *domain.ExplorationMission) (*domain.ExplorationMission, error) {
	if mission == nil {
		return nil, domain.InvalidInput("mission is required")
	}
	if strings.TrimSpace(mission.OrgID) == "" {
		return nil, domain.InvalidInput("orgId is required")
	}
	if mission.ID == "" {
		id, err := newRowID()
		if err != nil {
			return nil, dbError(err)
		}
		mission.ID = id
	}
	now := nowUTC()
	mission.CreatedAt = now
	mission.UpdatedAt = now

	seedURLs, err := json.Marshal(mission.SeedURLs)
	if err != nil {
		return nil, domain.InvalidInput("seedUrls must be serialisable")
	}
	topicKeywords, err := json.Marshal(mission.TopicKeywords)
	if err != nil {
		return nil, domain.InvalidInput("topicKeywords must be serialisable")
	}
	guardrails, err := json.Marshal(mission.Guardrails)
	if err != nil {
		return nil, domain.InvalidInput("guardrails must be serialisable")
	}
	deliveryPolicy, err := json.Marshal(mission.DeliveryPolicy)
	if err != nil {
		return nil, domain.InvalidInput("deliveryPolicy must be serialisable")
	}

	_, err = s.db.ExecContext(ctx, "INSERT INTO `ExplorationMission` ("+missionColumns+
		") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		mission.ID, mission.OrgID, mission.Name, nullString(mission.Description), mission.GoalPrompt,
		seedURLs, topicKeywords, nullString(mission.BlueprintID), nullString(mission.NewsSourceID),
		guardrails, deliveryPolicy, boolArg(mission.IsActive), mission.CreatedByID,
		nullString(mission.UpdatedByID), now, now)
	if err != nil {
		return nil, dbError(err)
	}
	return mission, nil
}

// GetMission loads one mission by id, scoped to orgId.
func (s *MySQLStore) GetMission(ctx context.Context, orgID, id string) (*domain.ExplorationMission, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+missionColumns+" FROM `ExplorationMission` WHERE `id` = ? AND `orgId` = ? LIMIT 1", id, orgID)
	mission, err := scanMission(row)
	if err != nil {
		return nil, dbError(err)
	}
	return mission, nil
}

// ListMissions returns missions for one org, optionally filtered by search/isActive.
func (s *MySQLStore) ListMissions(ctx context.Context, filter domain.MissionFilter) ([]*domain.ExplorationMission, error) {
	where := []string{"`orgId` = ?"}
	args := []any{filter.OrgID}
	if term := strings.TrimSpace(filter.Search); term != "" {
		where = append(where, "(`name` LIKE ? OR `description` LIKE ?)")
		pattern := likePattern(term)
		args = append(args, pattern, pattern)
	}
	if filter.IsActive != nil {
		where = append(where, "`isActive` = ?")
		args = append(args, boolArg(*filter.IsActive))
	}
	query := "SELECT " + missionColumns + " FROM `ExplorationMission` WHERE " + strings.Join(where, " AND ") +
		" ORDER BY `updatedAt` DESC, `createdAt` DESC" + limitClause(filter.Limit, filter.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	out := []*domain.ExplorationMission{}
	for rows.Next() {
		mission, err := scanMission(rows)
		if err != nil {
			return nil, dbError(err)
		}
		out = append(out, mission)
	}
	if err := rows.Err(); err != nil {
		return nil, dbError(err)
	}
	return out, nil
}

// UpdateMission edits a mission's mutable fields, scoped to its org.
func (s *MySQLStore) UpdateMission(ctx context.Context, mission *domain.ExplorationMission) (*domain.ExplorationMission, error) {
	if mission == nil || mission.ID == "" {
		return nil, domain.InvalidInput("mission id is required")
	}
	now := nowUTC()
	seedURLs, err := json.Marshal(mission.SeedURLs)
	if err != nil {
		return nil, domain.InvalidInput("seedUrls must be serialisable")
	}
	topicKeywords, err := json.Marshal(mission.TopicKeywords)
	if err != nil {
		return nil, domain.InvalidInput("topicKeywords must be serialisable")
	}
	guardrails, err := json.Marshal(mission.Guardrails)
	if err != nil {
		return nil, domain.InvalidInput("guardrails must be serialisable")
	}
	deliveryPolicy, err := json.Marshal(mission.DeliveryPolicy)
	if err != nil {
		return nil, domain.InvalidInput("deliveryPolicy must be serialisable")
	}
	result, err := s.db.ExecContext(ctx,
		"UPDATE `ExplorationMission` SET `name` = ?, `description` = ?, `goalPrompt` = ?, `seedUrls` = ?, `topicKeywords` = ?, `blueprintId` = ?, `newsSourceId` = ?, `guardrails` = ?, `deliveryPolicy` = ?, `isActive` = ?, `updatedById` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?",
		mission.Name, nullString(mission.Description), mission.GoalPrompt, seedURLs, topicKeywords,
		nullString(mission.BlueprintID), nullString(mission.NewsSourceID), guardrails, deliveryPolicy,
		boolArg(mission.IsActive), nullString(mission.UpdatedByID), now, mission.ID, mission.OrgID)
	if err != nil {
		return nil, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, dbError(err)
	}
	if affected == 0 {
		return nil, domain.NotFoundError("exploration mission")
	}
	mission.UpdatedAt = now
	return mission, nil
}

// DeleteMission removes a mission, scoped to its org.
func (s *MySQLStore) DeleteMission(ctx context.Context, orgID, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM `ExplorationMission` WHERE `id` = ? AND `orgId` = ?", id, orgID)
	if err != nil {
		return dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return dbError(err)
	}
	if affected == 0 {
		return domain.NotFoundError("exploration mission")
	}
	return nil
}
