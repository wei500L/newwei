package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/wei500L/newwei/apps/api-go/internal/authhttp"
	"github.com/wei500L/newwei/apps/api-go/internal/config"
	"github.com/wei500L/newwei/apps/api-go/internal/cors"
	"github.com/wei500L/newwei/apps/api-go/internal/crawl4ai"
	"github.com/wei500L/newwei/apps/api-go/internal/crawlmetadata"
	explorationapi "github.com/wei500L/newwei/apps/api-go/internal/exploration/api"
	explorationdelivery "github.com/wei500L/newwei/apps/api-go/internal/exploration/delivery"
	explorationengine "github.com/wei500L/newwei/apps/api-go/internal/exploration/engine"
	explorationplanner "github.com/wei500L/newwei/apps/api-go/internal/exploration/planner"
	explorationqueue "github.com/wei500L/newwei/apps/api-go/internal/exploration/queue"
	explorationstore "github.com/wei500L/newwei/apps/api-go/internal/exploration/store"
	"github.com/wei500L/newwei/apps/api-go/internal/httproute"
	"github.com/wei500L/newwei/apps/api-go/internal/itemsingest"
	"github.com/wei500L/newwei/apps/api-go/internal/litellmcompat"
	"github.com/wei500L/newwei/apps/api-go/internal/llmlogs"
	"github.com/wei500L/newwei/apps/api-go/internal/platform/outbound"
)

// wireExplorationHTTP assembles the whole Exploration Engine V2 stack and mounts
// the 23 /api/admin/exploration REST + SSE routes. It returns the shared
// *engine.Runner so wireExplorationWorker can drive the same state machine from
// the BullMQ consumers, and so the news-source scheduler can start opt-in V2 runs.
//
// Every dependency is a shared resource owned by main: one MySQL pool, one Redis
// client, one Mongo database, the shared LiteLLM-compatible client (logging to
// llmrequestlogs) and the shared items-ingest service. Crawl4AI is used for
// deterministic fetches only; no LLM extraction config is ever forwarded to it.
func wireExplorationHTTP(
	gateway *httproute.Router,
	cfg config.Config,
	db *sql.DB,
	redisClient *redis.Client,
	mongoDatabase *mongo.Database,
	authenticator *authhttp.Authenticator,
	itemsService *itemsingest.Service,
) (*explorationengine.Runner, error) {
	if gateway == nil || db == nil || redisClient == nil || authenticator == nil {
		return nil, fmt.Errorf("api-go: exploration API requires mysql, redis, and jwt")
	}
	if itemsService == nil {
		return nil, fmt.Errorf("api-go: exploration API requires the items ingest service")
	}

	store := explorationstore.NewMySQLStore(db)

	// One shared completion client logs every planner/reflect call to
	// llmrequestlogs; the planner and the blueprint learner share it.
	logs := llmlogs.NewModelRequestWriter(db, mongoDatabase)
	models := litellmcompat.NewClient(db, logs, litellmcompat.Config{
		EncryptionKey:              cfg.SettingsEncryptionKeyRaw,
		APIBase:                    cfg.LiteLLMAPIBase,
		APIKey:                     cfg.LiteLLMAPIKey,
		Timeout:                    time.Duration(cfg.LiteLLMTimeoutMs) * time.Millisecond,
		MaxRetries:                 cfg.LiteLLMMaxRetries,
		DefaultModel:               cfg.LLMGatewayModel,
		DefaultTemperature:         cfg.LLMGatewayTemperature,
		DefaultTopP:                cfg.LLMGatewayTopP,
		DefaultMaxOutputTokens:     cfg.LLMGatewayMaxOutputTokens,
		DefaultFallbackModels:      cfg.LLMGatewayFallbackModels,
		AssistantGuardrailsEnabled: cfg.PlatformGovernanceAssistantGuardrailsEnabled,
		AssistantGuardrailsRaw:     cfg.PlatformGovernanceAssistantGuardrailsRaw,
		Logger:                     log.Printf,
	})
	plannerConfig := explorationplanner.AIPlannerConfig{Model: cfg.LLMGatewayModel}
	planner := explorationplanner.NewAIPlanner(models, plannerConfig)
	learner := explorationplanner.NewBlueprintLearner(models, plannerConfig)

	// Deterministic crawl4ai client plus the crawlmetadata discovery fast-path.
	crawlClient := crawl4ai.New(crawl4ai.Options{
		BaseURL:          cfg.CrawlBaseURL,
		APIKey:           cfg.CrawlAPIKey,
		TimeoutMs:        cfg.CrawlTimeoutMs,
		HealthCheckTTLMs: cfg.CrawlHealthTTLMs,
		SSRFProxyURL:     cfg.CrawlSSRFProxyURL,
		JSCodeEnabled:    cfg.CrawlJSCodeEnabled,
	})
	settingsProvider := crawlSettingsProvider(db, redisClient)
	discovery := crawlmetadata.NewDiscovery(crawlmetadata.NewService(db, redisClient), crawlClient, settingsProvider)
	fetcher := explorationengine.NewUnifiedFetcher(explorationengine.UnifiedFetcherOptions{
		Crawler:   crawlClient,
		Settings:  func(ctx context.Context) crawl4ai.Settings { return settingsProvider(ctx) },
		Discovery: discovery,
		Robots:    explorationengine.NewHTTPRobotsGate(outbound.NewClient(10 * time.Second)),
	})

	bridge := explorationdelivery.NewItemsIngestBridge(store, itemsService)
	producer := explorationqueue.NewProducer(redisClient)
	publisher := explorationqueue.NewRedisEventPublisher(redisClient)

	runner := explorationengine.NewRunner(explorationengine.RunnerOptions{
		Store:          store,
		Fetcher:        fetcher,
		Planner:        planner,
		MemoryLearner:  learner,
		DeliveryBridge: bridge,
		QueueProducer:  producer,
		EventPublisher: publisher,
		Guardrails:     explorationengine.NewGuardrailEvaluator(),
	})

	handler := explorationapi.NewHandler(explorationapi.Deps{
		Auth:     authenticator,
		Store:    store,
		Runs:     runner,
		Delivery: bridge,
		Events:   explorationapi.NewRedisEventSource(redisClient),
	})
	corsPolicy := cors.New(cfg.CorsOrigin)
	gateway.Handle(httproute.ExplorationKey, func(w http.ResponseWriter, r *http.Request) {
		if corsPolicy.FinishOptions(w, r) {
			return
		}
		if r.Method == http.MethodOptions {
			gateway.Reject(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})
	log.Printf("api-go: exploration V2 REST + SSE routes registered (23 routes under %s)", httproute.ExplorationKey)
	return runner, nil
}

// wireExplorationWorker starts the two Exploration V2 BullMQ consumers
// (exploration-step + exploration-reflect) behind the shared BULLMQ_WORKERS_ENABLED
// gate. When the gate is off it returns (nil, nil) and claims nothing.
func wireExplorationWorker(cfg config.Config, redisClient *redis.Client, runner *explorationengine.Runner) (*explorationqueue.Runtime, error) {
	if !cfg.BullMQWorkersEnabled {
		log.Printf("api-go: exploration workers not started (BULLMQ_WORKERS_ENABLED=false)")
		return nil, nil
	}
	if redisClient == nil || runner == nil {
		return nil, fmt.Errorf("api-go: exploration workers require redis and a runner")
	}
	runtime, err := explorationqueue.NewRuntime(explorationqueue.RuntimeConfig{
		RedisClient: redisClient,
		Executor:    explorationStepExecutor{runner: runner},
		Logger:      log.Printf,
	})
	if err != nil {
		return nil, err
	}
	if err := runtime.Start(context.Background()); err != nil {
		_ = runtime.Close(context.Background())
		return nil, err
	}
	log.Printf("api-go: exploration workers started (exploration-step, exploration-reflect)")
	return runtime, nil
}

// explorationStepExecutor adapts engine.Runner's (StepTickResult, error) methods to
// the queue.StepExecutor error-only contract. This is the 4-line adapter the
// architecture calls for; neither engine nor queue needs to change.
type explorationStepExecutor struct{ runner *explorationengine.Runner }

// ExecuteStep advances one Observe→Plan→Act tick.
func (a explorationStepExecutor) ExecuteStep(ctx context.Context, orgID, runID string) error {
	_, err := a.runner.ExecuteStep(ctx, orgID, runID)
	return err
}

// ExecuteReflect runs the reflection/learning phase.
func (a explorationStepExecutor) ExecuteReflect(ctx context.Context, orgID, runID string) error {
	return a.runner.ExecuteReflect(ctx, orgID, runID)
}
