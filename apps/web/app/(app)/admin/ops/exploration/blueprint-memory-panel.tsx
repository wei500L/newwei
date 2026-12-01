"use client";

import { Alert, Button, Drawer, Progress, Space, Spin, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { SectionHeader } from "@/components/section-header";
import { captureClientError } from "@/lib/client-telemetry";

import {
  ExplorationBlueprintStatus,
  type ExplorationBlueprintDTO,
  type ExplorationBlueprintDetailDTO,
  type ExplorationBlueprintVersionDTO,
} from "./exploration.types";
import { useExplorationBlueprints } from "./use-exploration-api";

const STATUS_COLORS: Record<ExplorationBlueprintStatus, string> = {
  [ExplorationBlueprintStatus.Active]: "green",
  [ExplorationBlueprintStatus.Candidate]: "blue",
  [ExplorationBlueprintStatus.Degraded]: "orange",
};

/**
 * Site blueprint memory panel. Lists learned blueprints with reliability, drift
 * warnings (`degraded`) and pending candidates, and opens a version-diff drawer
 * where an operator can approve a candidate or roll an active blueprint back.
 */
export function BlueprintMemoryPanel() {
  const { t } = useTranslation();
  const data = useExplorationBlueprints();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [detail, setDetail] = useState<ExplorationBlueprintDetailDTO | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<unknown>(null);

  const openDetail = (id: string): void => {
    setDrawerOpen(true);
    setDetail(null);
    setDetailError(null);
    setDetailLoading(true);
    data
      .fetchDetail(id)
      .then((response) => setDetail(response))
      .catch((error: unknown) => {
        captureClientError("Failed to load blueprint detail", error);
        setDetailError(error);
      })
      .finally(() => setDetailLoading(false));
  };

  const handleApprove = (version: number): void => {
    if (!detail) return;
    const id = detail.id;
    data
      .approveVersion(id, version)
      .then((response) => setDetail(response))
      .catch((error: unknown) => captureClientError("Approve blueprint version failed", error));
  };

  const handleRollback = (version: number): void => {
    if (!detail) return;
    const id = detail.id;
    data
      .rollbackVersion(id, version)
      .then((response) => setDetail(response))
      .catch((error: unknown) => captureClientError("Rollback blueprint version failed", error));
  };

  const columns: ColumnsType<ExplorationBlueprintDTO> = [
    {
      title: t("exploration.blueprints.columns.host"),
      dataIndex: "matchHost",
      key: "matchHost",
      render: (value: string, record) => (
        <div className="flex flex-col">
          <span className="text-sm">{record.name ?? value}</span>
          <span className="text-xs text-muted-foreground">{value}</span>
        </div>
      ),
    },
    {
      title: t("exploration.blueprints.columns.status"),
      dataIndex: "status",
      key: "status",
      width: 150,
      render: (value: ExplorationBlueprintStatus) => (
        <Space size={4} wrap>
          <Tag color={STATUS_COLORS[value]}>{t(`exploration.blueprints.status.${value}`)}</Tag>
          {value === ExplorationBlueprintStatus.Degraded ? (
            <Tag color="red">{t("exploration.blueprints.driftWarning")}</Tag>
          ) : null}
        </Space>
      ),
    },
    {
      title: t("exploration.blueprints.columns.reliability"),
      dataIndex: "reliabilityScore",
      key: "reliabilityScore",
      width: 170,
      render: (value: number) => <Progress percent={Math.round(value * 100)} size="small" />,
    },
    {
      title: t("exploration.blueprints.columns.candidate"),
      dataIndex: "candidateVersion",
      key: "candidateVersion",
      width: 170,
      render: (value: number | null) =>
        value === null ? "-" : <Tag color="blue">{t("exploration.blueprints.candidateHint", { version: value })}</Tag>,
    },
    {
      title: t("exploration.blueprints.columns.action"),
      key: "action",
      width: 120,
      render: (_value, record) => (
        <Button size="small" onClick={() => openDetail(record.id)}>
          {t("common.details")}
        </Button>
      ),
    },
  ];

  const versions = detail?.versions ?? [];

  return (
    <div className="flex flex-col gap-4">
      <SectionHeader
        title={t("exploration.blueprints.title")}
        extra={
          <Button size="small" onClick={data.reload} loading={data.loading}>
            {t("common.refresh")}
          </Button>
        }
      />

      {data.error ? (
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
      ) : null}

      <Table<ExplorationBlueprintDTO>
        size="small"
        rowKey="id"
        loading={data.loading}
        dataSource={data.blueprints}
        columns={columns}
        pagination={false}
        locale={{ emptyText: t("exploration.blueprints.empty") }}
      />

      <Drawer
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        width={720}
        title={t("exploration.blueprints.detailTitle")}
      >
        {detailLoading ? (
          <div className="flex min-h-[20vh] items-center justify-center">
            <Spin />
          </div>
        ) : detailError ? (
          <Alert type="error" showIcon message={t("exploration.errors.loadFailed")} />
        ) : detail ? (
          <div className="flex flex-col gap-3">
            <Typography.Text strong>{detail.matchHost}</Typography.Text>
            {versions.map((version: ExplorationBlueprintVersionDTO) => (
              <div key={version.version} className="flex flex-col gap-1 rounded border border-[var(--border)] p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <Tag>{`v${version.version}`}</Tag>
                  <Tag color={STATUS_COLORS[version.status]}>{t(`exploration.blueprints.status.${version.status}`)}</Tag>
                  <span className="text-xs text-muted-foreground">
                    {t("exploration.blueprints.reliabilityValue", { percent: Math.round(version.reliabilityScore * 100) })}
                  </span>
                </div>
                <Typography.Paragraph className="!mb-0 text-sm">{version.diffSummary}</Typography.Paragraph>
                <Space wrap>
                  {version.status === ExplorationBlueprintStatus.Candidate ? (
                    <Button size="small" type="primary" onClick={() => handleApprove(version.version)}>
                      {t("exploration.blueprints.approve")}
                    </Button>
                  ) : null}
                  <Button size="small" onClick={() => handleRollback(version.version)}>
                    {t("exploration.blueprints.rollback")}
                  </Button>
                </Space>
              </div>
            ))}
          </div>
        ) : null}
      </Drawer>
    </div>
  );
}
