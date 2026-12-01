package delivery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/itemsingest"
)

// explorationSourceMarker is the provenance tag written into every item created
// by the exploration delivery bridge so downstream consumers can tell V2
// exploration output apart from regular crawl and API ingest.
const explorationSourceMarker = "exploration_v2"

// explorationExternalIDPrefix scopes the deterministic external id so an
// exploration item can never collide with a crawl-task ("crawlResult:") item.
const explorationExternalIDPrefix = "exploration:"

// ItemCreator is the narrow port the bridge needs from itemsingest. Its method
// set matches *itemsingest.Service.Create exactly, so the real service can be
// injected without an adapter.
type ItemCreator interface {
	Create(ctx context.Context, orgID, userID string, input itemsingest.CreateItemInput) (itemsingest.CreateItemResult, error)
}

// ItemExistenceChecker is an optional capability a creator may implement to let
// the bridge short-circuit a duplicate delivery with AlreadyExists. The bridge
// stays idempotent even without it because itemsingest deduplicates on the
// deterministic ExternalID; the checker only avoids a redundant create call.
type ItemExistenceChecker interface {
	ExistingItemID(ctx context.Context, orgID, externalID string) (*string, bool, error)
}

// Compile-time guarantees: the real itemsingest service satisfies ItemCreator and
// the bridge satisfies the exploration delivery contract.
var (
	_ ItemCreator           = (*itemsingest.Service)(nil)
	_ domain.DeliveryBridge = (*ItemsIngestBridge)(nil)
)

// ItemsIngestBridge is the domain.DeliveryBridge implementation: it gates one
// extracted article, ingests the survivors into itemsingest (and thus into the
// newspipeline) and links each delivered node back to its item.
type ItemsIngestBridge struct {
	store   domain.Store
	creator ItemCreator
}

// NewItemsIngestBridge builds the bridge with the exploration store and the
// itemsingest service (or a fake in tests).
func NewItemsIngestBridge(store domain.Store, creator ItemCreator) *ItemsIngestBridge {
	return &ItemsIngestBridge{store: store, creator: creator}
}

// DeliverArticle evaluates the article quality gate and, when the policy allows
// automatic ingestion, creates one item through itemsingest.
//
// Ordering follows the contract: gate first (a rejected article returns only the
// score and reasons), then the dry-run / auto-ingest switch, then the idempotent
// create. Delivery is always keyed on the normalized source URL so replaying the
// same article never creates a second item.
func (b *ItemsIngestBridge) DeliverArticle(ctx context.Context, req domain.DeliverArticleRequest) (domain.DeliverArticleResult, error) {
	report := EvaluateArticleQuality(req.Article, req.Policy)
	result := domain.DeliverArticleResult{
		NodeID:        req.NodeID,
		QualityScore:  report.Score,
		RejectReasons: report.RejectReasons,
	}
	if !report.Passed {
		return result, nil
	}
	if req.DryRun || (!req.Policy.AutoIngestToItems && !req.Force) {
		return result, nil
	}
	created, err := b.createItem(ctx, req.OrgID, req.ActorID, req.RunID, req.NodeID, req.Policy, req.Article)
	if err != nil {
		return result, err
	}
	created.NodeID = req.NodeID
	created.QualityScore = report.Score
	created.RejectReasons = report.RejectReasons
	return created, nil
}

// DeliverNodeByID performs a forced single-article backfill for a node that was
// not auto-ingested. A node already linked to an item is returned idempotently;
// otherwise the node's stored article is ingested directly (a manual backfill
// bypasses the batch quality gate) and the node plus its run counter are updated.
func (b *ItemsIngestBridge) DeliverNodeByID(ctx context.Context, orgID, actorID, nodeID string) (domain.DeliverArticleResult, error) {
	if b.store == nil {
		return domain.DeliverArticleResult{}, domain.ServiceUnavailable("exploration store is not configured")
	}
	node, err := b.store.GetNode(ctx, orgID, nodeID)
	if err != nil {
		return domain.DeliverArticleResult{}, err
	}
	if node == nil {
		return domain.DeliverArticleResult{}, domain.NotFoundError("exploration node")
	}
	if node.DeliveredItemID != nil && strings.TrimSpace(*node.DeliveredItemID) != "" {
		itemID := strings.TrimSpace(*node.DeliveredItemID)
		return domain.DeliverArticleResult{
			NodeID:        node.ID,
			Delivered:     true,
			AlreadyExists: true,
			ItemID:        &itemID,
		}, nil
	}

	policy := domain.DefaultDeliveryPolicy()
	article := extractedArticleFromNode(node)
	report := EvaluateArticleQuality(article, policy)
	created, err := b.createItem(ctx, orgID, actorID, node.RunID, node.ID, policy, article)
	if err != nil {
		return created, err
	}
	created.QualityScore = report.Score
	if !created.Delivered || created.ItemID == nil {
		return created, nil
	}
	if err := b.writeBackDelivered(ctx, node, *created.ItemID, report.Score); err != nil {
		return created, err
	}
	if !created.AlreadyExists && strings.TrimSpace(node.RunID) != "" {
		if _, err := b.store.IncrementRunCounters(ctx, orgID, node.RunID, domain.RunCounterDelta{
			ArticlesDelivered: 1,
		}); err != nil {
			return created, err
		}
	}
	return created, nil
}

// createItem performs the idempotent create shared by the automatic and manual
// paths. It derives the deterministic external id from the normalized URL,
// short-circuits a known duplicate when the creator exposes that capability and
// otherwise calls itemsingest.
func (b *ItemsIngestBridge) createItem(ctx context.Context, orgID, actorID, runID, nodeID string, policy domain.DeliveryPolicy, article domain.ExtractedArticle) (domain.DeliverArticleResult, error) {
	result := domain.DeliverArticleResult{NodeID: nodeID}
	if b.creator == nil {
		return result, domain.ServiceUnavailable("items ingest creator is not configured")
	}
	externalID, canonicalURL := explorationExternalID(article)
	if canonicalURL == "" {
		return result, domain.InvalidInput("article url is required")
	}
	if checker, ok := b.creator.(ItemExistenceChecker); ok {
		itemID, exists, err := checker.ExistingItemID(ctx, orgID, externalID)
		if err != nil {
			return result, err
		}
		if exists {
			result.Delivered = true
			result.AlreadyExists = true
			result.ItemID = itemID
			return result, nil
		}
	}
	input, err := buildCreateItemInput(externalID, canonicalURL, article, runID, nodeID, policy)
	if err != nil {
		return result, err
	}
	created, err := b.creator.Create(ctx, orgID, actorID, input)
	if err != nil {
		return result, err
	}
	result.Delivered = true
	result.ItemID = deliveredItemID(created)
	return result, nil
}

// writeBackDelivered links the node to its delivered item and records the
// quality score used for the delivery.
func (b *ItemsIngestBridge) writeBackDelivered(ctx context.Context, node *domain.ExplorationNode, itemID string, score float64) error {
	item := itemID
	quality := score
	node.DeliveredItemID = &item
	node.QualityScore = &quality
	if _, err := b.store.UpdateNodeOutcome(ctx, node); err != nil {
		return err
	}
	return nil
}

// extractedArticleFromNode rebuilds a delivery article from the node's stored
// title, canonical URL and content snippet.
func extractedArticleFromNode(node *domain.ExplorationNode) domain.ExtractedArticle {
	article := domain.ExtractedArticle{
		URL:    strings.TrimSpace(node.URL),
		NodeID: node.ID,
	}
	if node.CanonicalURL != nil {
		article.CanonicalURL = strings.TrimSpace(*node.CanonicalURL)
	}
	if node.Title != nil {
		article.Title = strings.TrimSpace(*node.Title)
	}
	if node.ContentSnippet != nil {
		article.ContentText = strings.TrimSpace(*node.ContentSnippet)
	}
	return article
}

// explorationExternalID derives a stable external id and the normalized source
// URL from an article. The id is a hash of the canonical URL so repeated
// deliveries of the same article map to the same itemsingest external id.
func explorationExternalID(article domain.ExtractedArticle) (string, string) {
	for _, candidate := range []string{article.CanonicalURL, article.URL} {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}
		if full, fullHash, _, ok := itemsingest.ComparableURLVariants(trimmed); ok {
			return explorationExternalIDPrefix + fullHash, full
		}
	}
	raw := strings.TrimSpace(article.URL)
	if raw == "" {
		raw = strings.TrimSpace(article.CanonicalURL)
	}
	sum := sha256.Sum256([]byte(raw))
	return explorationExternalIDPrefix + hex.EncodeToString(sum[:]), raw
}

// deliveredItemID returns the item meta id, falling back to the raw item id.
func deliveredItemID(created itemsingest.CreateItemResult) *string {
	id := strings.TrimSpace(created.Meta.ID)
	if id == "" {
		id = strings.TrimSpace(created.RawItemID)
	}
	if id == "" {
		return nil
	}
	return &id
}

// buildCreateItemInput assembles the strongly typed itemsingest payload. The
// news pipeline receives the article title and body under prefetchedArticle,
// while exploration provenance travels in metadata.
func buildCreateItemInput(externalID, canonicalURL string, article domain.ExtractedArticle, runID, nodeID string, policy domain.DeliveryPolicy) (itemsingest.CreateItemInput, error) {
	metadata := deliveryMetadata{
		Source:            explorationSourceMarker,
		ExplorationRunID:  strings.TrimSpace(runID),
		ExplorationNodeID: strings.TrimSpace(nodeID),
	}
	if policy.NewsSourceID != nil {
		metadata.NewsSourceID = strings.TrimSpace(*policy.NewsSourceID)
	}

	prefetched := deliveryPrefetchedArticle{Title: strings.TrimSpace(article.Title)}
	body := strings.TrimSpace(article.Markdown)
	if body == "" {
		body = strings.TrimSpace(article.ContentText)
	}
	prefetched.Markdown = body
	if article.PublishedAt != nil {
		prefetched.PublishedAt = article.PublishedAt.UTC().Format("2006-01-02T15:04:05.000Z")
	}

	payload := explorationArticlePayload{
		URL:               canonicalURL,
		Language:          strings.TrimSpace(article.Language),
		Keywords:          []string{},
		Tags:              []string{},
		SummaryHints:      []string{},
		Metadata:          metadata,
		PrefetchedArticle: prefetched,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return itemsingest.CreateItemInput{}, err
	}

	name := strings.TrimSpace(article.Title)
	if name == "" {
		name = canonicalURL
	}
	return itemsingest.CreateItemInput{
		ExternalID: externalID,
		Name:       itemMetaName(name),
		Payload:    encoded,
	}, nil
}

// itemMetaName trims a display name to the ItemMeta column width.
func itemMetaName(value string) string {
	trimmed := strings.TrimSpace(value)
	if utf8.RuneCountInString(trimmed) <= 191 {
		return trimmed
	}
	runes := []rune(trimmed)
	return strings.TrimRight(string(runes[:190]), " ") + "…"
}

// explorationArticlePayload is the strongly typed JSON body accepted by
// itemsingest.NormalizeNewsPayload.
type explorationArticlePayload struct {
	URL               string                    `json:"url"`
	Language          string                    `json:"language,omitempty"`
	Keywords          []string                  `json:"keywords"`
	Tags              []string                  `json:"tags"`
	SummaryHints      []string                  `json:"summaryHints"`
	Metadata          deliveryMetadata          `json:"metadata"`
	PrefetchedArticle deliveryPrefetchedArticle `json:"prefetchedArticle"`
	ForceRefresh      bool                      `json:"forceRefresh"`
}

// deliveryMetadata carries the exploration provenance stored on the item.
type deliveryMetadata struct {
	Source            string `json:"source"`
	ExplorationRunID  string `json:"explorationRunId,omitempty"`
	ExplorationNodeID string `json:"explorationNodeId,omitempty"`
	NewsSourceID      string `json:"newsSourceId,omitempty"`
}

// deliveryPrefetchedArticle carries the article title, body and publish time.
type deliveryPrefetchedArticle struct {
	Title       string `json:"title,omitempty"`
	Markdown    string `json:"markdown,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
}
