package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/wei500L/newwei/apps/api-go/internal/authhttp"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/httpx"
)

// Route path fragments. The gateway registers every Rule under basePath; the
// handler re-parses the tail itself so one handler serves all 23 operations.
const (
	basePath       = "/api/admin/exploration"
	missionsPath   = basePath + "/missions"
	missionsPrefix = missionsPath + "/"
	runsPath       = basePath + "/runs"
	runsPrefix     = runsPath + "/"
	nodesPrefix    = basePath + "/nodes/"
	blueprintsPath = basePath + "/blueprints"
	blueprintsPre  = blueprintsPath + "/"

	maxJSONBytes = 10 << 20

	permRead       = "crawl.read"
	permWrite      = "crawl.write"
	permItemsWrite = "items.write"
)

// RunController is the lifecycle slice of engine.Runner the API drives. The
// engine's *Runner satisfies it directly.
type RunController interface {
	StartRun(ctx context.Context, req domain.StartRunRequest) (*domain.ExplorationRun, error)
	PauseRun(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error)
	ResumeRun(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error)
	CancelRun(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error)
	RetryFailedNodes(ctx context.Context, orgID, runID string) (int, error)
}

// Authenticator is the authentication slice of *authhttp.Authenticator. Factoring
// it behind a tiny interface keeps the handlers testable without the full JWT
// chain.
type Authenticator interface {
	Authenticate(w http.ResponseWriter, r *http.Request) *authhttp.Identity
}

// Deps wires the Handler. Every field is required in production; a nil store or
// run controller yields a 503 rather than a panic.
type Deps struct {
	Auth     Authenticator
	Store    domain.Store
	Runs     RunController
	Delivery domain.DeliveryBridge
	Events   EventSource
}

// Handler serves every /api/admin/exploration route.
type Handler struct {
	auth     Authenticator
	store    domain.Store
	runs     RunController
	delivery domain.DeliveryBridge
	events   EventSource
}

// NewHandler builds the exploration HTTP handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{auth: deps.Auth, store: deps.Store, runs: deps.Runs, delivery: deps.Delivery, events: deps.Events}
}

// ServeHTTP dispatches by path and method. The route table already limits
// methods; an unexpected shape falls through to a 404.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case path == missionsPath:
		switch r.Method {
		case http.MethodGet:
			h.listMissions(w, r)
		case http.MethodPost:
			h.createMission(w, r)
		default:
			http.NotFound(w, r)
		}
	case strings.HasPrefix(path, missionsPrefix):
		rest := strings.TrimPrefix(path, missionsPrefix)
		if id, ok := singleSegment(rest); ok {
			switch r.Method {
			case http.MethodGet:
				h.getMission(w, r, id)
			case http.MethodPatch:
				h.updateMission(w, r, id)
			case http.MethodDelete:
				h.deleteMission(w, r, id)
			default:
				http.NotFound(w, r)
			}
			return
		}
		if id, ok := suffixTarget(rest, "/run"); ok && r.Method == http.MethodPost {
			h.triggerMissionRun(w, r, id)
			return
		}
		http.NotFound(w, r)
	case path == runsPath:
		switch r.Method {
		case http.MethodGet:
			h.listRuns(w, r)
		case http.MethodPost:
			h.createAdHocRun(w, r)
		default:
			http.NotFound(w, r)
		}
	case strings.HasPrefix(path, runsPrefix):
		rest := strings.TrimPrefix(path, runsPrefix)
		if id, ok := singleSegment(rest); ok {
			if r.Method == http.MethodGet {
				h.getRun(w, r, id)
				return
			}
			http.NotFound(w, r)
			return
		}
		if id, ok := suffixTarget(rest, "/nodes"); ok && r.Method == http.MethodGet {
			h.listNodes(w, r, id)
			return
		}
		if id, ok := suffixTarget(rest, "/steps"); ok && r.Method == http.MethodGet {
			h.listSteps(w, r, id)
			return
		}
		if id, ok := suffixTarget(rest, "/stream"); ok && r.Method == http.MethodGet {
			h.streamRun(w, r, id)
			return
		}
		if id, ok := suffixTarget(rest, "/pause"); ok && r.Method == http.MethodPost {
			h.pauseRun(w, r, id)
			return
		}
		if id, ok := suffixTarget(rest, "/resume"); ok && r.Method == http.MethodPost {
			h.resumeRun(w, r, id)
			return
		}
		if id, ok := suffixTarget(rest, "/cancel"); ok && r.Method == http.MethodPost {
			h.cancelRun(w, r, id)
			return
		}
		if id, ok := suffixTarget(rest, "/retry-failed"); ok && r.Method == http.MethodPost {
			h.retryFailed(w, r, id)
			return
		}
		http.NotFound(w, r)
	case strings.HasPrefix(path, nodesPrefix):
		rest := strings.TrimPrefix(path, nodesPrefix)
		if id, ok := suffixTarget(rest, "/deliver"); ok && r.Method == http.MethodPost {
			h.deliverNode(w, r, id)
			return
		}
		http.NotFound(w, r)
	case path == blueprintsPath:
		switch r.Method {
		case http.MethodGet:
			h.listBlueprints(w, r)
		case http.MethodPost:
			h.createBlueprint(w, r)
		default:
			http.NotFound(w, r)
		}
	case strings.HasPrefix(path, blueprintsPre):
		rest := strings.TrimPrefix(path, blueprintsPre)
		if id, ok := singleSegment(rest); ok {
			switch r.Method {
			case http.MethodGet:
				h.getBlueprint(w, r, id)
			case http.MethodPatch:
				h.updateBlueprint(w, r, id)
			default:
				http.NotFound(w, r)
			}
			return
		}
		if id, version, action, ok := versionTarget(rest); ok && r.Method == http.MethodPost {
			h.actBlueprintVersion(w, r, id, version, action)
			return
		}
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}

// ---- Missions --------------------------------------------------------------

func (h *Handler) listMissions(w http.ResponseWriter, r *http.Request) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	if h.store == nil {
		authhttp.WriteDatabaseFailure(w, r)
		return
	}
	query := r.URL.Query()
	filter := domain.MissionFilter{OrgID: identity.OrgID, Search: strings.TrimSpace(query.Get("search"))}
	if raw := strings.TrimSpace(query.Get("isActive")); raw != "" {
		value, err := parseBool(raw)
		if err != nil {
			authhttp.WriteBadRequest(w, r, "isActive must be a boolean")
			return
		}
		filter.IsActive = &value
	}
	missions, err := h.store.ListMissions(r.Context(), filter)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	items := make([]ExplorationMissionDTO, 0, len(missions))
	for _, mission := range missions {
		items = append(items, toMissionDTO(mission))
	}
	httpx.WriteJSON(w, http.StatusOK, ListMissionsResponse{Items: items})
}

func (h *Handler) createMission(w http.ResponseWriter, r *http.Request) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var req CreateMissionRequest
	if !h.decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GoalPrompt) == "" {
		authhttp.WriteBadRequest(w, r, "goalPrompt is required")
		return
	}
	if len(req.SeedURLs) == 0 {
		authhttp.WriteBadRequest(w, r, "seedUrls must not be empty")
		return
	}
	guardrails, err := resolveGuardrails(req.BudgetGuardrails, domain.DefaultBudgetGuardrails())
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	policy, err := resolvePolicy(req.DeliveryPolicy, domain.DefaultDeliveryPolicy())
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	mission := &domain.ExplorationMission{
		OrgID:          identity.OrgID,
		Name:           derefString(req.Name),
		GoalPrompt:     strings.TrimSpace(req.GoalPrompt),
		SeedURLs:       req.SeedURLs,
		TopicKeywords:  req.TopicKeywords,
		Guardrails:     guardrails,
		DeliveryPolicy: policy,
		IsActive:       true,
		CreatedByID:    identity.UserID,
	}
	created, err := h.store.CreateMission(r.Context(), mission)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toMissionDTO(created))
}

func (h *Handler) getMission(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	mission, err := h.store.GetMission(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMissionDTO(mission))
}

func (h *Handler) updateMission(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var req UpdateMissionRequest
	if !h.decodeBody(w, r, &req) {
		return
	}
	mission, err := h.store.GetMission(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	if req.Name != nil {
		mission.Name = *req.Name
	}
	if req.GoalPrompt != nil {
		if strings.TrimSpace(*req.GoalPrompt) == "" {
			authhttp.WriteBadRequest(w, r, "goalPrompt must not be empty")
			return
		}
		mission.GoalPrompt = strings.TrimSpace(*req.GoalPrompt)
	}
	if req.SeedURLs != nil {
		if len(*req.SeedURLs) == 0 {
			authhttp.WriteBadRequest(w, r, "seedUrls must not be empty")
			return
		}
		mission.SeedURLs = *req.SeedURLs
	}
	if req.TopicKeywords != nil {
		mission.TopicKeywords = *req.TopicKeywords
	}
	if req.BudgetGuardrails != nil {
		guardrails, gerr := resolveGuardrails(req.BudgetGuardrails, mission.Guardrails)
		if gerr != nil {
			writeAPIError(w, r, gerr)
			return
		}
		mission.Guardrails = guardrails
	}
	if req.DeliveryPolicy != nil {
		policy, perr := resolvePolicy(req.DeliveryPolicy, mission.DeliveryPolicy)
		if perr != nil {
			writeAPIError(w, r, perr)
			return
		}
		mission.DeliveryPolicy = policy
	}
	if req.IsActive != nil {
		mission.IsActive = *req.IsActive
	}
	mission.UpdatedByID = &identity.UserID
	updated, err := h.store.UpdateMission(r.Context(), mission)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toMissionDTO(updated))
}

func (h *Handler) deleteMission(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	if err := h.store.DeleteMission(r.Context(), identity.OrgID, id); err != nil {
		writeAPIError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) triggerMissionRun(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var req TriggerMissionRunRequest
	if !h.decodeBody(w, r, &req) {
		return
	}
	mode, err := parseMode(req.Mode)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	mission, err := h.store.GetMission(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	guardrails, err := resolveGuardrails(req.BudgetGuardrails, mission.Guardrails)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	start := domain.StartRunRequest{
		OrgID:          identity.OrgID,
		MissionID:      &mission.ID,
		BlueprintID:    mission.BlueprintID,
		Mode:           mode,
		GoalPrompt:     mission.GoalPrompt,
		SeedURLs:       mission.SeedURLs,
		TopicKeywords:  mission.TopicKeywords,
		Guardrails:     guardrails,
		DeliveryPolicy: mission.DeliveryPolicy,
		NewsSourceID:   mission.NewsSourceID,
		CreatedByID:    identity.UserID,
	}
	h.startRun(w, r, start)
}

// ---- Runs ------------------------------------------------------------------

func (h *Handler) createAdHocRun(w http.ResponseWriter, r *http.Request) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var req CreateAdHocRunRequest
	if !h.decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.GoalPrompt) == "" {
		authhttp.WriteBadRequest(w, r, "goalPrompt is required")
		return
	}
	if len(req.SeedURLs) == 0 {
		authhttp.WriteBadRequest(w, r, "seedUrls must not be empty")
		return
	}
	mode, err := parseMode(req.Mode)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	guardrails, err := resolveGuardrails(req.BudgetGuardrails, domain.DefaultBudgetGuardrails())
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	policy, err := resolvePolicy(req.DeliveryPolicy, domain.DefaultDeliveryPolicy())
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	start := domain.StartRunRequest{
		OrgID:          identity.OrgID,
		Mode:           mode,
		GoalPrompt:     strings.TrimSpace(req.GoalPrompt),
		SeedURLs:       req.SeedURLs,
		TopicKeywords:  req.TopicKeywords,
		Guardrails:     guardrails,
		DeliveryPolicy: policy,
		CreatedByID:    identity.UserID,
	}
	h.startRun(w, r, start)
}

// startRun is the shared engine entry for mission-triggered and ad-hoc runs.
func (h *Handler) startRun(w http.ResponseWriter, r *http.Request, req domain.StartRunRequest) {
	if h.runs == nil {
		authhttp.WriteInternalFailure(w, r)
		return
	}
	run, err := h.runs.StartRun(r.Context(), req)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toRunDTO(run))
}

func (h *Handler) listRuns(w http.ResponseWriter, r *http.Request) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	query := r.URL.Query()
	filter := domain.RunFilter{OrgID: identity.OrgID, Search: strings.TrimSpace(query.Get("search"))}
	if raw := strings.TrimSpace(query.Get("missionId")); raw != "" {
		filter.MissionID = &raw
	}
	if raw := strings.TrimSpace(query.Get("status")); raw != "" {
		status := domain.RunStatus(raw)
		if !status.Valid() {
			authhttp.WriteBadRequest(w, r, "invalid status filter")
			return
		}
		filter.Status = &status
	}
	if raw := strings.TrimSpace(query.Get("mode")); raw != "" {
		mode := domain.RunMode(raw)
		if !mode.Valid() {
			authhttp.WriteBadRequest(w, r, "invalid mode filter")
			return
		}
		filter.Mode = &mode
	}
	limit, offset, err := parseLimitOffset(query, 50)
	if err != nil {
		authhttp.WriteBadRequest(w, r, err.Error())
		return
	}
	filter.Limit, filter.Offset = limit, offset
	runs, total, err := h.store.ListRuns(r.Context(), filter)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	items := make([]ExplorationRunDTO, 0, len(runs))
	for _, run := range runs {
		items = append(items, toRunDTO(run))
	}
	httpx.WriteJSON(w, http.StatusOK, ListRunsResponse{Items: items, Total: total})
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	run, err := h.store.GetRun(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toRunDetailDTO(run))
}

func (h *Handler) listNodes(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	if _, err := h.store.GetRun(r.Context(), identity.OrgID, id); err != nil {
		writeAPIError(w, r, err)
		return
	}
	query := r.URL.Query()
	filter := domain.NodeFilter{OrgID: identity.OrgID, RunID: id, Search: strings.TrimSpace(query.Get("search"))}
	if raw := strings.TrimSpace(query.Get("status")); raw != "" {
		status := domain.NodeStatus(raw)
		if !status.Valid() {
			authhttp.WriteBadRequest(w, r, "invalid status filter")
			return
		}
		filter.Status = &status
	}
	if raw := strings.TrimSpace(query.Get("kind")); raw != "" {
		kind := domain.NodeKind(raw)
		if !kind.Valid() {
			authhttp.WriteBadRequest(w, r, "invalid kind filter")
			return
		}
		filter.Kind = &kind
	}
	if raw := strings.TrimSpace(query.Get("problemsOnly")); raw != "" {
		value, err := parseBool(raw)
		if err != nil {
			authhttp.WriteBadRequest(w, r, "problemsOnly must be a boolean")
			return
		}
		filter.ProblemsOnly = value
	}
	limit, offset, err := parseLimitOffset(query, 100)
	if err != nil {
		authhttp.WriteBadRequest(w, r, err.Error())
		return
	}
	filter.Limit, filter.Offset = limit, offset
	nodes, total, err := h.store.ListNodes(r.Context(), filter)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	items := make([]ExplorationNodeDTO, 0, len(nodes))
	for _, node := range nodes {
		items = append(items, toNodeDTO(node))
	}
	httpx.WriteJSON(w, http.StatusOK, ListNodesResponse{Items: items, Total: total})
}

func (h *Handler) listSteps(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	if _, err := h.store.GetRun(r.Context(), identity.OrgID, id); err != nil {
		writeAPIError(w, r, err)
		return
	}
	filter := domain.StepFilter{OrgID: identity.OrgID, RunID: id}
	if raw := strings.TrimSpace(r.URL.Query().Get("phase")); raw != "" {
		phase := domain.StepPhase(raw)
		if !phase.Valid() {
			authhttp.WriteBadRequest(w, r, "invalid phase filter")
			return
		}
		filter.Phase = &phase
	}
	steps, err := h.store.ListSteps(r.Context(), filter)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	items := make([]ExplorationStepDTO, 0, len(steps))
	for _, step := range steps {
		items = append(items, toStepDTO(step))
	}
	httpx.WriteJSON(w, http.StatusOK, ListStepsResponse{Items: items})
}

func (h *Handler) pauseRun(w http.ResponseWriter, r *http.Request, id string) {
	h.runLifecycle(w, r, id, h.runs.PauseRun)
}

func (h *Handler) resumeRun(w http.ResponseWriter, r *http.Request, id string) {
	h.runLifecycle(w, r, id, h.runs.ResumeRun)
}

func (h *Handler) cancelRun(w http.ResponseWriter, r *http.Request, id string) {
	h.runLifecycle(w, r, id, h.runs.CancelRun)
}

// runLifecycle applies one lifecycle transition and renders the updated run.
func (h *Handler) runLifecycle(w http.ResponseWriter, r *http.Request, id string, transition func(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error)) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	if h.runs == nil {
		authhttp.WriteInternalFailure(w, r)
		return
	}
	run, err := transition(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toRunDTO(run))
}

func (h *Handler) retryFailed(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	if h.runs == nil {
		authhttp.WriteInternalFailure(w, r)
		return
	}
	count, err := h.runs.RetryFailedNodes(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	run, err := h.store.GetRun(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, RetryFailedRunResponse{RetriedCount: count, Run: toRunDTO(run)})
}

func (h *Handler) deliverNode(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "all", permWrite, permItemsWrite)
	if identity == nil {
		return
	}
	if h.delivery == nil {
		authhttp.WriteInternalFailure(w, r)
		return
	}
	result, err := h.delivery.DeliverNodeByID(r.Context(), identity.OrgID, identity.UserID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toDeliverNodeResponse(result))
}

// ---- Blueprints ------------------------------------------------------------

func (h *Handler) listBlueprints(w http.ResponseWriter, r *http.Request) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	query := r.URL.Query()
	filter := domain.BlueprintFilter{OrgID: identity.OrgID, Search: strings.TrimSpace(query.Get("search")), MatchHost: strings.TrimSpace(query.Get("matchHost"))}
	if raw := strings.TrimSpace(query.Get("status")); raw != "" {
		status := domain.BlueprintStatus(raw)
		if !status.Valid() {
			authhttp.WriteBadRequest(w, r, "invalid status filter")
			return
		}
		filter.Status = &status
	}
	blueprints, err := h.store.ListBlueprints(r.Context(), filter)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	items := make([]ExplorationBlueprintDTO, 0, len(blueprints))
	for _, blueprint := range blueprints {
		versions, verr := h.store.ListBlueprintVersions(r.Context(), domain.BlueprintVersionFilter{OrgID: identity.OrgID, BlueprintID: blueprint.ID})
		if verr != nil {
			writeAPIError(w, r, verr)
			return
		}
		items = append(items, toBlueprintDTO(blueprint, versions))
	}
	httpx.WriteJSON(w, http.StatusOK, ListBlueprintsResponse{Items: items})
}

func (h *Handler) getBlueprint(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permRead)
	if identity == nil {
		return
	}
	detail, err := h.blueprintDetail(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (h *Handler) createBlueprint(w http.ResponseWriter, r *http.Request) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var req CreateBlueprintRequest
	if !h.decodeBody(w, r, &req) {
		return
	}
	host := strings.TrimSpace(req.MatchHost)
	if host == "" {
		authhttp.WriteBadRequest(w, r, "matchHost is required")
		return
	}
	blueprint := &domain.ExplorationBlueprint{
		OrgID:       identity.OrgID,
		Name:        derefString(req.Name),
		MatchHost:   host,
		Status:      domain.BlueprintStatusDraft,
		Config:      domain.DefaultBlueprintConfig(host),
		CreatedByID: identity.UserID,
	}
	created, err := h.store.CreateBlueprint(r.Context(), blueprint)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toBlueprintDTO(created, nil))
}

func (h *Handler) updateBlueprint(w http.ResponseWriter, r *http.Request, id string) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var req UpdateBlueprintRequest
	if !h.decodeBody(w, r, &req) {
		return
	}
	blueprint, err := h.store.GetBlueprint(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	if req.Name != nil {
		blueprint.Name = *req.Name
	}
	updated, err := h.store.UpdateBlueprint(r.Context(), blueprint)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	versions, err := h.store.ListBlueprintVersions(r.Context(), domain.BlueprintVersionFilter{OrgID: identity.OrgID, BlueprintID: id})
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toBlueprintDTO(updated, versions))
}

func (h *Handler) actBlueprintVersion(w http.ResponseWriter, r *http.Request, id string, version int, action string) {
	identity := h.authorize(w, r, "any", permWrite)
	if identity == nil {
		return
	}
	var err error
	if action == "approve" {
		_, err = h.store.ApproveBlueprintVersion(r.Context(), identity.OrgID, id, version, identity.UserID)
	} else {
		_, err = h.store.RollbackBlueprintVersion(r.Context(), identity.OrgID, id, version, identity.UserID)
	}
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	detail, err := h.blueprintDetail(r.Context(), identity.OrgID, id)
	if err != nil {
		writeAPIError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

// blueprintDetail loads a blueprint and its version history, enforcing tenant
// ownership through GetBlueprint.
func (h *Handler) blueprintDetail(ctx context.Context, orgID, id string) (ExplorationBlueprintDetailDTO, error) {
	blueprint, err := h.store.GetBlueprint(ctx, orgID, id)
	if err != nil {
		return ExplorationBlueprintDetailDTO{}, err
	}
	versions, err := h.store.ListBlueprintVersions(ctx, domain.BlueprintVersionFilter{OrgID: orgID, BlueprintID: id})
	if err != nil {
		return ExplorationBlueprintDetailDTO{}, err
	}
	return toBlueprintDetailDTO(blueprint, versions), nil
}

// ---- Helpers ---------------------------------------------------------------

// authorize runs the identity chain and enforces the required permission(s).
// mode "all" requires every permission, "any" requires at least one. The 401
// written by the authenticator always precedes the 403 permission check.
func (h *Handler) authorize(w http.ResponseWriter, r *http.Request, mode string, permissions ...string) *authhttp.Identity {
	if h.auth == nil {
		authhttp.WriteUnauthorized(w, r, "")
		return nil
	}
	identity := h.auth.Authenticate(w, r)
	if identity == nil {
		return nil
	}
	if len(permissions) == 0 {
		return identity
	}
	if mode == "all" {
		for _, permission := range permissions {
			if !identity.HasPermission(permission) {
				authhttp.WriteForbidden(w, r, permissions)
				return nil
			}
		}
		return identity
	}
	for _, permission := range permissions {
		if identity.HasPermission(permission) {
			return identity
		}
	}
	authhttp.WriteForbidden(w, r, permissions)
	return nil
}

// decodeBody reads and unmarshals a JSON request body into target, writing the
// 400/413 response itself on failure.
func (h *Handler) decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	data, err := httpx.ReadJSON(w, r, maxJSONBytes)
	switch {
	case err == nil:
	case errors.Is(err, httpx.ErrEmptyBody):
		data = []byte("{}")
	case errors.Is(err, httpx.ErrBodyTooLarge):
		authhttp.WritePayloadTooLarge(w, r)
		return false
	case errors.Is(err, httpx.ErrUnsupportedMediaType):
		authhttp.WriteBadRequest(w, r, "Unsupported media type")
		return false
	case errors.Is(err, httpx.ErrInvalidJSON):
		authhttp.WriteBadRequest(w, r, "Invalid JSON")
		return false
	default:
		authhttp.WriteBadRequest(w, r, "Unexpected end of JSON input")
		return false
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		data = []byte("{}")
	}
	if err := json.Unmarshal(data, target); err != nil {
		authhttp.WriteBadRequest(w, r, "Invalid JSON")
		return false
	}
	return true
}

// resolveGuardrails merges a partial request into base, validates and normalizes.
func resolveGuardrails(partial *partialBudgetGuardrails, base domain.BudgetGuardrails) (domain.BudgetGuardrails, error) {
	merged := partial.apply(base)
	if err := merged.Validate(); err != nil {
		return domain.BudgetGuardrails{}, err
	}
	merged.Normalize()
	return merged, nil
}

// resolvePolicy merges a partial delivery policy into base, validates and normalizes.
func resolvePolicy(partial *partialDeliveryPolicy, base domain.DeliveryPolicy) (domain.DeliveryPolicy, error) {
	merged := partial.apply(base)
	if err := merged.Validate(); err != nil {
		return domain.DeliveryPolicy{}, err
	}
	merged.Normalize()
	return merged, nil
}

// parseMode validates the request run mode, defaulting an empty value to
// production (the console always sends a mode, but the engine treats empty as
// production too).
func parseMode(raw string) (domain.RunMode, error) {
	if strings.TrimSpace(raw) == "" {
		return domain.RunModeProduction, nil
	}
	mode := domain.RunMode(strings.TrimSpace(raw))
	if !mode.Valid() {
		return "", domain.InvalidInput("invalid run mode")
	}
	return mode, nil
}

// parseBool accepts the boolean forms a query string can carry.
func parseBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	default:
		return false, errors.New("invalid boolean")
	}
}

// parseLimitOffset parses the shared pagination query with a default limit and a
// 200-row cap. limit<=0 keeps the default; offset<=0 means zero.
func parseLimitOffset(query url.Values, defaultLimit int) (int, int, error) {
	limit := defaultLimit
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return 0, 0, errors.New("limit must be a non-negative integer")
		}
		if value > 0 {
			limit = value
		}
		if limit > 200 {
			limit = 200
		}
	}
	offset := 0
	if raw := strings.TrimSpace(query.Get("offset")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return 0, 0, errors.New("offset must be a non-negative integer")
		}
		offset = value
	}
	return limit, offset, nil
}

// singleSegment parses a single dynamic path segment, URL-decoding it.
func singleSegment(rest string) (string, bool) {
	if rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return decodeSegment(rest), true
}

// suffixTarget parses "<id><suffix>" where id is a single segment.
func suffixTarget(rest, suffix string) (string, bool) {
	if !strings.HasSuffix(rest, suffix) {
		return "", false
	}
	head := strings.TrimSuffix(rest, suffix)
	if head == "" || strings.Contains(head, "/") {
		return "", false
	}
	return decodeSegment(head), true
}

// versionTarget parses "<id>/versions/<version>/<approve|rollback>".
func versionTarget(rest string) (string, int, string, bool) {
	parts := strings.Split(rest, "/")
	if len(parts) != 4 || parts[1] != "versions" {
		return "", 0, "", false
	}
	action := parts[3]
	if action != "approve" && action != "rollback" {
		return "", 0, "", false
	}
	version, err := strconv.Atoi(parts[2])
	if err != nil || version <= 0 {
		return "", 0, "", false
	}
	if parts[0] == "" {
		return "", 0, "", false
	}
	return decodeSegment(parts[0]), version, action, true
}

// decodeSegment applies decodeURIComponent-equivalent decoding, keeping the raw
// value on an invalid escape.
func decodeSegment(raw string) string {
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return raw
	}
	return decoded
}

// derefString dereferences an optional string, returning "" for nil.
func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// writeAPIError maps a domain error onto the contract HTTP status. A domain
// DomainError carries its own status; other errors fall back to 500.
func writeAPIError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	var domainErr *domain.DomainError
	if errors.As(err, &domainErr) {
		switch domainErr.Status {
		case http.StatusBadRequest:
			authhttp.WriteBadRequest(w, r, domainErr.Message)
		case http.StatusUnauthorized:
			authhttp.WriteUnauthorized(w, r, domainErr.Message)
		case http.StatusForbidden:
			authhttp.WriteHTTPException(w, r, http.StatusForbidden, domainErr.Message)
		case http.StatusNotFound:
			authhttp.WriteHTTPException(w, r, http.StatusNotFound, domainErr.Message)
		case http.StatusConflict:
			authhttp.WriteHTTPException(w, r, http.StatusConflict, domainErr.Message)
		case http.StatusServiceUnavailable:
			authhttp.WriteDatabaseFailure(w, r)
		default:
			authhttp.WriteInternalFailure(w, r)
		}
		return
	}
	switch {
	case domain.IsNotFound(err):
		authhttp.WriteHTTPException(w, r, http.StatusNotFound, "not found")
	case domain.IsStateConflict(err):
		authhttp.WriteHTTPException(w, r, http.StatusConflict, "state conflict")
	case domain.IsBudgetExhausted(err):
		authhttp.WriteHTTPException(w, r, http.StatusConflict, "budget exhausted")
	default:
		authhttp.WriteInternalFailure(w, r)
	}
}
