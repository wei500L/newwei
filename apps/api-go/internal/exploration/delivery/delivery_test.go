package delivery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/itemsingest"
)

// fakeStore embeds domain.Store so it satisfies the full interface while only
// overriding the methods the delivery bridge exercises.
type fakeStore struct {
	domain.Store
	nodes        map[string]*domain.ExplorationNode
	getNodeErr   error
	updatedNode  *domain.ExplorationNode
	counterDelta *domain.RunCounterDelta
}

func (f *fakeStore) GetNode(ctx context.Context, orgID, id string) (*domain.ExplorationNode, error) {
	if f.getNodeErr != nil {
		return nil, f.getNodeErr
	}
	node, ok := f.nodes[orgID+"/"+id]
	if !ok {
		return nil, domain.NotFoundError("exploration node")
	}
	return node, nil
}

func (f *fakeStore) UpdateNodeOutcome(ctx context.Context, node *domain.ExplorationNode) (*domain.ExplorationNode, error) {
	f.updatedNode = node
	return node, nil
}

func (f *fakeStore) IncrementRunCounters(ctx context.Context, orgID, id string, delta domain.RunCounterDelta) (*domain.ExplorationRun, error) {
	captured := delta
	f.counterDelta = &captured
	return &domain.ExplorationRun{ID: id, OrgID: orgID}, nil
}

// fakeCreator records calls and can simulate an already-existing item by
// external id.
type fakeCreator struct {
	calls        int
	lastOrgID    string
	lastInput    itemsingest.CreateItemInput
	existing     map[string]*string
	createResult *string
}

func (f *fakeCreator) Create(ctx context.Context, orgID, userID string, input itemsingest.CreateItemInput) (itemsingest.CreateItemResult, error) {
	f.calls++
	f.lastOrgID = orgID
	f.lastInput = input
	id := "item-generated"
	if f.createResult != nil {
		id = *f.createResult
	}
	return itemsingest.CreateItemResult{RawItemID: id}, nil
}

func (f *fakeCreator) ExistingItemID(ctx context.Context, orgID, externalID string) (*string, bool, error) {
	if f.existing == nil {
		return nil, false, nil
	}
	if id, ok := f.existing[externalID]; ok {
		return id, true, nil
	}
	return nil, false, nil
}

func longEnglishBody() string {
	return strings.Repeat("The quick brown fox jumps over the lazy dog while reporting the daily news. ", 6)
}

func longChineseBody() string {
	return strings.Repeat("新闻报道", 30)
}

func strPtr(value string) *string { return &value }

func containsReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func TestEvaluateArticleQualityPassesEnglishArticle(t *testing.T) {
	article := domain.ExtractedArticle{
		URL:         "https://example.com/news/story",
		Title:       "A long English news story",
		ContentText: longEnglishBody(),
		LinkDensity: 0.05,
	}
	report := EvaluateArticleQuality(article, domain.DefaultDeliveryPolicy())
	if !report.Passed {
		t.Fatalf("expected pass, got reasons %v (score %.3f)", report.RejectReasons, report.Score)
	}
	if report.EffectiveChars < 200 {
		t.Fatalf("expected effective chars >= 200, got %d", report.EffectiveChars)
	}
}

func TestEvaluateArticleQualityPassesShortChineseBulletin(t *testing.T) {
	article := domain.ExtractedArticle{
		URL:         "https://example.com/cn/story",
		Title:       "中文快讯",
		ContentText: longChineseBody(),
		LinkDensity: 0.02,
	}
	report := EvaluateArticleQuality(article, domain.DefaultDeliveryPolicy())
	if !report.Passed {
		t.Fatalf("expected 120-char Chinese bulletin to pass, reasons %v score %.3f", report.RejectReasons, report.Score)
	}
	if report.EffectiveChars < 200 {
		t.Fatalf("expected CJK weighting to push effective chars >= 200, got %d", report.EffectiveChars)
	}
}

func TestEvaluateArticleQualityRejectsHighLinkDensity(t *testing.T) {
	article := domain.ExtractedArticle{
		URL:         "https://example.com/list",
		Title:       "Navigation",
		ContentText: longEnglishBody(),
		LinkDensity: 0.8,
	}
	report := EvaluateArticleQuality(article, domain.DefaultDeliveryPolicy())
	if report.Passed {
		t.Fatalf("expected high link density page to be rejected")
	}
	if !containsReason(report.RejectReasons, "high_link_density") {
		t.Fatalf("expected high_link_density reason, got %v", report.RejectReasons)
	}
}

func TestEvaluateArticleQualityRejectsPaywall(t *testing.T) {
	article := domain.ExtractedArticle{
		URL:         "https://example.com/paywalled",
		Title:       "Members story",
		ContentText: longEnglishBody() + " Subscribe to read the full article.",
		LinkDensity: 0.05,
	}
	report := EvaluateArticleQuality(article, domain.DefaultDeliveryPolicy())
	if report.Passed {
		t.Fatalf("expected paywalled page to be rejected")
	}
	if !containsReason(report.RejectReasons, "paywall_detected") {
		t.Fatalf("expected paywall_detected reason, got %v", report.RejectReasons)
	}
}

func TestEvaluateArticleQualityRejectsMissingTitle(t *testing.T) {
	article := domain.ExtractedArticle{
		URL:         "https://example.com/no-title",
		ContentText: longEnglishBody(),
		LinkDensity: 0.05,
	}
	report := EvaluateArticleQuality(article, domain.DefaultDeliveryPolicy())
	if report.Passed {
		t.Fatalf("expected missing title to be rejected")
	}
	if !containsReason(report.RejectReasons, "missing_title") {
		t.Fatalf("expected missing_title reason, got %v", report.RejectReasons)
	}
}

func TestEvaluateArticleQualityRejectsShortContent(t *testing.T) {
	article := domain.ExtractedArticle{
		URL:         "https://example.com/short",
		Title:       "Tiny",
		ContentText: "too short",
	}
	report := EvaluateArticleQuality(article, domain.DefaultDeliveryPolicy())
	if report.Passed {
		t.Fatalf("expected short content to be rejected")
	}
	if !containsReason(report.RejectReasons, "content_below_min_chars") {
		t.Fatalf("expected content_below_min_chars reason, got %v", report.RejectReasons)
	}
}

func TestDeliverArticleAutoIngestCallsCreatorWithOrgID(t *testing.T) {
	creator := &fakeCreator{}
	bridge := NewItemsIngestBridge(nil, creator)
	article := domain.ExtractedArticle{
		URL:         "https://example.com/news/story",
		Title:       "A long English news story",
		ContentText: longEnglishBody(),
		LinkDensity: 0.05,
	}
	result, err := bridge.DeliverArticle(context.Background(), domain.DeliverArticleRequest{
		OrgID:   "org-1",
		RunID:   "run-1",
		NodeID:  "node-1",
		ActorID: "actor-1",
		Policy:  domain.DefaultDeliveryPolicy(),
		Article: article,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Delivered || result.AlreadyExists {
		t.Fatalf("expected delivered new item, got %+v", result)
	}
	if result.ItemID == nil || *result.ItemID != "item-generated" {
		t.Fatalf("expected generated item id, got %v", result.ItemID)
	}
	if creator.calls != 1 {
		t.Fatalf("expected 1 creator call, got %d", creator.calls)
	}
	if creator.lastOrgID != "org-1" {
		t.Fatalf("expected org-1 passthrough, got %q", creator.lastOrgID)
	}
	if !strings.HasPrefix(creator.lastInput.ExternalID, explorationExternalIDPrefix) {
		t.Fatalf("expected deterministic external id prefix, got %q", creator.lastInput.ExternalID)
	}
	payload := string(creator.lastInput.Payload)
	if !strings.Contains(payload, explorationSourceMarker) || !strings.Contains(payload, `"url":"https://example.com/news/story"`) {
		t.Fatalf("payload missing provenance or url: %s", payload)
	}
}

func TestDeliverArticleDryRunSkipsCreator(t *testing.T) {
	creator := &fakeCreator{}
	bridge := NewItemsIngestBridge(nil, creator)
	article := domain.ExtractedArticle{
		URL:         "https://example.com/news/story",
		Title:       "A long English news story",
		ContentText: longEnglishBody(),
	}
	result, err := bridge.DeliverArticle(context.Background(), domain.DeliverArticleRequest{
		OrgID:   "org-1",
		Policy:  domain.DefaultDeliveryPolicy(),
		Article: article,
		DryRun:  true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Delivered {
		t.Fatalf("dry run must not deliver")
	}
	if creator.calls != 0 {
		t.Fatalf("dry run must not call creator, got %d", creator.calls)
	}
}

func TestDeliverArticleAutoIngestDisabledSkipsCreator(t *testing.T) {
	creator := &fakeCreator{}
	bridge := NewItemsIngestBridge(nil, creator)
	policy := domain.DefaultDeliveryPolicy()
	policy.AutoIngestToItems = false
	article := domain.ExtractedArticle{
		URL:         "https://example.com/news/story",
		Title:       "A long English news story",
		ContentText: longEnglishBody(),
	}
	result, err := bridge.DeliverArticle(context.Background(), domain.DeliverArticleRequest{
		OrgID:   "org-1",
		Policy:  policy,
		Article: article,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Delivered {
		t.Fatalf("auto-ingest disabled must not deliver")
	}
	if creator.calls != 0 {
		t.Fatalf("auto-ingest disabled must not call creator, got %d", creator.calls)
	}
}

func TestDeliverArticleQualityGateRejectsWithoutCallingCreator(t *testing.T) {
	creator := &fakeCreator{}
	bridge := NewItemsIngestBridge(nil, creator)
	article := domain.ExtractedArticle{
		URL:         "https://example.com/short",
		Title:       "Tiny",
		ContentText: "too short",
	}
	result, err := bridge.DeliverArticle(context.Background(), domain.DeliverArticleRequest{
		OrgID:   "org-1",
		Policy:  domain.DefaultDeliveryPolicy(),
		Article: article,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Delivered {
		t.Fatalf("rejected article must not be delivered")
	}
	if creator.calls != 0 {
		t.Fatalf("rejected article must not call creator, got %d", creator.calls)
	}
	if len(result.RejectReasons) == 0 {
		t.Fatalf("expected reject reasons")
	}
}

func TestDeliverArticleDuplicateURLIsIdempotent(t *testing.T) {
	creator := &fakeCreator{existing: map[string]*string{}}
	bridge := NewItemsIngestBridge(nil, creator)
	article := domain.ExtractedArticle{
		URL:         "https://example.com/news/story",
		Title:       "A long English news story",
		ContentText: longEnglishBody(),
	}
	first, err := bridge.DeliverArticle(context.Background(), domain.DeliverArticleRequest{
		OrgID:   "org-1",
		Policy:  domain.DefaultDeliveryPolicy(),
		Article: article,
	})
	if err != nil || !first.Delivered {
		t.Fatalf("first delivery failed: %v %+v", err, first)
	}
	externalID, _ := explorationExternalID(article)
	existingID := "item-existing"
	creator.existing[externalID] = &existingID

	second, err := bridge.DeliverArticle(context.Background(), domain.DeliverArticleRequest{
		OrgID:   "org-1",
		Policy:  domain.DefaultDeliveryPolicy(),
		Article: article,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !second.Delivered || !second.AlreadyExists {
		t.Fatalf("expected idempotent already-exists result, got %+v", second)
	}
	if second.ItemID == nil || *second.ItemID != existingID {
		t.Fatalf("expected existing item id, got %v", second.ItemID)
	}
	if creator.calls != 1 {
		t.Fatalf("duplicate should not create again, creator calls %d", creator.calls)
	}
}

func TestDeliverNodeByIDCrossTenantReturnsNotFound(t *testing.T) {
	store := &fakeStore{getNodeErr: domain.NotFoundError("exploration node")}
	creator := &fakeCreator{}
	bridge := NewItemsIngestBridge(store, creator)
	_, err := bridge.DeliverNodeByID(context.Background(), "org-other", "actor-1", "node-x")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if creator.calls != 0 {
		t.Fatalf("cross-tenant must not call creator")
	}
}

func TestDeliverNodeByIDAlreadyDeliveredIsIdempotent(t *testing.T) {
	deliveredID := "item-existing"
	node := &domain.ExplorationNode{
		ID:              "node-1",
		RunID:           "run-1",
		OrgID:           "org-1",
		URL:             "https://example.com/news/story",
		Title:           strPtr("Story"),
		ContentSnippet:  strPtr(longEnglishBody()),
		DeliveredItemID: &deliveredID,
	}
	store := &fakeStore{nodes: map[string]*domain.ExplorationNode{"org-1/node-1": node}}
	creator := &fakeCreator{}
	bridge := NewItemsIngestBridge(store, creator)
	result, err := bridge.DeliverNodeByID(context.Background(), "org-1", "actor-1", "node-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Delivered || !result.AlreadyExists {
		t.Fatalf("expected already-exists result, got %+v", result)
	}
	if result.ItemID == nil || *result.ItemID != deliveredID {
		t.Fatalf("expected delivered item id, got %v", result.ItemID)
	}
	if creator.calls != 0 {
		t.Fatalf("already delivered node must not call creator")
	}
}

func TestDeliverNodeByIDDeliversAndWritesBack(t *testing.T) {
	newItemID := "item-new"
	node := &domain.ExplorationNode{
		ID:             "node-2",
		RunID:          "run-2",
		OrgID:          "org-2",
		URL:            "https://example.com/news/story-2",
		Title:          strPtr("Story two"),
		ContentSnippet: strPtr(longEnglishBody()),
	}
	store := &fakeStore{nodes: map[string]*domain.ExplorationNode{"org-2/node-2": node}}
	creator := &fakeCreator{createResult: &newItemID}
	bridge := NewItemsIngestBridge(store, creator)
	result, err := bridge.DeliverNodeByID(context.Background(), "org-2", "actor-2", "node-2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Delivered || result.AlreadyExists {
		t.Fatalf("expected fresh delivery, got %+v", result)
	}
	if result.ItemID == nil || *result.ItemID != newItemID {
		t.Fatalf("expected new item id, got %v", result.ItemID)
	}
	if store.updatedNode == nil || store.updatedNode.DeliveredItemID == nil || *store.updatedNode.DeliveredItemID != newItemID {
		t.Fatalf("expected node deliveredItemId write-back")
	}
	if store.counterDelta == nil || store.counterDelta.ArticlesDelivered != 1 {
		t.Fatalf("expected articlesDelivered counter increment")
	}
}

func TestBuildStartRunRequestDefaults(t *testing.T) {
	source := NewsSourceSnapshot{
		ID:       "src-1",
		OrgID:    "org-1",
		Name:     "Daily News",
		URL:      "https://example.com/feed",
		Language: "en",
		Keywords: []string{"world"},
		MaxPages: 25,
		MaxDepth: 2,
	}
	request := BuildStartRunRequest("actor-1", source)
	if request.OrgID != "org-1" || request.CreatedByID != "actor-1" {
		t.Fatalf("unexpected org/actor: %+v", request)
	}
	if request.Mode != domain.RunModeProduction {
		t.Fatalf("expected production mode, got %s", request.Mode)
	}
	if !request.DeliveryPolicy.AutoIngestToItems {
		t.Fatalf("auto ingest must default to true")
	}
	if request.NewsSourceID == nil || *request.NewsSourceID != "src-1" {
		t.Fatalf("expected news source binding, got %v", request.NewsSourceID)
	}
	if request.DeliveryPolicy.NewsSourceID == nil || *request.DeliveryPolicy.NewsSourceID != "src-1" {
		t.Fatalf("expected delivery policy news source, got %v", request.DeliveryPolicy.NewsSourceID)
	}
	if len(request.SeedURLs) != 1 || request.SeedURLs[0] != source.URL {
		t.Fatalf("expected seed url, got %v", request.SeedURLs)
	}
	if request.Guardrails.MaxPages != 25 || request.Guardrails.MaxDepth != 2 {
		t.Fatalf("expected overridden guardrails, got %+v", request.Guardrails)
	}
}
