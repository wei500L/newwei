"use client";

import { Button, Table, Tag } from "antd";
import type { ColumnsType } from "antd/es/table";
import Link from "next/link";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import {
  ExplorationNodeKind,
  ExplorationNodeStatus,
  type DeliverNodeResponse,
  type ExplorationNodeDTO,
} from "./exploration.types";

export interface DiscoveredArticlesTabProps {
  nodes: ExplorationNodeDTO[];
  onDeliver: (nodeId: string) => Promise<DeliverNodeResponse>;
  onError?: (error: unknown) => void;
}

/**
 * Discovered-article table. Delivered articles link straight to
 * `/items/:deliveredItemId`; rejected or unprocessed ones expose a manual
 * "deliver" action that calls `POST /nodes/:id/deliver`.
 */
export function DiscoveredArticlesTab({ nodes, onDeliver, onError }: DiscoveredArticlesTabProps) {
  const { t } = useTranslation();
  const [busyId, setBusyId] = useState<string | null>(null);

  const articles = useMemo(
    () => nodes.filter((node) => node.kind === ExplorationNodeKind.Article),
    [nodes],
  );

  const handleDeliver = async (nodeId: string): Promise<void> => {
    setBusyId(nodeId);
    try {
      await onDeliver(nodeId);
    } catch (error) {
      onError?.(error);
    } finally {
      setBusyId(null);
    }
  };

  const columns: ColumnsType<ExplorationNodeDTO> = [
    {
      title: t("exploration.articles.columns.title"),
      dataIndex: "title",
      key: "title",
      ellipsis: true,
      render: (value: string | null, record) => value ?? record.url,
    },
    {
      title: t("exploration.articles.columns.quality"),
      dataIndex: "qualityScore",
      key: "qualityScore",
      width: 130,
      render: (value: number | null) =>
        value === null ? "-" : `${Math.round(value * 100)}%`,
    },
    {
      title: t("exploration.articles.columns.status"),
      dataIndex: "deliveredItemId",
      key: "deliveryStatus",
      width: 150,
      render: (value: string | null, record) => {
        if (value) {
          return <Tag color="green">{t("exploration.articles.status.delivered")}</Tag>;
        }
        if (record.status === ExplorationNodeStatus.Failed) {
          return <Tag color="red">{t("exploration.articles.status.rejected")}</Tag>;
        }
        return <Tag>{t("exploration.articles.status.notDelivered")}</Tag>;
      },
    },
    {
      title: t("exploration.articles.columns.action"),
      key: "action",
      width: 170,
      render: (_value, record) =>
        record.deliveredItemId ? (
          <Link href={`/items/${record.deliveredItemId}`}>{t("exploration.articles.openItem")}</Link>
        ) : (
          <Button
            size="small"
            loading={busyId === record.id}
            onClick={() => {
              void handleDeliver(record.id);
            }}
          >
            {t("exploration.articles.manualDeliver")}
          </Button>
        ),
    },
  ];

  return (
    <Table<ExplorationNodeDTO>
      size="small"
      rowKey="id"
      dataSource={articles}
      columns={columns}
      pagination={false}
      locale={{ emptyText: t("exploration.articles.empty") }}
    />
  );
}
