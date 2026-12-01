"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { captureClientError } from "@/lib/client-telemetry";

import {
  approveBlueprintVersion,
  cancelRun,
  createAdHocRun,
  deliverNode,
  fetchBlueprintDetail,
  fetchBlueprints,
  fetchRunDetail,
  fetchRunNodes,
  fetchRunSteps,
  fetchRuns,
  pauseRun,
  resumeRun,
  retryFailedRun,
  rollbackBlueprintVersion,
  triggerMissionRun,
} from "./exploration-api";
import type {
  CreateAdHocRunRequest,
  DeliverNodeResponse,
  ExplorationBlueprintDTO,
  ExplorationBlueprintDetailDTO,
  ExplorationNodeDTO,
  ExplorationRunDTO,
  ExplorationRunDetailDTO,
  ExplorationStepDTO,
  RetryFailedRunResponse,
  RunStateEventPayload,
  TriggerMissionRunRequest,
} from "./exploration.types";

/**
 * Data + mutation layer for the exploration console.
 *
 * Loaders keep a monotonic request id so a fast run/mission switch cannot let an
 * older response overwrite a newer one. Mutations are plain promises: the page
 * owns user feedback (message toast), while every failed load is reported once
 * through `captureClientError`.
 */

export interface UseRunsDataResult {
  runs: ExplorationRunDTO[];
  total: number;
  loading: boolean;
  error: unknown;
  reload: () => void;
  createAdHocRun: (request: CreateAdHocRunRequest) => Promise<ExplorationRunDTO>;
  triggerMissionRun: (
    missionId: string,
    request: TriggerMissionRunRequest,
  ) => Promise<ExplorationRunDTO>;
  pause: (id: string) => Promise<ExplorationRunDTO>;
  resume: (id: string) => Promise<ExplorationRunDTO>;
  cancel: (id: string) => Promise<ExplorationRunDTO>;
  retryFailed: (id: string) => Promise<RetryFailedRunResponse>;
}

export function useRunsData(): UseRunsDataResult {
  const [runs, setRuns] = useState<ExplorationRunDTO[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [reloadToken, setReloadToken] = useState(0);
  const requestIdRef = useRef(0);

  const reload = useCallback(() => setReloadToken((token) => token + 1), []);

  useEffect(() => {
    const requestId = requestIdRef.current + 1;
    requestIdRef.current = requestId;
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchRuns({ limit: 50 })
      .then((response) => {
        if (cancelled || requestIdRef.current !== requestId) return;
        setRuns(response.items);
        setTotal(response.total);
      })
      .catch((requestError: unknown) => {
        if (cancelled || requestIdRef.current !== requestId) return;
        captureClientError("Failed to load exploration runs", requestError);
        setError(requestError);
      })
      .finally(() => {
        if (!cancelled && requestIdRef.current === requestId) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [reloadToken]);

  const prependRun = useCallback((run: ExplorationRunDTO) => {
    setRuns((current) => [run, ...current]);
    setTotal((value) => value + 1);
  }, []);

  const replaceRun = useCallback((run: ExplorationRunDTO) => {
    setRuns((current) => current.map((item) => (item.id === run.id ? run : item)));
  }, []);

  const createRun = useCallback(
    async (request: CreateAdHocRunRequest): Promise<ExplorationRunDTO> => {
      const created = await createAdHocRun(request);
      prependRun(created);
      return created;
    },
    [prependRun],
  );

  const triggerMission = useCallback(
    async (
      missionId: string,
      request: TriggerMissionRunRequest,
    ): Promise<ExplorationRunDTO> => {
      const created = await triggerMissionRun(missionId, request);
      prependRun(created);
      return created;
    },
    [prependRun],
  );

  const pause = useCallback(
    async (id: string): Promise<ExplorationRunDTO> => {
      const updated = await pauseRun(id);
      replaceRun(updated);
      return updated;
    },
    [replaceRun],
  );

  const resume = useCallback(
    async (id: string): Promise<ExplorationRunDTO> => {
      const updated = await resumeRun(id);
      replaceRun(updated);
      return updated;
    },
    [replaceRun],
  );

  const cancel = useCallback(
    async (id: string): Promise<ExplorationRunDTO> => {
      const updated = await cancelRun(id);
      replaceRun(updated);
      return updated;
    },
    [replaceRun],
  );

  const retryFailed = useCallback(
    async (id: string): Promise<RetryFailedRunResponse> => {
      const response = await retryFailedRun(id);
      replaceRun(response.run);
      return response;
    },
    [replaceRun],
  );

  return {
    runs,
    total,
    loading,
    error,
    reload,
    createAdHocRun: createRun,
    triggerMissionRun: triggerMission,
    pause,
    resume,
    cancel,
    retryFailed,
  };
}

export interface UseRunDetailResult {
  detail: ExplorationRunDetailDTO | null;
  steps: ExplorationStepDTO[];
  nodes: ExplorationNodeDTO[];
  loading: boolean;
  error: unknown;
  reload: () => void;
  applyState: (payload: RunStateEventPayload) => void;
  appendStep: (step: ExplorationStepDTO) => void;
  pause: () => Promise<void>;
  resume: () => Promise<void>;
  cancel: () => Promise<void>;
  retryFailed: () => Promise<RetryFailedRunResponse | null>;
  deliver: (nodeId: string) => Promise<DeliverNodeResponse>;
}

export function useRunDetail(runId: string | null): UseRunDetailResult {
  const [detail, setDetail] = useState<ExplorationRunDetailDTO | null>(null);
  const [steps, setSteps] = useState<ExplorationStepDTO[]>([]);
  const [nodes, setNodes] = useState<ExplorationNodeDTO[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const reload = useCallback(() => setReloadToken((token) => token + 1), []);

  useEffect(() => {
    if (!runId) {
      setDetail(null);
      setSteps([]);
      setNodes([]);
      setError(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    Promise.all([
      fetchRunDetail(runId),
      fetchRunSteps(runId),
      fetchRunNodes(runId, { limit: 200 }),
    ])
      .then(([detailResponse, stepsResponse, nodesResponse]) => {
        if (cancelled) return;
        setDetail(detailResponse);
        setSteps(stepsResponse.items);
        setNodes(nodesResponse.items);
      })
      .catch((requestError: unknown) => {
        if (cancelled) return;
        captureClientError("Failed to load exploration run detail", requestError);
        setError(requestError);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [runId, reloadToken]);

  const applyState = useCallback((payload: RunStateEventPayload) => {
    setDetail((current) =>
      current
        ? {
            ...current,
            status: payload.status,
            stopReason: payload.stopReason,
            budgetUsage: payload.budgetUsage,
            counters: payload.counters,
            updatedAt: payload.updatedAt,
          }
        : current,
    );
  }, []);

  const appendStep = useCallback((step: ExplorationStepDTO) => {
    setSteps((current) => [...current, step]);
  }, []);

  const pause = useCallback(async (): Promise<void> => {
    if (!runId) return;
    const updated = await pauseRun(runId);
    setDetail((current) => (current ? { ...current, ...updated } : current));
  }, [runId]);

  const resume = useCallback(async (): Promise<void> => {
    if (!runId) return;
    const updated = await resumeRun(runId);
    setDetail((current) => (current ? { ...current, ...updated } : current));
  }, [runId]);

  const cancel = useCallback(async (): Promise<void> => {
    if (!runId) return;
    const updated = await cancelRun(runId);
    setDetail((current) => (current ? { ...current, ...updated } : current));
  }, [runId]);

  const retryFailed = useCallback(async (): Promise<RetryFailedRunResponse | null> => {
    if (!runId) return null;
    const response = await retryFailedRun(runId);
    setDetail((current) => (current ? { ...current, ...response.run } : current));
    return response;
  }, [runId]);

  const deliver = useCallback(async (nodeId: string): Promise<DeliverNodeResponse> => {
    const response = await deliverNode(nodeId);
    setNodes((current) =>
      current.map((node) =>
        node.id === nodeId ? { ...node, deliveredItemId: response.itemId } : node,
      ),
    );
    return response;
  }, []);

  return {
    detail,
    steps,
    nodes,
    loading,
    error,
    reload,
    applyState,
    appendStep,
    pause,
    resume,
    cancel,
    retryFailed,
    deliver,
  };
}

export interface UseBlueprintsResult {
  blueprints: ExplorationBlueprintDTO[];
  loading: boolean;
  error: unknown;
  reload: () => void;
  fetchDetail: (id: string) => Promise<ExplorationBlueprintDetailDTO>;
  approveVersion: (id: string, version: number) => Promise<ExplorationBlueprintDetailDTO>;
  rollbackVersion: (id: string, version: number) => Promise<ExplorationBlueprintDetailDTO>;
}

export function useExplorationBlueprints(): UseBlueprintsResult {
  const [blueprints, setBlueprints] = useState<ExplorationBlueprintDTO[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const reload = useCallback(() => setReloadToken((token) => token + 1), []);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchBlueprints()
      .then((response) => {
        if (!cancelled) setBlueprints(response.items);
      })
      .catch((requestError: unknown) => {
        if (cancelled) return;
        captureClientError("Failed to load exploration blueprints", requestError);
        setError(requestError);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [reloadToken]);

  const approveVersion = useCallback(
    async (id: string, version: number): Promise<ExplorationBlueprintDetailDTO> => {
      const detail = await approveBlueprintVersion(id, version);
      reload();
      return detail;
    },
    [reload],
  );

  const rollbackVersion = useCallback(
    async (id: string, version: number): Promise<ExplorationBlueprintDetailDTO> => {
      const detail = await rollbackBlueprintVersion(id, version);
      reload();
      return detail;
    },
    [reload],
  );

  return {
    blueprints,
    loading,
    error,
    reload,
    fetchDetail: fetchBlueprintDetail,
    approveVersion,
    rollbackVersion,
  };
}
