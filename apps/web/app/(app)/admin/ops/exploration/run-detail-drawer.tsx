"use client";

import { Alert, Button, Descriptions, Drawer, Progress, Space, Spin, Tabs, Tag } from "antd";
import { useTranslation } from "react-i18next";

import { captureClientError } from "@/lib/client-telemetry";

import { AiReasoningTimeline } from "./ai-reasoning-timeline";
import { DiscoveredArticlesTab } from "./discovered-articles-tab";
import {
  ACTIVE_RUN_STATUSES,
  ExplorationRunStatus,
  TERMINAL_RUN_STATUSES,
} from "./exploration.types";
import { RunFrontierNodesPanel } from "./run-frontier-nodes-panel";
import { useRunDetail } from "./use-exploration-api";
import { useRunStream } from "./use-run-stream";

export interface RunDetailDrawerProps {
  open: boolean;
  runId: string | null;
  onClose: () => void;
}

const RUN_STATUS_COLORS: Record<ExplorationRunStatus, string> = {
  [ExplorationRunStatus.Pending]: "default",
  [ExplorationRunStatus.Planning]: "blue",
  [ExplorationRunStatus.Exploring]: "processing",
  [ExplorationRunStatus.Reflecting]: "purple",
  [ExplorationRunStatus.Completed]: "green",
  [ExplorationRunStatus.Failed]: "red",
  [ExplorationRunStatus.Canceled]: "default",
  [ExplorationRunStatus.BudgetExhausted]: "orange",
  [ExplorationRunStatus.Paused]: "gold",
};

function budgetPercent(used: number, max: number): number {
  if (max <= 0) return 0;
  return Math.min(100, Math.round((used / max) * 100));
}

/**
 * Run detail drawer: live budget bar, control buttons (pause / resume / cancel
 * / retry failed) and the three reasoning tabs (timeline, frontier nodes,
 * discovered articles). Renders streaming updates from `useRunStream` on top of
 * the initial REST snapshot.
 */
export function RunDetailDrawer({ open, runId, onClose }: RunDetailDrawerProps) {
  const { t } = useTranslation();
  const data = useRunDetail(open ? runId : null);
  useRunStream(open ? runId : null, {
    onStep: data.appendStep,
    onState: data.applyState,
    onDone: data.reload,
    onDisconnect: data.reload,
  });

  const detail = data.detail;
  const status = detail?.status;

  const runAction = (action: () => Promise<unknown>): void => {
    void action().catch((error: unknown) => {
      captureClientError("Exploration run action failed", error);
    });
  };

  const controls = detail ? (
    <Space wrap>
      <Button
        disabled={!ACTIVE_RUN_STATUSES.has(detail.status)}
        onClick={() => runAction(data.pause)}
      >
        {t("exploration.actions.pause")}
      </Button>
      <Button
        disabled={detail.status !== ExplorationRunStatus.Paused}
        onClick={() => runAction(data.resume)}
      >
        {t("exploration.actions.resume")}
      </Button>
      <Button
        danger
        disabled={TERMINAL_RUN_STATUSES.has(detail.status)}
        onClick={() => runAction(data.cancel)}
      >
        {t("exploration.actions.cancel")}
      </Button>
      <Button onClick={() => runAction(data.retryFailed)}>
        {t("exploration.actions.retryFailed")}
      </Button>
    </Space>
  ) : null;

  const header = (
    <div className="flex items-center gap-2">
      <span>{t("exploration.runDetail.title")}</span>
      {status ? <Tag color={RUN_STATUS_COLORS[status]}>{t(`exploration.status.${status}`)}</Tag> : null}
    </div>
  );

  return (
    <Drawer open={open} onClose={onClose} width={880} title={header}>
      {data.loading && !detail ? (
        <div className="flex min-h-[30vh] items-center justify-center">
          <Spin size="large" />
        </div>
      ) : data.error ? (
        <Alert
          type="error"
          showIcon
          message={t("exploration.errors.loadFailed")}
          action={
            <Button size="small" onClick={data.reload}>
              {t("common.refresh")}
            </Button>
          }
        />
      ) : detail ? (
        <div className="flex flex-col gap-4">
          {detail.status === ExplorationRunStatus.BudgetExhausted ? (
            <Alert
              type="warning"
              showIcon
              message={t("exploration.status.budgetExhaustedTitle")}
              description={t("exploration.status.budgetExhaustedDescription")}
            />
          ) : null}

          <Descriptions size="small" column={2} bordered>
            <Descriptions.Item label={t("exploration.runDetail.mode")} span={1}>
              {t(`exploration.mode.${detail.mode}`)}
            </Descriptions.Item>
            <Descriptions.Item label={t("exploration.runDetail.status")} span={1}>
              {status ? t(`exploration.status.${status}`) : "-"}
            </Descriptions.Item>
            <Descriptions.Item label={t("exploration.runDetail.goal")} span={2}>
              {detail.goalPrompt ?? "-"}
            </Descriptions.Item>
            <Descriptions.Item label={t("exploration.runDetail.stopReason")} span={2}>
              {detail.stopReason ?? "-"}
            </Descriptions.Item>
          </Descriptions>

          <div className="flex flex-col gap-2">
            <div className="flex flex-col gap-1">
              <span className="text-xs text-muted-foreground">{t("exploration.runDetail.budget.pages")}</span>
              <Progress
                percent={budgetPercent(detail.budgetUsage.pagesFetched, detail.budgetGuardrails.maxPages)}
                format={() => `${detail.budgetUsage.pagesFetched}/${detail.budgetGuardrails.maxPages}`}
              />
            </div>
            <div className="flex flex-col gap-1">
              <span className="text-xs text-muted-foreground">{t("exploration.runDetail.budget.llmCalls")}</span>
              <Progress
                percent={budgetPercent(detail.budgetUsage.llmCallsUsed, detail.budgetGuardrails.maxLlmCalls)}
                format={() => `${detail.budgetUsage.llmCallsUsed}/${detail.budgetGuardrails.maxLlmCalls}`}
              />
            </div>
            <div className="flex flex-col gap-1">
              <span className="text-xs text-muted-foreground">{t("exploration.runDetail.budget.tokens")}</span>
              <Progress
                percent={budgetPercent(detail.budgetUsage.tokensUsed, detail.budgetGuardrails.maxTokens)}
                format={() => `${detail.budgetUsage.tokensUsed}/${detail.budgetGuardrails.maxTokens}`}
              />
            </div>
          </div>

          {controls}

          <Tabs
            items={[
              {
                key: "reasoning",
                label: t("exploration.runDetail.tabs.reasoning"),
                children: <AiReasoningTimeline steps={data.steps} />,
              },
              {
                key: "nodes",
                label: t("exploration.runDetail.tabs.nodes"),
                children: <RunFrontierNodesPanel nodes={data.nodes} />,
              },
              {
                key: "articles",
                label: t("exploration.runDetail.tabs.articles"),
                children: (
                  <DiscoveredArticlesTab
                    nodes={data.nodes}
                    onDeliver={data.deliver}
                    onError={(error) => captureClientError("Deliver article failed", error)}
                  />
                ),
              },
            ]}
          />
        </div>
      ) : null}
    </Drawer>
  );
}
