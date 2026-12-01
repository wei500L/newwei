"use client";

import { Alert, Button, Collapse, Drawer, Input, InputNumber, Radio, Space, Switch } from "antd";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import {
  BUDGET_PRESETS,
  DEFAULT_DELIVERY_POLICY,
  ExplorationBudgetPreset,
  ExplorationRunMode,
  type BudgetGuardrailsDTO,
  type CreateAdHocRunRequest,
} from "./exploration.types";

export interface MissionLauncherDrawerProps {
  open: boolean;
  onClose: () => void;
  onSubmit: (request: CreateAdHocRunRequest) => Promise<void>;
  submitting?: boolean;
}

function parseSeedUrls(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
}

function parseKeywords(text: string): string[] {
  return text
    .split(/[,，\n]/)
    .map((token) => token.trim())
    .filter((token) => token.length > 0);
}

/**
 * Goal-driven mission launcher. Three vertical sections: seed URLs, goal prompt
 * + topic keywords, and a budget preset with collapsible advanced guardrails.
 * "Automatically ingest qualified articles" defaults to on. The footer issues a
 * dry-run or a production `POST /runs`.
 */
export function MissionLauncherDrawer({
  open,
  onClose,
  onSubmit,
  submitting = false,
}: MissionLauncherDrawerProps) {
  const { t } = useTranslation();
  const [seedUrlsText, setSeedUrlsText] = useState("");
  const [goalPrompt, setGoalPrompt] = useState("");
  const [topicKeywords, setTopicKeywords] = useState("");
  const [preset, setPreset] = useState<ExplorationBudgetPreset>(ExplorationBudgetPreset.Standard);
  const [guardrails, setGuardrails] = useState<BudgetGuardrailsDTO>(
    BUDGET_PRESETS[ExplorationBudgetPreset.Standard],
  );
  const [autoIngest, setAutoIngest] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const changePreset = (next: ExplorationBudgetPreset): void => {
    setPreset(next);
    setGuardrails(BUDGET_PRESETS[next]);
  };

  const updateGuardrail = (patch: Partial<BudgetGuardrailsDTO>): void => {
    setGuardrails((current) => ({ ...current, ...patch }));
  };

  const buildRequest = (mode: ExplorationRunMode): CreateAdHocRunRequest | null => {
    const seedUrls = parseSeedUrls(seedUrlsText);
    if (seedUrls.length === 0) {
      setError(t("exploration.launcher.validation.seedUrls"));
      return null;
    }
    if (goalPrompt.trim().length === 0) {
      setError(t("exploration.launcher.validation.goal"));
      return null;
    }
    setError(null);
    return {
      mode,
      goalPrompt: goalPrompt.trim(),
      seedUrls,
      topicKeywords: parseKeywords(topicKeywords),
      budgetGuardrails: guardrails,
      deliveryPolicy: { ...DEFAULT_DELIVERY_POLICY, autoIngestToItems: autoIngest },
    };
  };

  const submit = (mode: ExplorationRunMode): void => {
    const request = buildRequest(mode);
    if (!request) return;
    void onSubmit(request).catch(() => undefined);
  };

  const footer = (
    <div className="flex justify-end gap-2">
      <Button onClick={onClose}>{t("common.cancel")}</Button>
      <Button loading={submitting} onClick={() => submit(ExplorationRunMode.DryRun)}>
        {t("exploration.launcher.dryRun")}
      </Button>
      <Button type="primary" loading={submitting} onClick={() => submit(ExplorationRunMode.Production)}>
        {t("exploration.launcher.startRun")}
      </Button>
    </div>
  );

  return (
    <Drawer open={open} onClose={onClose} width={640} title={t("exploration.launcher.title")} footer={footer}>
      <div className="flex flex-col gap-5">
        {error ? <Alert type="warning" showIcon message={error} /> : null}

        <div className="flex flex-col gap-1">
          <span className="text-sm font-semibold">{t("exploration.launcher.seedUrls.label")}</span>
          <Input.TextArea
            rows={4}
            value={seedUrlsText}
            onChange={(event) => setSeedUrlsText(event.target.value)}
            placeholder={t("exploration.launcher.seedUrls.placeholder")}
          />
        </div>

        <div className="flex flex-col gap-1">
          <span className="text-sm font-semibold">{t("exploration.launcher.goal.label")}</span>
          <Input.TextArea
            rows={3}
            value={goalPrompt}
            onChange={(event) => setGoalPrompt(event.target.value)}
            placeholder={t("exploration.launcher.goal.placeholder")}
          />
        </div>

        <div className="flex flex-col gap-1">
          <span className="text-sm font-semibold">{t("exploration.launcher.keywords.label")}</span>
          <Input
            value={topicKeywords}
            onChange={(event) => setTopicKeywords(event.target.value)}
            placeholder={t("exploration.launcher.keywords.placeholder")}
          />
        </div>

        <div className="flex flex-col gap-2">
          <span className="text-sm font-semibold">{t("exploration.launcher.budget.label")}</span>
          <Radio.Group value={preset} onChange={(event) => changePreset(event.target.value as ExplorationBudgetPreset)}>
            <Space wrap>
              {Object.values(ExplorationBudgetPreset).map((value) => (
                <Radio.Button key={value} value={value}>
                  {t(`exploration.launcher.presets.${value}.label`)}
                </Radio.Button>
              ))}
            </Space>
          </Radio.Group>
          <Collapse
            size="small"
            items={[
              {
                key: "advanced",
                label: t("exploration.launcher.advanced"),
                children: (
                  <div className="grid grid-cols-2 gap-3">
                    <label className="flex flex-col gap-1 text-xs">
                      {t("exploration.launcher.advancedFields.maxPages")}
                      <InputNumber min={1} value={guardrails.maxPages} onChange={(value) => updateGuardrail({ maxPages: value ?? 1 })} />
                    </label>
                    <label className="flex flex-col gap-1 text-xs">
                      {t("exploration.launcher.advancedFields.maxDepth")}
                      <InputNumber min={1} value={guardrails.maxDepth} onChange={(value) => updateGuardrail({ maxDepth: value ?? 1 })} />
                    </label>
                    <label className="flex flex-col gap-1 text-xs">
                      {t("exploration.launcher.advancedFields.maxLlmCalls")}
                      <InputNumber min={1} value={guardrails.maxLlmCalls} onChange={(value) => updateGuardrail({ maxLlmCalls: value ?? 1 })} />
                    </label>
                    <label className="flex flex-col gap-1 text-xs">
                      {t("exploration.launcher.advancedFields.maxTokens")}
                      <InputNumber min={1000} value={guardrails.maxTokens} onChange={(value) => updateGuardrail({ maxTokens: value ?? 1000 })} />
                    </label>
                    <label className="flex flex-col gap-1 text-xs">
                      {t("exploration.launcher.advancedFields.maxConcurrency")}
                      <InputNumber min={1} value={guardrails.maxConcurrency} onChange={(value) => updateGuardrail({ maxConcurrency: value ?? 1 })} />
                    </label>
                    <label className="flex flex-col gap-1 text-xs">
                      {t("exploration.launcher.advancedFields.timeBudgetSeconds")}
                      <InputNumber min={30} value={guardrails.timeBudgetSeconds} onChange={(value) => updateGuardrail({ timeBudgetSeconds: value ?? 30 })} />
                    </label>
                  </div>
                ),
              },
            ]}
          />
        </div>

        <div className="flex items-center justify-between gap-3 rounded border border-[var(--border)] p-3">
          <div className="flex flex-col">
            <span className="text-sm">{t("exploration.launcher.autoIngest.label")}</span>
            <span className="text-xs text-muted-foreground">{t("exploration.launcher.autoIngest.help")}</span>
          </div>
          <Switch checked={autoIngest} onChange={setAutoIngest} aria-label={t("exploration.launcher.autoIngest.label")} />
        </div>
      </div>
    </Drawer>
  );
}
