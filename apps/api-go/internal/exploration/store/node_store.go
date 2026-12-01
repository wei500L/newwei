package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

const nodeColumns = "`id`, `runId`, `orgId`, `parentNodeId`, `url`, `canonicalUrl`, `urlFingerprint`, `kind`, `status`, `depth`, `clusterKey`, `title`, `priorityScore`, `freshnessScore`, `qualityScore`, `decisionAction`, `decisionSource`, `decisionReason`, `decisionConfidence`, `crawlResultId`, `deliveredItemId`, `httpStatus`, `contentSnippet`, `lastError`, `discoveredAt`, `fetchedAt`, `createdAt`, `updatedAt`"

func decisionActionPtr(value sql.NullString) *domain.DecisionAction {
	if !value.Valid {
		return nil
	}
	out := domain.DecisionAction(value.String)
	return &out
}

func decisionSourcePtr(value sql.NullString) *domain.DecisionSource {
	if !value.Valid {
		return nil
	}
	out := domain.DecisionSource(value.String)
	return &out
}

func decisionActionArg(value *domain.DecisionAction) any {
	if value == nil {
		return nil
	}
	return string(*value)
}

func decisionSourceArg(value *domain.DecisionSource) any {
	if value == nil {
		return nil
	}
	return string(*value)
}

func scanNode(row rowScanner) (*domain.ExplorationNode, error) {
	var (
		id, runID, orgID, url, urlFingerprint, kind, status string
		parentNodeID, canonicalURL, clusterKey, title       sql.NullString
		decisionAction, decisionSource, decisionReason      sql.NullString
		crawlResultID, deliveredItemID, contentSnippet      sql.NullString
		lastError                                           sql.NullString
		depth                                               int
		priorityScore, freshnessScore                       float64
		qualityScore, decisionConfidence                    sql.NullFloat64
		httpStatus                                          sql.NullInt64
		discoveredAt, fetchedAt, createdAt, updatedAt       sql.NullTime
	)
	err := row.Scan(
		&id, &runID, &orgID, &parentNodeID, &url, &canonicalURL, &urlFingerprint, &kind, &status, &depth,
		&clusterKey, &title, &priorityScore, &freshnessScore, &qualityScore, &decisionAction,
		&decisionSource, &decisionReason, &decisionConfidence, &crawlResultID, &deliveredItemID,
		&httpStatus, &contentSnippet, &lastError, &discoveredAt, &fetchedAt, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NotFoundError("exploration node")
	}
	if err != nil {
		return nil, err
	}
	node := &domain.ExplorationNode{
		ID:                 id,
		RunID:              runID,
		OrgID:              orgID,
		ParentNodeID:       stringPtr(parentNodeID),
		URL:                url,
		CanonicalURL:       stringPtr(canonicalURL),
		URLFingerprint:     urlFingerprint,
		Kind:               domain.NodeKind(kind),
		Status:             domain.NodeStatus(status),
		Depth:              depth,
		ClusterKey:         stringPtr(clusterKey),
		Title:              stringPtr(title),
		PriorityScore:      priorityScore,
		FreshnessScore:     freshnessScore,
		QualityScore:       floatPtr(qualityScore),
		DecisionAction:     decisionActionPtr(decisionAction),
		DecisionSource:     decisionSourcePtr(decisionSource),
		DecisionReason:     stringPtr(decisionReason),
		DecisionConfidence: floatPtr(decisionConfidence),
		CrawlResultID:      stringPtr(crawlResultID),
		DeliveredItemID:    stringPtr(deliveredItemID),
		HTTPStatus:         intPtr(httpStatus),
		ContentSnippet:     stringPtr(contentSnippet),
		LastError:          stringPtr(lastError),
	}
	if discoveredAt.Valid {
		node.DiscoveredAt = discoveredAt.Time.UTC()
	}
	if fetchedAt.Valid {
		node.FetchedAt = timePtr(fetchedAt)
	}
	if createdAt.Valid {
		node.CreatedAt = createdAt.Time.UTC()
	}
	if updatedAt.Valid {
		node.UpdatedAt = updatedAt.Time.UTC()
	}
	return node, nil
}

// UpsertNodes batch-inserts nodes idempotently on UNIQUE(runId, urlFingerprint).
// An existing row that is still queued has its volatile scoring columns refreshed
// from the new discovery; once a node has moved on (fetching/completed/failed) its
// learning attributes are left untouched so a late re-crawl cannot regress them.
func (s *MySQLStore) UpsertNodes(ctx context.Context, orgID string, nodes []*domain.ExplorationNode) error {
	if len(nodes) == 0 {
		return nil
	}
	if strings.TrimSpace(orgID) == "" {
		return domain.InvalidInput("orgId is required")
	}
	now := nowUTC()
	tuple := placeholders(28)
	values := make([]string, 0, len(nodes))
	args := make([]any, 0, len(nodes)*28)
	for _, node := range nodes {
		if node == nil {
			continue
		}
		if node.ID == "" {
			id, err := newRowID()
			if err != nil {
				return dbError(err)
			}
			node.ID = id
		}
		if node.RunID == "" || node.URLFingerprint == "" {
			return domain.InvalidInput("node runId and urlFingerprint are required")
		}
		node.OrgID = orgID
		if node.Status == "" {
			node.Status = domain.NodeStatusQueued
		}
		if node.Kind == "" {
			node.Kind = domain.NodeKindUnknown
		}
		if node.DiscoveredAt.IsZero() {
			node.DiscoveredAt = now
		}
		node.CreatedAt = now
		node.UpdatedAt = now
		values = append(values, tuple)
		args = append(args,
			node.ID, node.RunID, node.OrgID, nullString(node.ParentNodeID), node.URL, nullString(node.CanonicalURL),
			node.URLFingerprint, string(node.Kind), string(node.Status), node.Depth, nullString(node.ClusterKey),
			nullString(node.Title), node.PriorityScore, node.FreshnessScore, nullFloat(node.QualityScore),
			decisionActionArg(node.DecisionAction), decisionSourceArg(node.DecisionSource), nullString(node.DecisionReason),
			nullFloat(node.DecisionConfidence), nullString(node.CrawlResultID), nullString(node.DeliveredItemID),
			nullInt(node.HTTPStatus), nullString(node.ContentSnippet), nullString(node.LastError),
			now, nullTime(node.FetchedAt), now, now,
		)
	}
	if len(values) == 0 {
		return nil
	}
	query := "INSERT INTO `ExplorationNode` (" + nodeColumns + ") VALUES " + strings.Join(values, ",") +
		" ON DUPLICATE KEY UPDATE `kind` = IF(`status` = 'queued', VALUES(`kind`), `kind`), `title` = IF(`status` = 'queued', VALUES(`title`), `title`), `priorityScore` = IF(`status` = 'queued', VALUES(`priorityScore`), `priorityScore`), `freshnessScore` = IF(`status` = 'queued', VALUES(`freshnessScore`), `freshnessScore`), `updatedAt` = IF(`status` = 'queued', VALUES(`updatedAt`), `updatedAt`)"
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return dbError(err)
	}
	return nil
}

// ClaimQueuedNodes atomically claims up to limit highest-priority queued nodes for
// a run and flips them to fetching. SKIP LOCKED keeps concurrent workers disjoint.
func (s *MySQLStore) ClaimQueuedNodes(ctx context.Context, orgID, runID string, limit int) ([]*domain.ExplorationNode, error) {
	if limit <= 0 {
		return []*domain.ExplorationNode{}, nil
	}
	claimed := []*domain.ExplorationNode{}
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT "+nodeColumns+" FROM `ExplorationNode` WHERE `runId` = ? AND `orgId` = ? AND `status` = 'queued' ORDER BY `priorityScore` DESC, `freshnessScore` DESC LIMIT ? FOR UPDATE SKIP LOCKED",
			runID, orgID, limit)
		if err != nil {
			return err
		}
		ids := make([]string, 0, limit)
		for rows.Next() {
			node, err := scanNode(rows)
			if err != nil {
				rows.Close()
				return err
			}
			claimed = append(claimed, node)
			ids = append(ids, node.ID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		// Close the cursor before issuing the follow-up UPDATE on the same
		// connection, otherwise MySQL refuses a second command mid-result-set.
		if err := rows.Close(); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		now := nowUTC()
		placeholdersCSV := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		updateArgs := make([]any, 0, len(ids)+3)
		updateArgs = append(updateArgs, string(domain.NodeStatusFetching), now, orgID)
		for _, id := range ids {
			updateArgs = append(updateArgs, id)
		}
		query := "UPDATE `ExplorationNode` SET `status` = ?, `updatedAt` = ? WHERE `orgId` = ? AND `id` IN (" + placeholdersCSV + ")"
		if _, err := tx.ExecContext(ctx, query, updateArgs...); err != nil {
			return err
		}
		for _, node := range claimed {
			node.Status = domain.NodeStatusFetching
			node.UpdatedAt = now
		}
		return nil
	})
	if err != nil {
		return nil, dbError(err)
	}
	return claimed, nil
}

// UpdateNodeOutcome writes the fetch/decision result of one node, scoped to its org.
func (s *MySQLStore) UpdateNodeOutcome(ctx context.Context, node *domain.ExplorationNode) (*domain.ExplorationNode, error) {
	if node == nil || node.ID == "" {
		return nil, domain.InvalidInput("node id is required")
	}
	now := nowUTC()
	result, err := s.db.ExecContext(ctx,
		"UPDATE `ExplorationNode` SET `status` = ?, `title` = ?, `qualityScore` = ?, `decisionAction` = ?, `decisionSource` = ?, `decisionReason` = ?, `decisionConfidence` = ?, `crawlResultId` = ?, `deliveredItemId` = ?, `httpStatus` = ?, `contentSnippet` = ?, `lastError` = ?, `fetchedAt` = ?, `updatedAt` = ? WHERE `id` = ? AND `orgId` = ?",
		string(node.Status), nullString(node.Title), nullFloat(node.QualityScore),
		decisionActionArg(node.DecisionAction), decisionSourceArg(node.DecisionSource), nullString(node.DecisionReason),
		nullFloat(node.DecisionConfidence), nullString(node.CrawlResultID), nullString(node.DeliveredItemID),
		nullInt(node.HTTPStatus), nullString(node.ContentSnippet), nullString(node.LastError),
		nullTime(node.FetchedAt), now, node.ID, node.OrgID)
	if err != nil {
		return nil, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, dbError(err)
	}
	if affected == 0 {
		return nil, domain.NotFoundError("exploration node")
	}
	node.UpdatedAt = now
	return s.GetNode(ctx, node.OrgID, node.ID)
}

// GetNode reloads one node by id, scoped to orgId. It is part of domain.Store so
// the delivery bridge can fetch a node for a manual re-delivery.
func (s *MySQLStore) GetNode(ctx context.Context, orgID, id string) (*domain.ExplorationNode, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+nodeColumns+" FROM `ExplorationNode` WHERE `id` = ? AND `orgId` = ? LIMIT 1", id, orgID)
	node, err := scanNode(row)
	if err != nil {
		return nil, dbError(err)
	}
	return node, nil
}

// ListNodes returns a page of nodes and the matching total for a run.
func (s *MySQLStore) ListNodes(ctx context.Context, filter domain.NodeFilter) ([]*domain.ExplorationNode, int, error) {
	where := []string{"`orgId` = ?", "`runId` = ?"}
	args := []any{filter.OrgID, filter.RunID}
	if filter.Status != nil {
		where = append(where, "`status` = ?")
		args = append(args, string(*filter.Status))
	}
	if filter.Kind != nil {
		where = append(where, "`kind` = ?")
		args = append(args, string(*filter.Kind))
	}
	if filter.ProblemsOnly {
		where = append(where, "`status` IN ('failed', 'skipped')")
	}
	if term := strings.TrimSpace(filter.Search); term != "" {
		where = append(where, "(`url` LIKE ? OR `title` LIKE ?)")
		pattern := likePattern(term)
		args = append(args, pattern, pattern)
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, countClause("ExplorationNode", clause), args...).Scan(&total); err != nil {
		return nil, 0, dbError(err)
	}
	query := "SELECT " + nodeColumns + " FROM `ExplorationNode` WHERE " + clause +
		" ORDER BY `priorityScore` DESC, `freshnessScore` DESC, `id` ASC" + limitClause(filter.Limit, filter.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, dbError(err)
	}
	defer rows.Close()
	out := []*domain.ExplorationNode{}
	for rows.Next() {
		node, err := scanNode(rows)
		if err != nil {
			return nil, 0, dbError(err)
		}
		out = append(out, node)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, dbError(err)
	}
	return out, total, nil
}

// RequeueFailedNodes resets failed nodes back to queued for a retry pass and
// returns how many were requeued.
func (s *MySQLStore) RequeueFailedNodes(ctx context.Context, orgID, runID string) (int, error) {
	result, err := s.db.ExecContext(ctx,
		"UPDATE `ExplorationNode` SET `status` = 'queued', `lastError` = NULL, `updatedAt` = ? WHERE `orgId` = ? AND `runId` = ? AND `status` = 'failed'",
		nowUTC(), orgID, runID)
	if err != nil {
		return 0, dbError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, dbError(err)
	}
	return int(affected), nil
}

// placeholders builds a "(?,?,...)" tuple of n bind markers.
func placeholders(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "?"
	}
	return "(" + strings.Join(parts, ",") + ")"
}
