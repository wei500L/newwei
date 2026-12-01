"use client";

import { Empty, Tag, Timeline, Typography } from "antd";
import { useTranslation } from "react-i18next";

import { ExplorationStepPhase, type ExplorationStepDTO } from "./exploration.types";

export interface AiReasoningTimelineProps {
  steps: ExplorationStepDTO[];
}

const PHASE_COLORS: Record<ExplorationStepPhase, string> = {
  [ExplorationStepPhase.Observe]: "blue",
  [ExplorationStepPhase.Plan]: "purple",
  [ExplorationStepPhase.Act]: "green",
  [ExplorationStepPhase.Reflect]: "orange",
  [ExplorationStepPhase.Deliver]: "cyan",
};

/**
 * Vertical timeline of the AI reasoning trace. Each entry shows the phase, the
 * chosen strategy action, the decision source, the model rationale and the
 * token/latency cost, ordered by `sequence`.
 */
export function AiReasoningTimeline({ steps }: AiReasoningTimelineProps) {
  const { t } = useTranslation();

  if (steps.length === 0) {
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={t("exploration.runDetail.reasoning.empty")} />;
  }

  const ordered = [...steps].sort((left, right) => left.sequence - right.sequence);

  return (
    <Timeline
      className="pt-1"
      items={ordered.map((step) => ({
        key: step.id,
        color: PHASE_COLORS[step.phase],
        children: (
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-1">
              <Tag color="default">{`#${step.sequence}`}</Tag>
              <Tag color={PHASE_COLORS[step.phase]}>{t(`exploration.step.phase.${step.phase}`)}</Tag>
              {step.action ? <Tag>{t(`exploration.step.action.${step.action}`)}</Tag> : null}
              <Tag bordered={false}>{t(`exploration.step.source.${step.decisionSource}`)}</Tag>
            </div>
            <Typography.Paragraph className="!mb-0 text-sm">{step.rationale}</Typography.Paragraph>
            <span className="text-xs text-muted-foreground">
              {t("exploration.runDetail.reasoning.meta", {
                tokens: step.tokensUsed,
                latency: step.latencyMs,
              })}
            </span>
          </div>
        ),
      }))}
    />
  );
}
