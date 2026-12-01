package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// fakeState is a tiny in-memory database/sql driver. It opens no socket and
// registers no global name: the *sql.DB comes from sql.OpenDB. Each test installs
// exec/query handlers to script results and records the SQL that ran.
type fakeState struct {
	mu sync.Mutex

	execHandler  func(query string, args []driver.NamedValue) (driver.Result, error)
	queryHandler func(query string, args []driver.NamedValue) (driver.Rows, error)

	execQueries []string
	execArgs    [][]driver.NamedValue
	queryCount  int
	commits     int
	rollbacks   int
}

func (s *fakeState) recordExec(query string, args []driver.NamedValue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execQueries = append(s.execQueries, query)
	copied := make([]driver.NamedValue, len(args))
	copy(copied, args)
	s.execArgs = append(s.execArgs, copied)
}

func (s *fakeState) executedStatements() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.execQueries))
	copy(out, s.execQueries)
	return out
}

func (s *fakeState) txCounts() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commits, s.rollbacks
}

func newFakeDB(state *fakeState) *sql.DB { return sql.OpenDB(fakeConnector{state: state}) }

type fakeConnector struct{ state *fakeState }

func (c fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeConn{state: c.state}, nil
}

func (c fakeConnector) Driver() driver.Driver { return fakeDriver{} }

type fakeDriver struct{}

func (fakeDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("fakeDriver: Open is not supported; use the connector")
}

type fakeConn struct{ state *fakeState }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("fakeConn: Prepare is not supported")
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) Begin() (driver.Tx, error) { return &fakeTx{state: c.state}, nil }

func (c *fakeConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return &fakeTx{state: c.state}, nil
}

func (c *fakeConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.recordExec(query, args)
	c.state.mu.Lock()
	handler := c.state.execHandler
	c.state.mu.Unlock()
	if handler != nil {
		return handler(query, args)
	}
	return fakeResult{rows: 1}, nil
}

func (c *fakeConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	c.state.queryCount++
	handler := c.state.queryHandler
	c.state.mu.Unlock()
	if handler != nil {
		return handler(query, args)
	}
	return &fakeRows{columns: []string{"value"}}, nil
}

type fakeTx struct{ state *fakeState }

func (t *fakeTx) Commit() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.commits++
	return nil
}

func (t *fakeTx) Rollback() error {
	t.state.mu.Lock()
	defer t.state.mu.Unlock()
	t.state.rollbacks++
	return nil
}

type fakeResult struct {
	rows int64
	err  error
}

func (r fakeResult) LastInsertId() (int64, error) { return 0, nil }

func (r fakeResult) RowsAffected() (int64, error) {
	if r.err != nil {
		return 0, r.err
	}
	return r.rows, nil
}

type fakeRows struct {
	columns []string
	rows    [][]driver.Value
	index   int
}

func (r *fakeRows) Columns() []string { return r.columns }

func (r *fakeRows) Close() error { return nil }

func (r *fakeRows) Next(dest []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.index])
	r.index++
	return nil
}

func rowsWithValues(columns []string, values ...driver.Value) *fakeRows {
	return &fakeRows{columns: columns, rows: [][]driver.Value{values}}
}

func emptyRows(columns ...string) *fakeRows { return &fakeRows{columns: columns} }

// ---- row builders -----------------------------------------------------------

func timestamp() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }

func blueprintRowValues(id, orgID, matchHost string) []driver.Value {
	config, _ := json.Marshal(domain.DefaultBlueprintConfig(matchHost))
	return []driver.Value{
		id, orgID, "bp-" + id, nil, matchHost, "active", int64(2), config,
		float64(0.7), int64(0), nil, "user-1", nil, timestamp(), timestamp(),
	}
}

func runRowValues(id, orgID, status string) []driver.Value {
	guardrails, _ := json.Marshal(domain.DefaultBudgetGuardrails())
	policy, _ := json.Marshal(domain.DefaultDeliveryPolicy())
	usage, _ := json.Marshal(domain.BudgetUsage{})
	counters, _ := json.Marshal(domain.RunCounters{})
	return []driver.Value{
		id, orgID, nil, nil, nil, "production", status, "goal", []byte("[]"), []byte("[]"),
		guardrails, policy, usage, counters,
		int64(0), int64(0), int64(0), int64(0), int64(0), int64(0),
		nil, nil, nil, nil, "user-1", timestamp(), timestamp(),
	}
}

// ---- tests ------------------------------------------------------------------

func TestGetMissionReturnsNotFoundAndScopesByOrg(t *testing.T) {
	state := &fakeState{}
	var capturedOrg string
	state.queryHandler = func(query string, args []driver.NamedValue) (driver.Rows, error) {
		for _, arg := range args {
			if value, ok := arg.Value.(string); ok {
				capturedOrg = value
			}
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	_, err := store.GetMission(context.Background(), "org-a", "m1")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if capturedOrg != "org-a" {
		t.Fatalf("org filter not applied, captured %q", capturedOrg)
	}
}

func TestTransitionRunStatusDetectsConflict(t *testing.T) {
	state := &fakeState{}
	state.execHandler = func(string, []driver.NamedValue) (driver.Result, error) {
		return fakeResult{rows: 0}, nil
	}
	state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
		if strings.Contains(query, "SELECT 1 FROM `ExplorationRun`") {
			return rowsWithValues([]string{"1"}, int64(1)), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	_, err := store.TransitionRunStatus(context.Background(), "org-a", "r1", domain.RunStatusExploring, domain.RunStatusReflecting, nil)
	if !errors.Is(err, domain.ErrStateConflict) {
		t.Fatalf("expected ErrStateConflict, got %v", err)
	}
	statements := state.executedStatements()
	if len(statements) != 1 || !strings.Contains(statements[0], "`orgId` = ?") || !strings.Contains(statements[0], "`status` = ?") {
		t.Fatalf("CAS update not org-scoped: %v", statements)
	}
}

func TestTransitionRunStatusMissingIsNotFound(t *testing.T) {
	state := &fakeState{}
	state.execHandler = func(string, []driver.NamedValue) (driver.Result, error) {
		return fakeResult{rows: 0}, nil
	}
	state.queryHandler = func(string, []driver.NamedValue) (driver.Rows, error) {
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	_, err := store.TransitionRunStatus(context.Background(), "org-a", "missing", domain.RunStatusExploring, domain.RunStatusCompleted, nil)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestConsumeBudgetRejectsOverBudgetWithoutUpdate(t *testing.T) {
	state := &fakeState{}
	guardrails, _ := json.Marshal(domain.BudgetGuardrails{MaxPages: 10, MaxLLMCalls: 5, MaxTokens: 1000, TimeBudgetSeconds: 60})
	usage, _ := json.Marshal(domain.BudgetUsage{PagesFetched: 9})
	state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
		if strings.Contains(query, "FOR UPDATE") {
			return rowsWithValues([]string{"guardrails", "budgetUsage", "status"}, guardrails, usage, "exploring"), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	_, err := store.ConsumeBudget(context.Background(), "org-a", "r1", domain.BudgetCost{Pages: 5})
	if !errors.Is(err, domain.ErrBudgetExhausted) {
		t.Fatalf("expected ErrBudgetExhausted, got %v", err)
	}
	if len(state.executedStatements()) != 0 {
		t.Fatalf("budget rejection must not write: %v", state.executedStatements())
	}
	commits, rollbacks := state.txCounts()
	if commits != 0 || rollbacks != 1 {
		t.Fatalf("expected rollback, commits=%d rollbacks=%d", commits, rollbacks)
	}
}

func TestConsumeBudgetWithinLimitCommits(t *testing.T) {
	state := &fakeState{}
	guardrails, _ := json.Marshal(domain.BudgetGuardrails{MaxPages: 10, MaxLLMCalls: 5, MaxTokens: 1000, TimeBudgetSeconds: 60})
	usage, _ := json.Marshal(domain.BudgetUsage{PagesFetched: 2})
	state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
		if strings.Contains(query, "FOR UPDATE") && strings.Contains(query, "guardrails") {
			return rowsWithValues([]string{"guardrails", "budgetUsage", "status"}, guardrails, usage, "exploring"), nil
		}
		if strings.Contains(query, "`goalPrompt`") {
			return rowsWithValues(strings.Split(mustColumns(runColumns), ", "), runRowValues("r1", "org-a", "exploring")...), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	run, err := store.ConsumeBudget(context.Background(), "org-a", "r1", domain.BudgetCost{Pages: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if run == nil || run.ID != "r1" {
		t.Fatalf("run not returned: %+v", run)
	}
	commits, _ := state.txCounts()
	if commits != 1 {
		t.Fatalf("expected commit, got %d", commits)
	}
	if len(state.executedStatements()) != 1 || !strings.Contains(state.executedStatements()[0], "`budgetUsage` = ?") {
		t.Fatalf("expected budgetUsage update, got %v", state.executedStatements())
	}
}

func TestApproveBlueprintVersionRunsInOneTransaction(t *testing.T) {
	state := &fakeState{}
	config, _ := json.Marshal(domain.DefaultBlueprintConfig("news.example.com"))
	state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
		switch {
		case strings.Contains(query, "FROM `ExplorationBlueprintVersion`") && strings.Contains(query, "FOR UPDATE"):
			return rowsWithValues([]string{"config", "status"}, config, "candidate"), nil
		case strings.Contains(query, "FROM `ExplorationBlueprint`") && strings.Contains(query, "FOR UPDATE"):
			return rowsWithValues([]string{"id"}, "bp1"), nil
		case strings.Contains(query, "`matchHost`"):
			return rowsWithValues(strings.Split(mustColumns(blueprintColumns), ", "), blueprintRowValues("bp1", "org-a", "news.example.com")...), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	blueprint, err := store.ApproveBlueprintVersion(context.Background(), "org-a", "bp1", 2, "admin")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if blueprint == nil || blueprint.ID != "bp1" {
		t.Fatalf("blueprint not returned: %+v", blueprint)
	}
	commits, rollbacks := state.txCounts()
	if commits != 1 || rollbacks != 0 {
		t.Fatalf("expected single commit, commits=%d rollbacks=%d", commits, rollbacks)
	}
	statements := state.executedStatements()
	if len(statements) != 3 {
		t.Fatalf("expected 3 statements, got %v", statements)
	}
	if !strings.Contains(statements[2], "`activeVersion` = ?") {
		t.Fatalf("blueprint pointer update missing: %s", statements[2])
	}
}

func TestRollbackBlueprintVersionRunsInOneTransaction(t *testing.T) {
	state := &fakeState{}
	config, _ := json.Marshal(domain.DefaultBlueprintConfig("news.example.com"))
	state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
		switch {
		case strings.Contains(query, "FROM `ExplorationBlueprintVersion`") && strings.Contains(query, "FOR UPDATE"):
			return rowsWithValues([]string{"config"}, config), nil
		case strings.Contains(query, "FROM `ExplorationBlueprint`") && strings.Contains(query, "FOR UPDATE"):
			return rowsWithValues([]string{"id"}, "bp1"), nil
		case strings.Contains(query, "`matchHost`"):
			return rowsWithValues(strings.Split(mustColumns(blueprintColumns), ", "), blueprintRowValues("bp1", "org-a", "news.example.com")...), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	if _, err := store.RollbackBlueprintVersion(context.Background(), "org-a", "bp1", 1, "admin"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	commits, rollbacks := state.txCounts()
	if commits != 1 || rollbacks != 0 {
		t.Fatalf("expected single commit, commits=%d rollbacks=%d", commits, rollbacks)
	}
}

func TestAppendStepAllocatesNextSequence(t *testing.T) {
	state := &fakeState{}
	state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
		switch {
		case strings.Contains(query, "FROM `ExplorationRun`") && strings.Contains(query, "FOR UPDATE"):
			return rowsWithValues([]string{"id"}, "r1"), nil
		case strings.Contains(query, "COALESCE(MAX(`sequence`)"):
			// The SQL already applies + 1, so the driver returns 6 for a max of 5.
			return rowsWithValues([]string{"seq"}, int64(6)), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	step, err := store.AppendStep(context.Background(), &domain.ExplorationStep{
		RunID:   "r1",
		OrgID:   "org-a",
		Phase:   domain.StepPhaseObserve,
		Title:   "observe",
		Summary: "seed discovery",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if step.Sequence != 6 {
		t.Fatalf("sequence = %d, want 6", step.Sequence)
	}
	commits, _ := state.txCounts()
	if commits != 1 {
		t.Fatalf("expected commit, got %d", commits)
	}
}

func TestUpsertNodesUsesOrgScopeAndDuplicateKey(t *testing.T) {
	state := &fakeState{}
	store := NewMySQLStore(newFakeDB(state))
	err := store.UpsertNodes(context.Background(), "org-a", []*domain.ExplorationNode{
		{RunID: "r1", URL: "https://a.example/1", URLFingerprint: "fp1", Kind: domain.NodeKindArticle, PriorityScore: 0.9},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	statements := state.executedStatements()
	if len(statements) != 1 || !strings.Contains(statements[0], "ON DUPLICATE KEY UPDATE") {
		t.Fatalf("upsert must be idempotent: %v", statements)
	}
	// Volatile learning attributes may only be refreshed while the existing row is
	// still queued; a completed/failed node must keep its learned values.
	if !strings.Contains(statements[0], "IF(`status` = 'queued'") {
		t.Fatalf("upsert must guard updates on queued status: %s", statements[0])
	}
	args := state.execArgs[0]
	foundOrg := false
	for _, arg := range args {
		if value, ok := arg.Value.(string); ok && value == "org-a" {
			foundOrg = true
		}
	}
	if !foundOrg {
		t.Fatal("upsert did not bind orgId")
	}
}

func TestRequeueFailedNodesReturnsCount(t *testing.T) {
	state := &fakeState{}
	state.execHandler = func(string, []driver.NamedValue) (driver.Result, error) {
		return fakeResult{rows: 3}, nil
	}
	store := NewMySQLStore(newFakeDB(state))
	count, err := store.RequeueFailedNodes(context.Background(), "org-a", "r1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 3 {
		t.Fatalf("count = %d, want 3", count)
	}
	if statement := state.executedStatements()[0]; !strings.Contains(statement, "`orgId` = ?") || !strings.Contains(statement, "`runId` = ?") {
		t.Fatalf("requeue not tenant scoped: %s", statement)
	}
}

// mustColumns strips backticks so a column constant can be used as fake columns.
func mustColumns(constant string) string {
	return strings.ReplaceAll(constant, "`", "")
}

func TestMatchBlueprintForHostWildcardFallback(t *testing.T) {
	state := &fakeState{}
	var hosts []string
	state.queryHandler = func(_ string, args []driver.NamedValue) (driver.Rows, error) {
		host := ""
		if len(args) >= 2 {
			if value, ok := args[1].Value.(string); ok {
				host = value
			}
		}
		hosts = append(hosts, host)
		if host == "*.example.com" {
			return rowsWithValues(strings.Split(mustColumns(blueprintColumns), ", "), blueprintRowValues("bp1", "org-a", "*.example.com")...), nil
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	blueprint, err := store.MatchBlueprintForHost(context.Background(), "org-a", "news.example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if blueprint == nil || blueprint.MatchHost != "*.example.com" {
		t.Fatalf("wildcard blueprint not returned: %+v", blueprint)
	}
	if len(hosts) != 2 || hosts[0] != "news.example.com" || hosts[1] != "*.example.com" {
		t.Fatalf("unexpected lookup sequence: %v", hosts)
	}
}

func TestMatchBlueprintForHostExactSkipsFallback(t *testing.T) {
	state := &fakeState{}
	queries := 0
	state.queryHandler = func(_ string, _ []driver.NamedValue) (driver.Rows, error) {
		queries++
		return rowsWithValues(strings.Split(mustColumns(blueprintColumns), ", "), blueprintRowValues("bp1", "org-a", "news.example.com")...), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	if _, err := store.MatchBlueprintForHost(context.Background(), "org-a", "news.example.com"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if queries != 1 {
		t.Fatalf("exact match must not fall back, queries=%d", queries)
	}
}

func TestTransitionRunStatusSetsStartedAtOnlyWhenActive(t *testing.T) {
	cases := []struct {
		name     string
		to       domain.RunStatus
		contains bool
	}{
		{"planning", domain.RunStatusPlanning, true},
		{"exploring", domain.RunStatusExploring, true},
		{"completed", domain.RunStatusCompleted, false},
	}
	for _, tc := range cases {
		state := &fakeState{}
		state.execHandler = func(string, []driver.NamedValue) (driver.Result, error) {
			return fakeResult{rows: 1}, nil
		}
		state.queryHandler = func(query string, _ []driver.NamedValue) (driver.Rows, error) {
			if strings.Contains(query, "`goalPrompt`") {
				return rowsWithValues(strings.Split(mustColumns(runColumns), ", "), runRowValues("r1", "org-a", string(tc.to))...), nil
			}
			return emptyRows(), nil
		}
		store := NewMySQLStore(newFakeDB(state))
		if _, err := store.TransitionRunStatus(context.Background(), "org-a", "r1", domain.RunStatusPending, tc.to, nil); err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		statement := state.executedStatements()[0]
		if got := strings.Contains(statement, "`startedAt` = COALESCE(`startedAt`, ?)"); got != tc.contains {
			t.Fatalf("%s: startedAt clause presence = %v, want %v: %s", tc.name, got, tc.contains, statement)
		}
	}
}

func TestGetNodeScopesByOrg(t *testing.T) {
	state := &fakeState{}
	var capturedOrg string
	state.queryHandler = func(_ string, args []driver.NamedValue) (driver.Rows, error) {
		for _, arg := range args {
			if value, ok := arg.Value.(string); ok {
				capturedOrg = value
			}
		}
		return emptyRows(), nil
	}
	store := NewMySQLStore(newFakeDB(state))
	if _, err := store.GetNode(context.Background(), "org-a", "n1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if capturedOrg != "org-a" {
		t.Fatalf("org filter not applied, captured %q", capturedOrg)
	}
}
