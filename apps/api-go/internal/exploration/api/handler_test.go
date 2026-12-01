package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/authhttp"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// ---- Fakes -----------------------------------------------------------------

// fakeAuth returns a canned identity, or writes a 401 when unauthorized is set.
type fakeAuth struct {
	identity     *authhttp.Identity
	unauthorized bool
}

func (f fakeAuth) Authenticate(w http.ResponseWriter, r *http.Request) *authhttp.Identity {
	if f.unauthorized {
		authhttp.WriteUnauthorized(w, r, "")
		return nil
	}
	return f.identity
}

// fakeStore embeds the full domain.Store (nil) and overrides only the methods the
// HTTP handlers call. Unused methods would nil-panic, which is fine because the
// tests never exercise them.
type fakeStore struct {
	domain.Store

	notFound bool

	mission     *domain.ExplorationMission
	missionList []*domain.ExplorationMission

	run     *domain.ExplorationRun
	runList []*domain.ExplorationRun

	nodeList []*domain.ExplorationNode
	stepList []*domain.ExplorationStep

	blueprint     *domain.ExplorationBlueprint
	blueprintList []*domain.ExplorationBlueprint
	versions      []*domain.ExplorationBlueprintVersion
}

func (f *fakeStore) errIfNotFound(resource string) error {
	if f.notFound {
		return domain.NotFoundError(resource)
	}
	return nil
}

func (f *fakeStore) CreateMission(_ context.Context, mission *domain.ExplorationMission) (*domain.ExplorationMission, error) {
	mission.ID = "m-new"
	mission.CreatedAt = timeFixture()
	mission.UpdatedAt = timeFixture()
	return mission, nil
}

func (f *fakeStore) GetMission(_ context.Context, _, _ string) (*domain.ExplorationMission, error) {
	if err := f.errIfNotFound("exploration mission"); err != nil {
		return nil, err
	}
	return f.mission, nil
}

func (f *fakeStore) ListMissions(_ context.Context, _ domain.MissionFilter) ([]*domain.ExplorationMission, error) {
	return f.missionList, nil
}

func (f *fakeStore) UpdateMission(_ context.Context, mission *domain.ExplorationMission) (*domain.ExplorationMission, error) {
	return mission, nil
}

func (f *fakeStore) DeleteMission(_ context.Context, _, _ string) error {
	return f.errIfNotFound("exploration mission")
}

func (f *fakeStore) GetRun(_ context.Context, _, _ string) (*domain.ExplorationRun, error) {
	if err := f.errIfNotFound("exploration run"); err != nil {
		return nil, err
	}
	return f.run, nil
}

func (f *fakeStore) ListRuns(_ context.Context, _ domain.RunFilter) ([]*domain.ExplorationRun, int, error) {
	return f.runList, len(f.runList), nil
}

func (f *fakeStore) ListNodes(_ context.Context, _ domain.NodeFilter) ([]*domain.ExplorationNode, int, error) {
	return f.nodeList, len(f.nodeList), nil
}

func (f *fakeStore) ListSteps(_ context.Context, _ domain.StepFilter) ([]*domain.ExplorationStep, error) {
	return f.stepList, nil
}

func (f *fakeStore) CreateBlueprint(_ context.Context, blueprint *domain.ExplorationBlueprint) (*domain.ExplorationBlueprint, error) {
	blueprint.ID = "b-new"
	blueprint.CreatedAt = timeFixture()
	blueprint.UpdatedAt = timeFixture()
	return blueprint, nil
}

func (f *fakeStore) GetBlueprint(_ context.Context, _, _ string) (*domain.ExplorationBlueprint, error) {
	if err := f.errIfNotFound("exploration blueprint"); err != nil {
		return nil, err
	}
	return f.blueprint, nil
}

func (f *fakeStore) ListBlueprints(_ context.Context, _ domain.BlueprintFilter) ([]*domain.ExplorationBlueprint, error) {
	return f.blueprintList, nil
}

func (f *fakeStore) UpdateBlueprint(_ context.Context, blueprint *domain.ExplorationBlueprint) (*domain.ExplorationBlueprint, error) {
	return blueprint, nil
}

func (f *fakeStore) ListBlueprintVersions(_ context.Context, _ domain.BlueprintVersionFilter) ([]*domain.ExplorationBlueprintVersion, error) {
	return f.versions, nil
}

func (f *fakeStore) ApproveBlueprintVersion(_ context.Context, _, _ string, _ int, _ string) (*domain.ExplorationBlueprint, error) {
	return f.blueprint, nil
}

func (f *fakeStore) RollbackBlueprintVersion(_ context.Context, _, _ string, _ int, _ string) (*domain.ExplorationBlueprint, error) {
	return f.blueprint, nil
}

// fakeRuns satisfies RunController.
type fakeRuns struct {
	run        *domain.ExplorationRun
	retryCount int
}

func (f fakeRuns) StartRun(_ context.Context, _ domain.StartRunRequest) (*domain.ExplorationRun, error) {
	return f.run, nil
}
func (f fakeRuns) PauseRun(_ context.Context, _, _ string) (*domain.ExplorationRun, error) {
	return f.run, nil
}
func (f fakeRuns) ResumeRun(_ context.Context, _, _ string) (*domain.ExplorationRun, error) {
	return f.run, nil
}
func (f fakeRuns) CancelRun(_ context.Context, _, _ string) (*domain.ExplorationRun, error) {
	return f.run, nil
}
func (f fakeRuns) RetryFailedNodes(_ context.Context, _, _ string) (int, error) {
	return f.retryCount, nil
}

// fakeDelivery satisfies domain.DeliveryBridge.
type fakeDelivery struct{ result domain.DeliverArticleResult }

func (f fakeDelivery) DeliverArticle(_ context.Context, _ domain.DeliverArticleRequest) (domain.DeliverArticleResult, error) {
	return f.result, nil
}
func (f fakeDelivery) DeliverNodeByID(_ context.Context, _, _, _ string) (domain.DeliverArticleResult, error) {
	return f.result, nil
}

// fakeEvents satisfies EventSource.
type fakeEvents struct{ events []domain.RunRealtimeEvent }

func (f fakeEvents) SubscribeRunEvents(_ context.Context, _, _ string) (<-chan domain.RunRealtimeEvent, func(), error) {
	ch := make(chan domain.RunRealtimeEvent, len(f.events)+1)
	for _, event := range f.events {
		ch <- event
	}
	close(ch)
	return ch, func() {}, nil
}

// ---- Fixtures & helpers ----------------------------------------------------

func timeFixture() time.Time {
	return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
}

func fullIdentity() *authhttp.Identity {
	return authhttp.NewIdentity("u1", "org-1", []string{permRead, permWrite, permItemsWrite})
}

func fixtures() (*fakeStore, fakeRuns, fakeDelivery) {
	now := timeFixture()
	store := &fakeStore{
		mission: &domain.ExplorationMission{
			ID: "m1", OrgID: "org-1", Name: "Mission", GoalPrompt: "collect",
			SeedURLs: []string{"https://example.com"}, TopicKeywords: []string{"news"},
			Guardrails: domain.DefaultBudgetGuardrails(), DeliveryPolicy: domain.DefaultDeliveryPolicy(),
			IsActive: true, CreatedAt: now, UpdatedAt: now,
		},
		missionList: []*domain.ExplorationMission{},
		run: &domain.ExplorationRun{
			ID: "r1", OrgID: "org-1", Mode: domain.RunModeProduction, Status: domain.RunStatusExploring,
			GoalPrompt: "collect", SeedURLs: []string{"https://example.com"},
			Guardrails: domain.DefaultBudgetGuardrails(), DeliveryPolicy: domain.DefaultDeliveryPolicy(),
			CreatedAt: now, UpdatedAt: now,
		},
		runList: []*domain.ExplorationRun{},
		nodeList: []*domain.ExplorationNode{{
			ID: "n1", RunID: "r1", OrgID: "org-1", URL: "https://example.com/a",
			Kind: domain.NodeKindArticle, Status: domain.NodeStatusCompleted, DiscoveredAt: now,
		}},
		stepList: []*domain.ExplorationStep{{
			ID: "s1", RunID: "r1", OrgID: "org-1", Sequence: 1, Phase: domain.StepPhasePlan,
			Title: "plan", Summary: "did plan", CreatedAt: now,
		}},
		blueprint: &domain.ExplorationBlueprint{
			ID: "b1", OrgID: "org-1", Name: "BP", MatchHost: "example.com",
			Status: domain.BlueprintStatusActive, ReliabilityScore: 0.8,
			CreatedAt: now, UpdatedAt: now,
		},
		blueprintList: []*domain.ExplorationBlueprint{},
		versions: []*domain.ExplorationBlueprintVersion{{
			ID: "v1", BlueprintID: "b1", OrgID: "org-1", Version: 1,
			Status: domain.BlueprintStatusCandidate, CreatedAt: now,
		}},
	}
	store.missionList = []*domain.ExplorationMission{store.mission}
	store.runList = []*domain.ExplorationRun{store.run}
	store.blueprintList = []*domain.ExplorationBlueprint{store.blueprint}
	delivery := fakeDelivery{result: domain.DeliverArticleResult{
		NodeID: "n1", Delivered: true, ItemID: strPtr("item-1"), QualityScore: 0.8,
	}}
	return store, fakeRuns{run: store.run, retryCount: 2}, delivery
}

func strPtr(value string) *string { return &value }

func newTestHandler(identity *authhttp.Identity, store *fakeStore, runs fakeRuns, delivery fakeDelivery, events fakeEvents) *Handler {
	return NewHandler(Deps{
		Auth:     fakeAuth{identity: identity},
		Store:    store,
		Runs:     runs,
		Delivery: delivery,
		Events:   events,
	})
}

func doRequest(t *testing.T, handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var request *http.Request
	if body == "" {
		request = httptest.NewRequest(method, target, nil)
	} else {
		request = httptest.NewRequest(method, target, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

// ---- Tests -----------------------------------------------------------------

func TestUnauthorized(t *testing.T) {
	store, runs, delivery := fixtures()
	handler := NewHandler(Deps{Auth: fakeAuth{unauthorized: true}, Store: store, Runs: runs, Delivery: delivery})
	rec := doRequest(t, handler, http.MethodGet, "/api/admin/exploration/missions", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestForbiddenWithoutPermission(t *testing.T) {
	store, runs, delivery := fixtures()
	handler := NewHandler(Deps{Auth: fakeAuth{identity: authhttp.NewIdentity("u1", "org-1", nil)}, Store: store, Runs: runs, Delivery: delivery})
	rec := doRequest(t, handler, http.MethodGet, "/api/admin/exploration/missions", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestDeliverRequiresItemsWrite(t *testing.T) {
	store, runs, delivery := fixtures()
	identity := authhttp.NewIdentity("u1", "org-1", []string{permWrite}) // crawl.write only
	handler := NewHandler(Deps{Auth: fakeAuth{identity: identity}, Store: store, Runs: runs, Delivery: delivery})
	rec := doRequest(t, handler, http.MethodPost, "/api/admin/exploration/nodes/n1/deliver", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestCrossTenantNotFound(t *testing.T) {
	store, runs, delivery := fixtures()
	store.notFound = true
	handler := newTestHandler(fullIdentity(), store, runs, delivery, fakeEvents{})
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/exploration/missions/m1"},
		{http.MethodGet, "/api/admin/exploration/runs/r1"},
		{http.MethodGet, "/api/admin/exploration/blueprints/b1"},
	} {
		rec := doRequest(t, handler, tc.method, tc.path, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s status = %d, want 404", tc.method, tc.path, rec.Code)
		}
	}
}

func TestValidationBadRequest(t *testing.T) {
	store, runs, delivery := fixtures()
	handler := newTestHandler(fullIdentity(), store, runs, delivery, fakeEvents{})
	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/api/admin/exploration/missions", `{"seedUrls":["https://example.com"]}`},
		{http.MethodPost, "/api/admin/exploration/missions", `{"goalPrompt":"g","seedUrls":[]}`},
		{http.MethodPost, "/api/admin/exploration/runs", `{"mode":"bogus","goalPrompt":"g","seedUrls":["https://example.com"]}`},
		{http.MethodGet, "/api/admin/exploration/runs?status=bogus", ""},
	}
	for _, tc := range cases {
		rec := doRequest(t, handler, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s status = %d, want 400 (body %s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestAllRestRoutesSuccess(t *testing.T) {
	cases := []struct {
		method string
		path   string
		body   string
		want   int
	}{
		{http.MethodGet, "/api/admin/exploration/missions", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/missions", `{"goalPrompt":"g","seedUrls":["https://example.com"]}`, http.StatusCreated},
		{http.MethodGet, "/api/admin/exploration/missions/m1", "", http.StatusOK},
		{http.MethodPatch, "/api/admin/exploration/missions/m1", `{"name":"renamed"}`, http.StatusOK},
		{http.MethodDelete, "/api/admin/exploration/missions/m1", "", http.StatusNoContent},
		{http.MethodPost, "/api/admin/exploration/missions/m1/run", `{"mode":"production"}`, http.StatusCreated},
		{http.MethodPost, "/api/admin/exploration/runs", `{"mode":"production","goalPrompt":"g","seedUrls":["https://example.com"]}`, http.StatusCreated},
		{http.MethodGet, "/api/admin/exploration/runs", "", http.StatusOK},
		{http.MethodGet, "/api/admin/exploration/runs/r1", "", http.StatusOK},
		{http.MethodGet, "/api/admin/exploration/runs/r1/nodes", "", http.StatusOK},
		{http.MethodGet, "/api/admin/exploration/runs/r1/steps", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/runs/r1/pause", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/runs/r1/resume", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/runs/r1/cancel", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/runs/r1/retry-failed", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/nodes/n1/deliver", "", http.StatusOK},
		{http.MethodGet, "/api/admin/exploration/blueprints", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/blueprints", `{"matchHost":"example.com"}`, http.StatusCreated},
		{http.MethodGet, "/api/admin/exploration/blueprints/b1", "", http.StatusOK},
		{http.MethodPatch, "/api/admin/exploration/blueprints/b1", `{"name":"renamed"}`, http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/blueprints/b1/versions/1/approve", "", http.StatusOK},
		{http.MethodPost, "/api/admin/exploration/blueprints/b1/versions/1/rollback", "", http.StatusOK},
	}
	for _, tc := range cases {
		store, runs, delivery := fixtures()
		handler := newTestHandler(fullIdentity(), store, runs, delivery, fakeEvents{})
		rec := doRequest(t, handler, tc.method, tc.path, tc.body)
		if rec.Code != tc.want {
			t.Fatalf("%s %s status = %d, want %d (body %s)", tc.method, tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}
}

func TestRunStreamEmitsEvents(t *testing.T) {
	store, runs, delivery := fixtures()
	now := timeFixture()
	events := fakeEvents{events: []domain.RunRealtimeEvent{
		{Kind: domain.RunEventKindState, OrgID: "org-1", RunID: "r1", State: &domain.RunStateSnapshot{
			RunID: "r1", Status: domain.RunStatusExploring, UpdatedAt: now,
		}},
		{Kind: domain.RunEventKindStep, OrgID: "org-1", RunID: "r1", Step: &domain.ExplorationStep{
			ID: "s2", RunID: "r1", Sequence: 2, Phase: domain.StepPhaseAct, Summary: "acted", CreatedAt: now,
		}},
		{Kind: domain.RunEventKindDone, OrgID: "org-1", RunID: "r1", Done: &domain.RunDoneSnapshot{
			RunID: "r1", Status: domain.RunStatusCompleted, FinishedAt: &now,
		}},
	}}
	handler := newTestHandler(fullIdentity(), store, runs, delivery, events)
	rec := doRequest(t, handler, http.MethodGet, "/api/admin/exploration/runs/r1/stream", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("content-type = %q, want text/event-stream", got)
	}
	body := rec.Body.String()
	for _, want := range []string{"event: state", "event: step", "event: done"} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream body missing %q; got:\n%s", want, body)
		}
	}
}
