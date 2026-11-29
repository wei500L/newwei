# 执行提示词 · EXPLORE-PREFILTER-001 · URL 规范化、DOM 链接簇摘要与中英双语启发式预筛

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-PREFILTER-001.md`

- **波次**：Wave 1B（与 `EXPLORE-CORE-001` 完全并行，零文件冲突）
- **前置**：无
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-prefilter -b codex/explore-prefilter origin/main`

## 目标

新建零数据库、零网络依赖的纯计算包 `apps/api-go/internal/exploration/extract`，彻底替代旧系统分散在 4 个包里的重复 URL/规则/打分副本（`crawlfrontiernode/discover.go` 1,867 行、`crawlfrontierllm/urlcanon.go`、`crawlfrontierruns/urlwhatwg.go`、`crawlstrategyruns/nodes.go`），并修复两大核心短板：
1. **双语能力缺失**：旧默认关键词全英文（`crawlprofile/config.go:22-31`），中文新闻站大量漏召回/误杀；
2. **上下文丢失**：旧提取器只给 LLM 裸 URL 列表，本包必须把整页几百条链接按 URL 路径模板与 DOM 区域压缩成 5–12 个结构化 `LinkCluster` + 页面正文密度/反爬摘要 `PageStructuralDigest`，大幅节省 Token 并提升 AI 规划准确率。

## 允许修改/新增的文件（严格边界）

仅新增 `apps/api-go/internal/exploration/extract/**`：
- `urlcanon.go`
- `scope.go`
- `freshness.go`
- `classifier.go`
- `challenge.go`
- `digest.go`
- `extract_test.go`

**禁止触碰**：不得修改仓库其他任何文件；本包严禁 import `database/sql`、`redis`、`crawlfrontier*` 或 `internal/exploration/domain`（保持纯标准库零依赖，Wave 2 由 `engine`/`planner` 适配）。

## 详细函数与结构体设计

### 1. `urlcanon.go`
- `type CanonicalURL struct { Raw, Canonical, Fingerprint, Scheme, Host, RegistrableDomain, Path string }`
- `func CanonicalizeURL(rawURL, baseURL string, queryAllowlist []string) (CanonicalURL, bool)`
  - 支持相对路径基于 `baseURL` 解析；仅允许 `http`/`https`；
  - host 小写、去掉默认端口（`:80`/`:443`）、去掉 fragment、合并多余斜杠、剥离常见追踪参数（`utm_*`、`fbclid`、`gclid`、`spm`、`from`、`share`、`ref`、`source` 等，若在 `queryAllowlist` 中则保留）并对剩余 query 按 key 排序；
  - 计算 `RegistrableDomain`（支持常见双后缀如 `.co.uk`/`.com.cn`/`.org.cn`/`.gov.cn`）；
  - 生成小写 hex SHA-256 `Fingerprint`。

### 2. `scope.go`
- `type ScopePolicy struct { SeedHost, DomainScope string; AllowedHosts, BlockedDomains, ExcludePatterns, QueryParamAllowlist []string }`
- `type ScopeVerdict struct { Allowed bool; RejectReason string }`
- `func CheckScope(canon CanonicalURL, policy ScopePolicy) ScopeVerdict`
  - 校验 `strict_hosts` vs `registrable_domain`、`AllowedHosts`（支持 `*.example.com`）、`BlockedDomains`；
  - 拦截非网页静态资源扩展名（`.jpg/.png/.webp/.gif/.svg/.css/.js/.pdf/.mp4/.mp3/.zip/.woff2`）；
  - 拦截明显非新闻工具路径（`/login`, `/signin`, `/register`, `/signup`, `/account`, `/privacy`, `/terms`, `/cookie`, `/contact`, `/about`, `/advertise`, `/subscribe`, `/cart`, `/checkout`, `/wp-admin`, `/cdn-cgi/` 等）以及用户自定义 `ExcludePatterns`（支持子串或编译缓存正则）。

### 3. `freshness.go`
- `type FreshnessResult struct { Score float64; DetectedAt *time.Time; Bucket string }`（`Bucket`: `breaking_24h` | `recent_72h` | `week` | `month` | `stale` | `unknown`）
- `func EstimateFreshness(urlPath, linkText string, now time.Time, windowHours int) FreshnessResult`
  - 从 URL 路径提取 `/YYYY/MM/DD/`、`YYYY-MM-DD`、`YYYYMMDD`；从文本提取中文日期 `YYYY年MM月DD日`、相对时间（`刚刚`/`分钟前`/`小时前`/`今天`/`just now`/`mins ago`/`hours ago`/`today`）；
  - 按 `windowHours`（默认 72）做平滑衰减打分，缺失时间返回中性先验 `0.45` + `Bucket: "unknown"`（不直接判死刑）。

### 4. `classifier.go`
- `type HeuristicRules struct { PriorityKeywords, DenyKeywords, ArticlePatterns, HubPatterns []string; FreshnessWindowHours int }`
- `type CandidateInput struct { Canon CanonicalURL; LinkText, Title, SectionHint string; Now time.Time }`
- `type ScoredCandidate struct { Canon CanonicalURL; LinkText, InferredKind string; HeuristicScore, FreshnessScore float64; MatchedSignals []string }`
- `func ScoreCandidate(input CandidateInput, rules HeuristicRules) ScoredCandidate`
  - 内置**中英双语**新闻信号词表（如 `breaking/latest/exclusive/world/economy/politics/live` + `要闻/时政/财经/国际/快讯/深度/滚动/突发/独家/专题/评论`）与双语噪声词表（如 `privacy/terms/podcast/newsletter/login` + `关于我们/联系我们/隐私政策/免责声明/用户协议/登录/注册/广告合作/客户端下载/招聘`）；
  - 结合路径段数、slug/数字文章 ID 特征（如 `/2026/11/29/slug-123`、`/article/12345`、`/content_123456.html`）、锚文本长度（中英文均按有效语义长度折算）推断 `InferredKind`（`article` | `list` | `hub` | `feed` | `unknown`），输出 `[0, 1]` 分数与 `MatchedSignals`。

### 5. `challenge.go`
- `type ChallengeVerdict struct { Detected bool; Reason string }`
- `func DetectChallenge(statusCode int, title, markdown, htmlSnippet string) ChallengeVerdict`
  - 识别 403/429/503 反爬拦截、Cloudflare Turnstile / `Just a moment...` / `Attention Required`、Akamai/PerimeterX/DataDome 验证码、极短空壳 JS 跳转页。

### 6. `digest.go`
- `type RawLink struct { Href, Text, Title, Group, SectionHint string }`
- `type RawPageInput struct { URL, FinalURL, Title, Markdown, HTMLSnippet string; StatusCode int; Links []RawLink; Now time.Time }`
- `type LinkCluster struct { ClusterKey, PathTemplate, InferredKind string; TotalCount int; AvgHeuristicScore, AvgFreshnessScore float64; TopSamples []ScoredCandidate; AllCandidates []ScoredCandidate }`
- `type PageStructuralDigest struct { CanonicalURL, Title, DetectedLanguage string; PlainTextChars, LinkCount int; LinkDensity float64; LikelyPageKind string; Challenge ChallengeVerdict; Clusters []LinkCluster; DroppedByReason map[string]int }`
- `func BuildPageDigest(input RawPageInput, scope ScopePolicy, rules HeuristicRules) PageStructuralDigest`
  - 计算剥离 Markdown 链接后的 `PlainTextChars` 与 `LinkDensity`（用于区分列表页与正文页）；
  - 检测主要语言（`zh` / `en` / `mixed` / `unknown`，按 CJK rune 比例快速判定）；
  - 过滤并去重所有链接（按 `Canon.Fingerprint` 保留最高分候选），生成 URL 路径模板（把日期、长数字 ID、长 slug 替换为 `{date}` / `{id}` / `{slug}`，例如 `/world/{date}/{slug}`），按 `(Host, PathTemplate)` 聚合成 `LinkCluster`，按综合得分排序并截取每簇 Top 5 样例放 `TopSamples`（完整候选放 `AllCandidates`）。

## 单元测试要求（`extract_test.go`）
必须构造真实场景用例：
1. 追踪参数与重复斜杠规范化（同文章不同 `utm_source` 指纹一致）；
2. 英文大站（Reuters/BBC 路径样式）与中文媒体站（新华/财新/36氪路径与中文锚文本）分别正确区分 `article` / `hub` / `list`；
3. 中文日期与相对时间（`2026年11月29日`、`2小时前`）正确产出高新鲜度分；
4. Cloudflare / 403 / CAPTCHA 挑战页准确命中 `DetectChallenge`；
5. 200 条混合链接页面经 `BuildPageDigest` 后正确压缩为少量高内聚 `LinkCluster`，且工具/跨站链接准确计入 `DroppedByReason`。

## 交付检查
- `gofmt -w` 格式化全部新建文件；零外部/旧包依赖；推 Ready PR 并填写 `tasks/EXPLORE-PREFILTER-001.md` 交付记录。
