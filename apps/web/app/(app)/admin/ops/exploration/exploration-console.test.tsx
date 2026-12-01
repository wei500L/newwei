import { fireEvent, screen, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "@/test/render";

import { ExplorationConsole } from "./exploration-console";
import {
  ExplorationDecisionSource,
  ExplorationDomainScope,
  ExplorationNodeKind,
  ExplorationNodeStatus,
  ExplorationRobotsPolicy,
  ExplorationRunMode,
  ExplorationRunStatus,
  ExplorationStepPhase,
  ExplorationStrategyAction,
  type BudgetGuardrailsDTO,
  type BudgetUsageDTO,
  type CreateAdHocRunRequest,
  type DeliveryPolicyDTO,
  type ExplorationNodeDTO,
  type ExplorationRunDTO,
  type ExplorationRunDetailDTO,
  type ExplorationStepDTO,
  type RunCountersDTO,
} from "./exploration.types";

const apiMock = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  patch: vi.fn(),
  delete: vi.fn(),
}));

const sessionState = vi.hoisted(() => ({
  status: "authenticated" as string,
  permissions: ["crawl.read", "crawl.write"] as string[],
}));

vi.mock("next-auth/react", () => ({
  useSession: () => ({
    status: sessionState.status,
    data: {
      accessToken: "token",
      permissions: sessionState.permissions,
      user: {
        id: "user-1",
        permissions: sessionState.permissions,
        globalRoles: [],
      },
    },
  }),
}));

vi.mock("next/link", () => ({
  default: ({ href, children }: { href: string; children?: ReactNode }) =>
    createElement("a", { href }, children),
}));

vi.mock("@/lib/api-client", () => ({
  createApiClient: () => ({
    get: (...args: unknown[]) => apiMock.get(...args),
    post: (...args: unknown[]) => apiMock.post(...args),
    patch: (...args: unknown[]) => apiMock.patch(...args),
    delete: (...args: unknown[]) => apiMock.delete(...args),
  }),
}));

vi.mock("@/lib/client-telemetry", () => ({
  captureClientError: vi.fn(),
}));

const BUDGET_GUARDRAILS: BudgetGuardrailsDTO = {
  maxPages: 40,
  maxDepth: 3,
  maxLlmCalls: 12,
  maxTokens: 40000,
  maxZeroYieldBatches: 3,
  maxConcurrency: 3,
  timeBudgetSeconds: 300,
  domainScope: ExplorationDomainScope.RegistrableDomain,
  robotsPolicy: ExplorationRobotsPolicy.Respect,
  freshnessWindowHours: 72,
};

const DELIVERY_POLICY: DeliveryPolicyDTO = {
  autoIngestToItems: true,
  minArticleQualityScore: 0.55,
  minContentChars: 200,
  requireTitle: true,
  newsSourceId: null,
};

const BUDGET_USAGE: BudgetUsageDTO = {
  pagesFetched: 40,
  llmCallsUsed: 12,
  tokensUsed: 40000,
  zeroYieldBatches: 3,
  elapsedSeconds: 322,
};

const COUNTERS: RunCountersDTO = {
  totalNodes: 12,
  queuedNodes: 0,
  completedNodes: 10,
  failedNodes: 2,
  skippedNodes: 0,
  articlesFound: 5,
  articlesDelivered: 2,
  articlesRejected: 1,
};

function makeRun(overrides: Partial<ExplorationRunDTO>): ExplorationRunDTO {
  return {
    id: "run-1",
    missionId: null,
    mode: ExplorationRunMode.Production,
    status: ExplorationRunStatus.Exploring,
    stopReason: null,
    goalPrompt: "Find AI chip news",
    seedUrls: ["https://news.example.com"],
    budgetGuardrails: BUDGET_GUARDRAILS,
    deliveryPolicy: DELIVERY_POLICY,
    budgetUsage: BUDGET_USAGE,
    counters: COUNTERS,
    createdAt: "2026-11-30T10:00:00.000Z",
    updatedAt: "2026-11-30T10:05:00.000Z",
    startedAt: "2026-11-30T10:00:00.000Z",
    finishedAt: null,
    ...overrides,
  };
}

const STEPS: ExplorationStepDTO[] = [
  {
    id: "step-1",
    runId: "run-1",
    sequence: 1,
    phase: ExplorationStepPhase.Observe,
    action: null,
    decisionSource: ExplorationDecisionSource.Ai,
    rationale: "Observed the homepage and found a dense article cluster.",
    tokensUsed: 120,
    latencyMs: 840,
    createdAt: "2026-11-30T10:00:10.000Z",
  },
  {
    id: "step-2",
    runId: "run-1",
    sequence: 2,
    phase: ExplorationStepPhase.Plan,
    action: ExplorationStrategyAction.FocusArticles,
    decisionSource: ExplorationDecisionSource.Ai,
    rationale: "Decided to focus on the article cluster to maximize yield.",
    tokensUsed: 210,
    latencyMs: 1200,
    createdAt: "2026-11-30T10:00:20.000Z",
  },
];

const NODES: ExplorationNodeDTO[] = [
  {
    id: "node-article",
    runId: "run-1",
    parentId: null,
    kind: ExplorationNodeKind.Article,
    status: ExplorationNodeStatus.Completed,
    url: "https://news.example.com/a/1",
    title: "AI chip breakthrough",
    depth: 2,
    decisionSource: ExplorationDecisionSource.Ai,
    confidence: 0.82,
    clusterLabel: "articles",
    isProblem: false,
    errorKind: null,
    httpStatus: 200,
    deliveredItemId: null,
    qualityScore: 0.78,
    discoveredAt: "2026-11-30T10:01:00.000Z",
  },
];

interface RunsApiOptions {
  runs: ExplorationRunDTO[];
  detailById: Record<string, ExplorationRunDetailDTO>;
  steps?: ExplorationStepDTO[];
  nodes?: ExplorationNodeDTO[];
}

function mockRunsApi(options: RunsApiOptions): void {
  apiMock.get.mockImplementation((url: string) => {
    if (url === "admin/exploration/runs") {
      return Promise.resolve({ data: { items: options.runs, total: options.runs.length } });
    }
    if (url.endsWith("/steps")) {
      return Promise.resolve({ data: { items: options.steps ?? [] } });
    }
    if (url.endsWith("/nodes")) {
      const nodes = options.nodes ?? [];
      return Promise.resolve({ data: { items: nodes, total: nodes.length } });
    }
    if (url.startsWith("admin/exploration/runs/")) {
      const id = url.split("/").slice(-1)[0] ?? "";
      const detail = options.detailById[id] ?? options.runs[0];
      return Promise.resolve({ data: detail });
    }
    return Promise.resolve({ data: { items: [] } });
  });
}

describe("ExplorationConsole", () => {
  beforeEach(() => {
    apiMock.get.mockReset();
    apiMock.post.mockReset();
    apiMock.patch.mockReset();
    apiMock.delete.mockReset();
  });

  it("defaults auto-ingest on and issues a dry run", async () => {
    mockRunsApi({ runs: [], detailById: {} });
    apiMock.post.mockImplementation((url: string, body?: unknown) => {
      if (url === "admin/exploration/runs") {
        const mode = (body as CreateAdHocRunRequest).mode;
        return Promise.resolve({ data: makeRun({ id: "run-new-dry", mode }) });
      }
      return Promise.resolve({ data: {} });
    });

    renderWithProviders(<ExplorationConsole />);
    await screen.findByText("AI Exploration");

    fireEvent.click(screen.getByRole("button", { name: /new ai exploration/i }));

    const autoSwitch = await screen.findByRole("switch", { name: /automatically ingest/i });
    expect(autoSwitch).toBeChecked();

    fireEvent.change(screen.getByPlaceholderText("One URL per line"), {
      target: { value: "https://news.example.com\nhttps://tech.example.com" },
    });
    fireEvent.change(screen.getByPlaceholderText(/describe what to find/i), {
      target: { value: "Find AI chip news" },
    });

    fireEvent.click(screen.getByRole("button", { name: /dry run/i }));

    await waitFor(() => {
      const call = apiMock.post.mock.calls.find(([url]) => url === "admin/exploration/runs");
      expect(call).toBeTruthy();
    });
    const dryRunCall = apiMock.post.mock.calls.find(([url]) => url === "admin/exploration/runs");
    const dryRunBody = dryRunCall?.[1] as CreateAdHocRunRequest;
    expect(dryRunBody.mode).toBe(ExplorationRunMode.DryRun);
    expect(dryRunBody.deliveryPolicy?.autoIngestToItems).toBe(true);
    expect(dryRunBody.seedUrls).toEqual(["https://news.example.com", "https://tech.example.com"]);
  });

  it("starts a production run", async () => {
    mockRunsApi({ runs: [], detailById: {} });
    apiMock.post.mockImplementation((url: string, body?: unknown) => {
      if (url === "admin/exploration/runs") {
        const mode = (body as CreateAdHocRunRequest).mode;
        return Promise.resolve({ data: makeRun({ id: "run-new-prod", mode }) });
      }
      return Promise.resolve({ data: {} });
    });

    renderWithProviders(<ExplorationConsole />);
    await screen.findByText("AI Exploration");

    fireEvent.click(screen.getByRole("button", { name: /new ai exploration/i }));
    await screen.findByRole("switch", { name: /automatically ingest/i });

    fireEvent.change(screen.getByPlaceholderText("One URL per line"), {
      target: { value: "https://news.example.com" },
    });
    fireEvent.change(screen.getByPlaceholderText(/describe what to find/i), {
      target: { value: "Find AI chip news" },
    });

    fireEvent.click(screen.getByRole("button", { name: /start exploration/i }));

    await waitFor(() => {
      const productionCall = apiMock.post.mock.calls.find(
        ([url, body]) =>
          url === "admin/exploration/runs" &&
          (body as CreateAdHocRunRequest).mode === ExplorationRunMode.Production,
      );
      expect(productionCall).toBeTruthy();
    });
  });

  it("shows the reasoning timeline and budget-exhausted state for a run", async () => {
    const exhausted = makeRun({
      id: "run-1",
      status: ExplorationRunStatus.BudgetExhausted,
      stopReason: "max_pages",
    });
    mockRunsApi({
      runs: [exhausted],
      detailById: { "run-1": { ...exhausted, lastError: null } },
      steps: STEPS,
      nodes: NODES,
    });

    renderWithProviders(<ExplorationConsole />);
    await screen.findByText("run-1");

    fireEvent.click(screen.getAllByRole("button", { name: /details/i })[0]!);

    await screen.findByText(/decided to focus on the article cluster/i);
    expect(screen.getAllByText(/budget exhausted/i).length).toBeGreaterThan(0);
  });

  it("pauses and cancels a run and delivers an article manually", async () => {
    const active = makeRun({ id: "run-active", status: ExplorationRunStatus.Exploring });
    mockRunsApi({
      runs: [active],
      detailById: { "run-active": { ...active, lastError: null } },
      steps: STEPS,
      nodes: NODES,
    });
    apiMock.post.mockImplementation((url: string) => {
      if (url.endsWith("/pause")) {
        return Promise.resolve({ data: makeRun({ id: "run-active", status: ExplorationRunStatus.Paused }) });
      }
      if (url.endsWith("/cancel")) {
        return Promise.resolve({ data: makeRun({ id: "run-active", status: ExplorationRunStatus.Canceled }) });
      }
      if (url.includes("/deliver")) {
        return Promise.resolve({
          data: {
            nodeId: "node-article",
            delivered: true,
            alreadyExists: false,
            itemId: "item-1",
            qualityScore: 0.78,
            rejectReasons: [],
          },
        });
      }
      return Promise.resolve({ data: {} });
    });

    renderWithProviders(<ExplorationConsole />);
    await screen.findByText("run-active");

    fireEvent.click(screen.getAllByRole("button", { name: /details/i })[0]!);
    await screen.findByRole("button", { name: /pause/i });

    fireEvent.click(screen.getByRole("button", { name: /pause/i }));
    await waitFor(() =>
      expect(apiMock.post).toHaveBeenCalledWith("admin/exploration/runs/run-active/pause"),
    );

    fireEvent.click(screen.getByRole("button", { name: /cancel run/i }));
    await waitFor(() =>
      expect(apiMock.post).toHaveBeenCalledWith("admin/exploration/runs/run-active/cancel"),
    );

    fireEvent.click(screen.getByRole("tab", { name: /discovered articles/i }));
    const deliverButtons = await screen.findAllByRole("button", { name: /deliver manually/i });
    fireEvent.click(deliverButtons[0]!);
    await waitFor(() =>
      expect(apiMock.post).toHaveBeenCalledWith("admin/exploration/nodes/node-article/deliver"),
    );
  });
});
