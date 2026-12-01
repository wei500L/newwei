"use client";

import { PlusOutlined } from "@ant-design/icons";
import { Alert, Button, Card, message, Table, Tabs, Tag } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useSession } from "next-auth/react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

import { KpiStrip, type KpiItem } from "@/components/kpi-strip";
import { PageHeader } from "@/components/page-header";
import { captureClientError } from "@/lib/client-telemetry";

import { BlueprintMemoryPanel } from "./blueprint-memory-panel";
import { fetchMissions } from "./exploration-api";
import {
  ACTIVE_RUN_STATUSES,
  ExplorationRunMode,
  ExplorationRunStatus,
  type CreateAdHocRunRequest,
  type ExplorationMissionDTO,
  type ExplorationRunDTO,
} from "./exploration.types";
import { MissionLauncherDrawer } from "./mission-launcher-drawer";
import { RunDetailDrawer } from "./run-detail-drawer";
import { type UseRunsDataResult, useRunsData } from "./use-exploration-api";

interface UseMissionsDataResult {
  missions: ExplorationMissionDTO[];
  loading: boolean;
  error: unknown;
  reload: () => void;
}

function useMissionsData(): UseMissionsDataResult {
  const [missions, setMissions] = useState<ExplorationMissionDTO[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const reload = useCallback(() => setReloadToken((token) => token + 1), []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchMissions()
      .then((response) => {
        if (!cancelled) setMissions(response.items);
      })
      .catch((requestError: unknown) => {
        if (cancelled) return;
        captureClientError("Failed to load exploration missions", requestError);
        setError(requestError);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [reloadToken]);

  return { missions, loading, error, reload };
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

function RunsTab({
  runsData,
  onOpenRun,
}: {
  runsData: UseRunsDataResult;
  onOpenRun: (runId: string) => void;
}) {
  const { t } = useTranslation();
  const columns: ColumnsType<ExplorationRunDTO> = [
    {
      title: t("exploration.runs.columns.id"),
      dataIndex: "id",
      key: "id",
      ellipsis: true,
      render: (value: string) => <span className="font-mono text-xs">{value}</span>,
    },
    {
      title: t("exploration.runs.columns.mode"),
      dataIndex: "mode",
      key: "mode",
      width: 120,
      render: (value: ExplorationRunMode) => <Tag>{t(`exploration.mode.${value}`)}</Tag>,
    },
    {
      title: t("exploration.runs.columns.status"),
      dataIndex: "status",
      key: "status",
      width: 150,
      render: (value: ExplorationRunStatus) => (
        <Tag color={RUN_STATUS_COLORS[value]}>{t(`exploration.status.${value}`)}</Tag>
      ),
    },
    {
      title: t("exploration.runs.columns.articles"),
      key: "articles",
      width: 140,
      render: (_value, record) => `${record.counters.articlesDelivered}/${record.counters.articlesFound}`,
    },
    {
      title: t("exploration.runs.columns.pages"),
      key: "pages",
      width: 110,
      render: (_value, record) => `${record.budgetUsage.pagesFetched}/${record.budgetGuardrails.maxPages}`,
    },
    {
      title: t("exploration.runs.columns.action"),
      key: "action",
      width: 110,
      render: (_value, record) => (
        <Button size="small" onClick={() => onOpenRun(record.id)}>
          {t("common.details")}
        </Button>
      ),
    },
  ];

  return (
    <div className="flex flex-col gap-3">
      {runsData.error ? (
        <Alert
          type="error"
          showIcon
          message={t("exploration.errors.loadFailed")}
          action={
            <Button size="small" onClick={runsData.reload}>
              {t("common.refresh")}
            </Button>
          }
        />
      ) : null}
      <Table<ExplorationRunDTO>
        size="small"
        rowKey="id"
        loading={runsData.loading}
        dataSource={runsData.runs}
        columns={columns}
        pagination={false}
        locale={{ emptyText: t("exploration.runs.empty") }}
      />
    </div>
  );
}

function MissionsTab({ onRun }: { onRun: (missionId: string) => void }) {
  const { t } = useTranslation();
  const missions = useMissionsData();
  const columns: ColumnsType<ExplorationMissionDTO> = [
    {
      title: t("exploration.missions.columns.goal"),
      dataIndex: "goalPrompt",
      key: "goalPrompt",
      ellipsis: true,
    },
    {
      title: t("exploration.missions.columns.active"),
      dataIndex: "isActive",
      key: "isActive",
      width: 120,
      render: (value: boolean) =>
        value ? <Tag color="green">{t("exploration.missions.active")}</Tag> : <Tag>{t("exploration.missions.inactive")}</Tag>,
    },
    {
      title: t("exploration.missions.columns.lastRun"),
      dataIndex: "lastRunId",
      key: "lastRunId",
      width: 200,
      render: (value: string | null) => (value ? <span className="font-mono text-xs">{value}</span> : "-"),
    },
    {
      title: t("exploration.missions.columns.action"),
      key: "action",
      width: 110,
      render: (_value, record) => (
        <Button size="small" onClick={() => onRun(record.id)}>
          {t("exploration.actions.run")}
        </Button>
      ),
    },
  ];

  return (
    <Table<ExplorationMissionDTO>
      size="small"
      rowKey="id"
      loading={missions.loading}
      dataSource={missions.missions}
      columns={columns}
      pagination={false}
      locale={{ emptyText: t("exploration.missions.empty") }}
    />
  );
}

/**
 * AI exploration console shell (`/admin/ops/exploration`).
 *
 * Replaces the legacy 2.7k-line frontier console with a goal-driven, AI-first
 * workspace: a KPI strip, three tabs (runs / missions / blueprint memory) and a
 * "New AI exploration" launcher. The run detail drawer streams the reasoning
 * timeline, frontier nodes and discovered articles.
 */
export function ExplorationConsole() {
  const { t } = useTranslation();
  const { data: session, status } = useSession();
  const permissions = session?.permissions ?? session?.user?.permissions ?? [];
  const canView = permissions.includes("crawl.read") || permissions.includes("crawl.write");
  const [messageApi, contextHolder] = message.useMessage();
  const runsData = useRunsData();
  const [launcherOpen, setLauncherOpen] = useState(false);
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  if (status === "loading") {
    return <Card loading className="content-card" />;
  }

  if (!canView) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader kicker={t("nav.groups.admin")} title={t("exploration.title")} />
        <Alert
          type="warning"
          showIcon
          message={t("settings.adminOnly.title")}
          description={t("settings.adminOnly.description")}
        />
      </div>
    );
  }

  const handleCreate = async (request: CreateAdHocRunRequest): Promise<void> => {
    setSubmitting(true);
    try {
      await runsData.createAdHocRun(request);
      messageApi.success(t("exploration.launcher.created"));
    } catch (error) {
      captureClientError("Failed to create exploration run", error);
      messageApi.error(t("common.operationFailed"));
    } finally {
      setSubmitting(false);
    }
  };

  const handleRunMission = (missionId: string): void => {
    void runsData
      .triggerMissionRun(missionId, { mode: ExplorationRunMode.Production })
      .then(() => messageApi.success(t("exploration.missions.runStarted")))
      .catch((error: unknown) => {
        captureClientError("Failed to trigger mission run", error);
        messageApi.error(t("common.operationFailed"));
      });
  };

  const activeRuns = runsData.runs.filter((run) => ACTIVE_RUN_STATUSES.has(run.status)).length;
  const deliveredArticles = runsData.runs.reduce((sum, run) => sum + run.counters.articlesDelivered, 0);
  const pagesFetched = runsData.runs.reduce((sum, run) => sum + run.budgetUsage.pagesFetched, 0);

  const kpiItems: KpiItem[] = [
    { key: "runs", label: t("exploration.kpi.totalRuns"), value: runsData.total },
    { key: "active", label: t("exploration.kpi.activeRuns"), value: activeRuns },
    { key: "delivered", label: t("exploration.kpi.deliveredArticles"), value: deliveredArticles },
    { key: "pages", label: t("exploration.kpi.pagesFetched"), value: pagesFetched },
  ];

  return (
    <div className="flex flex-col gap-6">
      {contextHolder}
      <PageHeader
        kicker={t("nav.groups.admin")}
        title={t("exploration.title")}
        description={t("exploration.subtitle")}
        actions={
          <>
            <Button onClick={runsData.reload} loading={runsData.loading}>
              {t("common.refresh")}
            </Button>
            <Button type="primary" icon={<PlusOutlined />} onClick={() => setLauncherOpen(true)}>
              {t("exploration.newRun")}
            </Button>
          </>
        }
      />

      <KpiStrip items={kpiItems} />

      <Tabs
        items={[
          {
            key: "runs",
            label: t("exploration.tabs.runs"),
            children: <RunsTab runsData={runsData} onOpenRun={setSelectedRunId} />,
          },
          {
            key: "missions",
            label: t("exploration.tabs.missions"),
            children: <MissionsTab onRun={handleRunMission} />,
          },
          {
            key: "blueprints",
            label: t("exploration.tabs.blueprints"),
            children: <BlueprintMemoryPanel />,
          },
        ]}
      />

      <MissionLauncherDrawer
        open={launcherOpen}
        onClose={() => setLauncherOpen(false)}
        onSubmit={handleCreate}
        submitting={submitting}
      />
      <RunDetailDrawer
        open={selectedRunId !== null}
        runId={selectedRunId}
        onClose={() => setSelectedRunId(null)}
      />
    </div>
  );
}
