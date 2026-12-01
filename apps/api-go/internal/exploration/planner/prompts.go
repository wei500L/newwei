package planner

import (
	"encoding/json"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/litellmcompat"
	"github.com/wei500L/newwei/apps/api-go/internal/llmlogs"
)

// plannerCallMetadata is the ordered metadata attached to every planning and
// reflection model call. The same members are serialized into the request body
// and the llmrequestlogs row so a run or node can be traced back from the log.
type plannerCallMetadata struct {
	orgID   string
	feature string
	runID   string
	nodeID  string
}

type plannerCallMetadataJSON struct {
	OrgID   string `json:"orgId"`
	Feature string `json:"feature"`
	RunID   string `json:"runId,omitempty"`
	NodeID  string `json:"nodeId,omitempty"`
}

// JSONValue returns the ordered request metadata object sent upstream.
func (m plannerCallMetadata) JSONValue() any {
	return plannerCallMetadataJSON{
		OrgID:   m.orgID,
		Feature: m.feature,
		RunID:   m.runID,
		NodeID:  m.nodeID,
	}
}

// LogFields returns the request-log metadata members in a stable order.
func (m plannerCallMetadata) LogFields() []llmlogs.ModelRequestMetadataField {
	fields := []llmlogs.ModelRequestMetadataField{
		textMetadataField("orgId", m.orgID),
		textMetadataField("feature", m.feature),
	}
	if m.runID != "" {
		fields = append(fields, textMetadataField("runId", m.runID))
	}
	if m.nodeID != "" {
		fields = append(fields, textMetadataField("nodeId", m.nodeID))
	}
	return fields
}

func textMetadataField(key, value string) llmlogs.ModelRequestMetadataField {
	copied := value
	return llmlogs.ModelRequestMetadataField{Key: key, Text: &copied}
}

// planPromptInput is the compact, token-frugal view of a plan request. Raw link
// dumps are deliberately excluded: the planner reasons over the top clusters and
// a handful of representative samples.
type planPromptInput struct {
	Goal            string                 `json:"goal"`
	Keywords        []string               `json:"keywords,omitempty"`
	PageURL         string                 `json:"pageUrl"`
	Depth           int                    `json:"depth"`
	Language        string                 `json:"language,omitempty"`
	PageKind        string                 `json:"pageKind,omitempty"`
	PlainTextChars  int                    `json:"plainTextChars"`
	LinkCount       int                    `json:"linkCount"`
	LinkDensity     float64                `json:"linkDensity"`
	Challenge       bool                   `json:"challengeDetected"`
	ChallengeReason string                 `json:"challengeReason,omitempty"`
	RemainingBudget domain.BudgetRemaining `json:"remainingBudget"`
	Clusters        []planPromptCluster    `json:"clusters"`
}

type planPromptCluster struct {
	ClusterKey   string             `json:"clusterKey"`
	PathTemplate string             `json:"pathTemplate,omitempty"`
	Kind         string             `json:"inferredKind"`
	TotalCount   int                `json:"totalCount"`
	Heuristic    float64            `json:"avgHeuristicScore"`
	Freshness    float64            `json:"avgFreshnessScore"`
	Samples      []planPromptSample `json:"samples,omitempty"`
}

type planPromptSample struct {
	URL       string  `json:"url"`
	Text      string  `json:"text,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	Score     float64 `json:"score"`
	Freshness float64 `json:"freshness"`
}

// reflectPromptInput is the compact view of the run evidence a reflection call
// sees. Delivered/rejected article lists and failed URLs are capped so a large
// run cannot blow the prompt budget.
type reflectPromptInput struct {
	MatchHost         string                  `json:"matchHost,omitempty"`
	BlueprintID       string                  `json:"blueprintId,omitempty"`
	CurrentConfig     domain.BlueprintConfig  `json:"currentConfig"`
	PagesFetched      int                     `json:"pagesFetched"`
	ArticlesFound     int                     `json:"articlesFound"`
	ArticlesDelivered int                     `json:"articlesDelivered"`
	ArticlesRejected  int                     `json:"articlesRejected"`
	FailedNodes       int                     `json:"failedNodes"`
	ErrorRate         float64                 `json:"errorRate"`
	ChallengeRate     float64                 `json:"challengeRate"`
	AvgQualityScore   float64                 `json:"averageQualityScore"`
	ClusterHitRates   []domain.ClusterHitRate `json:"clusterHitRates,omitempty"`
	DeliveredArticles []planPromptArticle     `json:"deliveredArticles,omitempty"`
	RejectedArticles  []planPromptArticle     `json:"rejectedArticles,omitempty"`
	FailedNodeURLs    []string                `json:"failedNodeUrls,omitempty"`
}

type planPromptArticle struct {
	URL          string  `json:"url"`
	Title        string  `json:"title,omitempty"`
	QualityScore float64 `json:"qualityScore"`
}

const (
	maxPromptSamplesPerCluster = 3
	maxPromptDeliveredArticles = 8
	maxPromptFailedURLs        = 10
)

const planSystemPrompt = "You are the exploration planning officer of a news discovery engine. " +
	"Input is a compressed page digest: link clusters, per-cluster heuristic and freshness scores, " +
	"body text size, link density and anti-bot signals, plus the mission goal and remaining budget. " +
	"Pick one run-level strategy action and a decision for each cluster. Only reference URLs that appear " +
	"in the provided samples; never invent URLs. Output strict JSON that matches the schema, with no prose " +
	"and no code fences.\n" +
	"你是新闻发现引擎的上下文感知探索规划官。输入是压缩后的页面摘要：链接簇、簇级启发式分与新鲜度分、" +
	"正文字数、链接密度与反爬信号，以及任务目标和剩余预算。请给出一个运行级策略动作与每个簇的决策。" +
	"只能引用样本中出现的 URL，不得臆造。只输出严格 JSON，不要任何解释或代码块。"

const reflectSystemPrompt = "You are the blueprint memory learner of a news discovery engine. " +
	"Input is the measured outcome of one exploration run: delivered/rejected article samples with quality " +
	"scores, failed node URLs and per-cluster hit rates, together with the current site blueprint config. " +
	"Propose a narrow, evidence-backed blueprint config patch that improves future runs. Only use the " +
	"strongly typed config fields. Never propose executable code, credentials, request headers or any " +
	"model-extraction configuration. Output strict JSON that matches the schema, with no prose and no code fences.\n" +
	"你是新闻发现引擎的蓝图记忆学习器。输入是一次探索运行的真实结果：达标/被拒文章样本及质量分、" +
	"失败节点 URL、各簇命中率，以及当前站点蓝图配置。请提出一个基于证据的、最小范围的蓝图配置补丁以改进后续运行。" +
	"只能使用强类型配置字段，绝不能提出可执行代码、凭证、请求头或任何模型提取配置。只输出严格 JSON，不要解释或代码块。"

// BuildPlanMessages renders the system and user messages for one plan call. The
// user message is compact JSON so the prompt stays predictable and cheap.
func BuildPlanMessages(req domain.PlanStepRequest) []litellmcompat.Message {
	input := planPromptInput{
		Goal:            req.GoalPrompt,
		Keywords:        req.TopicKeywords,
		PageURL:         req.PageURL,
		Depth:           req.Depth,
		Language:        req.Digest.DetectedLanguage,
		PageKind:        string(req.Digest.LikelyPageKind),
		PlainTextChars:  req.Digest.PlainTextChars,
		LinkCount:       req.Digest.LinkCount,
		LinkDensity:     req.Digest.LinkDensity,
		Challenge:       req.Digest.ChallengeDetected,
		ChallengeReason: req.Digest.ChallengeReason,
		RemainingBudget: req.RemainingBudget,
	}
	for _, cluster := range req.Digest.Clusters {
		item := planPromptCluster{
			ClusterKey:   cluster.ClusterKey,
			PathTemplate: cluster.PathTemplate,
			Kind:         string(cluster.InferredKind),
			TotalCount:   cluster.TotalCount,
			Heuristic:    cluster.AvgHeuristicScore,
			Freshness:    cluster.AvgFreshnessScore,
		}
		for index, sample := range cluster.Samples {
			if index >= maxPromptSamplesPerCluster {
				break
			}
			item.Samples = append(item.Samples, planPromptSample{
				URL:       sample.URL,
				Text:      sample.LinkText,
				Kind:      string(sample.InferredKind),
				Score:     sample.HeuristicScore,
				Freshness: sample.FreshnessScore,
			})
		}
		input.Clusters = append(input.Clusters, item)
	}
	payload, _ := json.Marshal(input)
	return []litellmcompat.Message{
		{Role: "system", Content: planSystemPrompt},
		{Role: "user", Content: string(payload)},
	}
}

// BuildReflectMessages renders the system and user messages for one reflection
// call that proposes a blueprint patch.
func BuildReflectMessages(req domain.ReflectRequest) []litellmcompat.Message {
	input := reflectPromptInput{
		CurrentConfig:     req.CurrentConfig,
		PagesFetched:      req.Evidence.PagesFetched,
		ArticlesFound:     req.Evidence.ArticlesFound,
		ArticlesDelivered: req.Evidence.ArticlesDelivered,
		ArticlesRejected:  req.Evidence.ArticlesRejected,
		FailedNodes:       req.Evidence.FailedNodes,
		ErrorRate:         req.Evidence.ErrorRate,
		ChallengeRate:     req.Evidence.ChallengeRate,
		AvgQualityScore:   req.Evidence.AvgQualityScore,
		ClusterHitRates:   req.Evidence.ClusterHitRates,
	}
	if req.Blueprint != nil {
		input.MatchHost = req.Blueprint.MatchHost
		input.BlueprintID = req.Blueprint.ID
	} else {
		input.MatchHost = req.CurrentConfig.MatchHost
	}
	delivered := 0
	for _, article := range req.Evidence.DeliveredArticles {
		if delivered >= maxPromptDeliveredArticles {
			break
		}
		if article.Delivered {
			input.DeliveredArticles = append(input.DeliveredArticles, planPromptArticle{
				URL:          article.URL,
				Title:        article.Title,
				QualityScore: article.QualityScore,
			})
			delivered++
		} else {
			input.RejectedArticles = append(input.RejectedArticles, planPromptArticle{
				URL:          article.URL,
				Title:        article.Title,
				QualityScore: article.QualityScore,
			})
		}
	}
	failed := 0
	for _, url := range req.Evidence.FailedNodeURLs {
		if failed >= maxPromptFailedURLs {
			break
		}
		input.FailedNodeURLs = append(input.FailedNodeURLs, url)
		failed++
	}
	payload, _ := json.Marshal(input)
	return []litellmcompat.Message{
		{Role: "system", Content: reflectSystemPrompt},
		{Role: "user", Content: string(payload)},
	}
}
