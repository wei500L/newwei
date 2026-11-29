// Package store is the atomic, tenant-isolated MySQL persistence layer for the
// Exploration Engine V2. It implements domain.Store against the six
// Exploration* tables and guarantees that every read/write is scoped by orgId.
//
// Keys design choices live here rather than in callers:
//   - run counters are incremented with a single UPDATE so concurrent workers
//     never lose a delta (no full-run rescan like the legacy refreshRunStatus);
//   - budget consumption locks the run row (SELECT ... FOR UPDATE) before it
//     debits usage, so two workers cannot both slip past the same guardrail;
//   - appendStep reserves the next sequence inside a transaction, replacing the
//     racy SELECT COUNT(*) sequence allocation of the legacy AppendEvent.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// MySQLStore is a domain.Store backed by a *sql.DB connection pool.
type MySQLStore struct {
	db *sql.DB
}

// Compile-time guarantee that MySQLStore satisfies the full domain.Store contract.
var _ domain.Store = (*MySQLStore)(nil)

// NewMySQLStore builds a store around an existing pool. The pool is owned by the
// caller's wiring; Close only closes what this store was handed.
func NewMySQLStore(db *sql.DB) *MySQLStore {
	return &MySQLStore{db: db}
}

// Close releases the underlying connection pool.
func (s *MySQLStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// dbtx is satisfied by both *sql.DB and *sql.Tx so read helpers can run inside or
// outside a transaction without duplication.
type dbtx interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// rowScanner is satisfied by *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// withTx runs fn in a transaction, rolling back on error and committing on success.
func (s *MySQLStore) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if s == nil || s.db == nil {
		return domain.ServiceUnavailable("exploration store: database is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return dbError(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return dbError(err)
	}
	return nil
}

// dbError wraps a raw driver error as a 503 DomainError while preserving the cause.
func dbError(err error) error {
	if err == nil {
		return nil
	}
	var de *domain.DomainError
	if errors.As(err, &de) {
		return err
	}
	return &domain.DomainError{Status: 503, Code: "unavailable", Message: err.Error(), Err: err}
}

// newRowID builds a Prisma-compatible cuid-shaped id ('c' + 24 hex chars).
func newRowID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "c" + hex.EncodeToString(buf[:]), nil
}

// nowUTC returns the millisecond-UTC timestamp written into DATETIME(3) columns.
func nowUTC() time.Time {
	return time.Now().UTC().Truncate(time.Millisecond)
}

// likePattern wraps a search term into a SQL LIKE contains pattern. Callers pass
// the term already trimmed; empty terms are filtered out before this is called.
func likePattern(term string) string { return "%" + term + "%" }

// limitClause builds a trailing LIMIT/OFFSET fragment for paginated listings. A
// non-positive limit means "no cap"; a non-positive offset is omitted.
func limitClause(limit, offset int) string {
	if limit <= 0 {
		if offset <= 0 {
			return ""
		}
		return fmt.Sprintf(" LIMIT 18446744073709551615 OFFSET %d", offset)
	}
	if offset <= 0 {
		return fmt.Sprintf(" LIMIT %d", limit)
	}
	return fmt.Sprintf(" LIMIT %d OFFSET %d", limit, offset)
}

// countClause builds the matching COUNT(*) statement for a listing base query.
func countClause(table, where string) string {
	return "SELECT COUNT(*) FROM `" + table + "` WHERE " + where
}

// ---- driver-argument helpers (protocol boundary only) -----------------------

func boolArg(value bool) int {
	if value {
		return 1
	}
	return 0
}

func nullString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}

// ---- nullable scan helpers --------------------------------------------------

func stringPtr(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	out := value.String
	return &out
}

func intPtr(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	out := int(value.Int64)
	return &out
}

func floatPtr(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	out := value.Float64
	return &out
}

func timePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	out := value.Time.UTC()
	return &out
}

// ---- typed JSON decode helpers (each maps one JSON column to a named type) ---

func decodeStringSlice(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode string slice: %w", err)
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func decodeBlueprintConfig(raw []byte) (domain.BlueprintConfig, error) {
	var out domain.BlueprintConfig
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("decode blueprint config: %w", err)
	}
	return out, nil
}

func decodeEvidenceMetrics(raw []byte) (*domain.EvidenceMetrics, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out domain.EvidenceMetrics
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode evidence metrics: %w", err)
	}
	return &out, nil
}

func decodeDiffSummary(raw []byte) (*domain.BlueprintDiffSummary, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out domain.BlueprintDiffSummary
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode diff summary: %w", err)
	}
	return &out, nil
}

func decodeBudgetUsage(raw []byte) (domain.BudgetUsage, error) {
	var out domain.BudgetUsage
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("decode budget usage: %w", err)
	}
	return out, nil
}

func decodeRunCounters(raw []byte) (domain.RunCounters, error) {
	var out domain.RunCounters
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("decode counters: %w", err)
	}
	return out, nil
}

func decodeStepDecision(raw []byte) (*domain.StepDecisionPayload, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out domain.StepDecisionPayload
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode step decision: %w", err)
	}
	return &out, nil
}

func decodeStepMetrics(raw []byte) (*domain.StepMetrics, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out domain.StepMetrics
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode step metrics: %w", err)
	}
	return &out, nil
}
