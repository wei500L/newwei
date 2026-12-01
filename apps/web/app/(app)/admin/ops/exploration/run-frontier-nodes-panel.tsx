"use client";

import { Input, Select, Switch, Table, Tag } from "antd";
import type { ColumnsType } from "antd/es/table";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { FilterBar } from "@/components/filter-bar";

import {
  ExplorationDecisionSource,
  ExplorationNodeKind,
  ExplorationNodeStatus,
  type ExplorationNodeDTO,
} from "./exploration.types";

const STATUS_COLORS: Record<ExplorationNodeStatus, string> = {
  [ExplorationNodeStatus.Queued]: "default",
  [ExplorationNodeStatus.Completed]: "green",
  [ExplorationNodeStatus.Failed]: "red",
  [ExplorationNodeStatus.Skipped]: "orange",
};

const SOURCE_COLORS: Record<ExplorationDecisionSource, string> = {
  [ExplorationDecisionSource.Ai]: "blue",
  [ExplorationDecisionSource.HeuristicFallback]: "orange",
  [ExplorationDecisionSource.Rule]: "default",
};

export interface RunFrontierNodesPanelProps {
  nodes: ExplorationNodeDTO[];
}

type StatusFilter = ExplorationNodeStatus | "all";
type KindFilter = ExplorationNodeKind | "all";

/**
 * Discovered-node list for a run. Supports status / kind / problems-only /
 * keyword filtering and surfaces the decision source plus cluster label so an
 * operator can see where each node came from and how confident the AI was.
 */
export function RunFrontierNodesPanel({ nodes }: RunFrontierNodesPanelProps) {
  const { t } = useTranslation();
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [kindFilter, setKindFilter] = useState<KindFilter>("all");
  const [problemsOnly, setProblemsOnly] = useState(false);
  const [search, setSearch] = useState("");

  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return nodes.filter((node) => {
      if (statusFilter !== "all" && node.status !== statusFilter) return false;
      if (kindFilter !== "all" && node.kind !== kindFilter) return false;
      if (problemsOnly && !node.isProblem) return false;
      if (needle) {
        const haystack = `${node.title ?? ""} ${node.url} ${node.clusterLabel ?? ""}`.toLowerCase();
        if (!haystack.includes(needle)) return false;
      }
      return true;
    });
  }, [nodes, statusFilter, kindFilter, problemsOnly, search]);

  const columns: ColumnsType<ExplorationNodeDTO> = [
    {
      title: t("exploration.nodes.columns.url"),
      dataIndex: "url",
      key: "url",
      ellipsis: true,
      render: (value: string, record) => (
        <div className="flex flex-col">
          <span className="truncate text-sm">{record.title ?? value}</span>
          <span className="truncate text-xs text-muted-foreground">{value}</span>
        </div>
      ),
    },
    {
      title: t("exploration.nodes.columns.kind"),
      dataIndex: "kind",
      key: "kind",
      width: 110,
      render: (value: ExplorationNodeKind) => <Tag>{t(`exploration.nodes.kind.${value}`)}</Tag>,
    },
    {
      title: t("exploration.nodes.columns.status"),
      dataIndex: "status",
      key: "status",
      width: 130,
      render: (value: ExplorationNodeStatus) => (
        <Tag color={STATUS_COLORS[value]}>{t(`exploration.nodes.status.${value}`)}</Tag>
      ),
    },
    {
      title: t("exploration.nodes.columns.source"),
      dataIndex: "decisionSource",
      key: "decisionSource",
      width: 160,
      render: (value: ExplorationDecisionSource) => (
        <Tag color={SOURCE_COLORS[value]}>{t(`exploration.step.source.${value}`)}</Tag>
      ),
    },
    {
      title: t("exploration.nodes.columns.confidence"),
      dataIndex: "confidence",
      key: "confidence",
      width: 110,
      render: (value: number | null) =>
        value === null ? "-" : `${Math.round(value * 100)}%`,
    },
    {
      title: t("exploration.nodes.columns.cluster"),
      dataIndex: "clusterLabel",
      key: "clusterLabel",
      render: (value: string | null) => value ?? "-",
    },
    {
      title: t("exploration.nodes.columns.problem"),
      dataIndex: "isProblem",
      key: "isProblem",
      width: 110,
      render: (value: boolean) =>
        value ? <Tag color="red">{t("exploration.nodes.problem")}</Tag> : "-",
    },
  ];

  return (
    <div className="flex flex-col gap-4">
      <FilterBar
        actions={
          <span className="text-xs text-muted-foreground">
            {t("exploration.nodes.total", { count: filtered.length })}
          </span>
        }
      >
        <FilterBar.Item label={t("exploration.nodes.filters.status")} width="sm">
          <Select
            className="w-full"
            value={statusFilter}
            onChange={(value: string) => setStatusFilter(value as StatusFilter)}
            options={[
              { value: "all", label: t("exploration.nodes.filters.all") },
              ...Object.values(ExplorationNodeStatus).map((value) => ({
                value,
                label: t(`exploration.nodes.status.${value}`),
              })),
            ]}
          />
        </FilterBar.Item>
        <FilterBar.Item label={t("exploration.nodes.filters.kind")} width="sm">
          <Select
            className="w-full"
            value={kindFilter}
            onChange={(value: string) => setKindFilter(value as KindFilter)}
            options={[
              { value: "all", label: t("exploration.nodes.filters.all") },
              ...Object.values(ExplorationNodeKind).map((value) => ({
                value,
                label: t(`exploration.nodes.kind.${value}`),
              })),
            ]}
          />
        </FilterBar.Item>
        <FilterBar.Item label={t("exploration.nodes.filters.problemsOnly")} width="auto">
          <Switch checked={problemsOnly} onChange={setProblemsOnly} />
        </FilterBar.Item>
        <FilterBar.Item label={t("exploration.nodes.filters.search")} width="md">
          <Input
            className="w-full"
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder={t("exploration.nodes.filters.searchPlaceholder")}
            allowClear
          />
        </FilterBar.Item>
      </FilterBar>
      <Table<ExplorationNodeDTO>
        size="small"
        rowKey="id"
        dataSource={filtered}
        columns={columns}
        pagination={false}
        locale={{ emptyText: t("exploration.nodes.empty") }}
      />
    </div>
  );
}
