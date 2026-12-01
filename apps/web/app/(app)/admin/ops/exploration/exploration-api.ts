/**
 * REST client for the exploration admin API.
 *
 * Every path maps 1:1 to the locked contract in
 * `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md` section 3 (prefix
 * `/api/admin/exploration`, permissions `crawl.read` / `crawl.write`, enforced
 * by `orgId` on the server). Paths and field names must not drift from the Go
 * handlers in `apps/api-go/internal/exploration/api`.
 */
import { createApiClient } from "@/lib/api-client";

import type {
  CreateAdHocRunRequest,
  CreateMissionRequest,
  DeliverNodeResponse,
  ExplorationBlueprintDetailDTO,
  ExplorationMissionDTO,
  ExplorationRunDTO,
  ExplorationRunDetailDTO,
  ListBlueprintsResponse,
  ListMissionsResponse,
  ListNodesResponse,
  ListRunsResponse,
  ListStepsResponse,
  RetryFailedRunResponse,
  TriggerMissionRunRequest,
  UpdateMissionRequest,
} from "./exploration.types";

export const EXPLORATION_ENDPOINTS = {
  missions: "admin/exploration/missions",
  runs: "admin/exploration/runs",
  nodes: "admin/exploration/nodes",
  blueprints: "admin/exploration/blueprints",
} as const;

const api = createApiClient();

export interface ListRunsParams {
  missionId?: string;
  status?: string;
  mode?: string;
  search?: string;
  limit?: number;
  offset?: number;
}

export interface ListNodesParams {
  status?: string;
  kind?: string;
  problemsOnly?: boolean;
  search?: string;
  limit?: number;
  offset?: number;
}

export interface ListBlueprintsParams {
  search?: string;
  status?: string;
  matchHost?: string;
}

export interface ListMissionsParams {
  search?: string;
  isActive?: boolean;
}

export async function fetchMissions(
  params: ListMissionsParams = {},
): Promise<ListMissionsResponse> {
  const response = await api.get<ListMissionsResponse>(EXPLORATION_ENDPOINTS.missions, {
    params,
  });
  return response.data;
}

export async function createMission(
  request: CreateMissionRequest,
): Promise<ExplorationMissionDTO> {
  const response = await api.post<ExplorationMissionDTO>(
    EXPLORATION_ENDPOINTS.missions,
    request,
  );
  return response.data;
}

export async function updateMission(
  id: string,
  request: UpdateMissionRequest,
): Promise<ExplorationMissionDTO> {
  const response = await api.patch<ExplorationMissionDTO>(
    `${EXPLORATION_ENDPOINTS.missions}/${id}`,
    request,
  );
  return response.data;
}

export async function triggerMissionRun(
  id: string,
  request: TriggerMissionRunRequest,
): Promise<ExplorationRunDTO> {
  const response = await api.post<ExplorationRunDTO>(
    `${EXPLORATION_ENDPOINTS.missions}/${id}/run`,
    request,
  );
  return response.data;
}

export async function createAdHocRun(
  request: CreateAdHocRunRequest,
): Promise<ExplorationRunDTO> {
  const response = await api.post<ExplorationRunDTO>(EXPLORATION_ENDPOINTS.runs, request);
  return response.data;
}

export async function fetchRuns(
  params: ListRunsParams = {},
): Promise<ListRunsResponse> {
  const response = await api.get<ListRunsResponse>(EXPLORATION_ENDPOINTS.runs, {
    params,
  });
  return response.data;
}

export async function fetchRunDetail(id: string): Promise<ExplorationRunDetailDTO> {
  const response = await api.get<ExplorationRunDetailDTO>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}`,
  );
  return response.data;
}

export async function fetchRunSteps(id: string): Promise<ListStepsResponse> {
  const response = await api.get<ListStepsResponse>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}/steps`,
  );
  return response.data;
}

export async function fetchRunNodes(
  id: string,
  params: ListNodesParams = {},
): Promise<ListNodesResponse> {
  const response = await api.get<ListNodesResponse>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}/nodes`,
    { params },
  );
  return response.data;
}

export async function pauseRun(id: string): Promise<ExplorationRunDTO> {
  const response = await api.post<ExplorationRunDTO>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}/pause`,
  );
  return response.data;
}

export async function resumeRun(id: string): Promise<ExplorationRunDTO> {
  const response = await api.post<ExplorationRunDTO>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}/resume`,
  );
  return response.data;
}

export async function cancelRun(id: string): Promise<ExplorationRunDTO> {
  const response = await api.post<ExplorationRunDTO>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}/cancel`,
  );
  return response.data;
}

export async function retryFailedRun(id: string): Promise<RetryFailedRunResponse> {
  const response = await api.post<RetryFailedRunResponse>(
    `${EXPLORATION_ENDPOINTS.runs}/${id}/retry-failed`,
  );
  return response.data;
}

export async function deliverNode(nodeId: string): Promise<DeliverNodeResponse> {
  const response = await api.post<DeliverNodeResponse>(
    `${EXPLORATION_ENDPOINTS.nodes}/${nodeId}/deliver`,
  );
  return response.data;
}

export async function fetchBlueprints(
  params: ListBlueprintsParams = {},
): Promise<ListBlueprintsResponse> {
  const response = await api.get<ListBlueprintsResponse>(EXPLORATION_ENDPOINTS.blueprints, {
    params,
  });
  return response.data;
}

export async function fetchBlueprintDetail(
  id: string,
): Promise<ExplorationBlueprintDetailDTO> {
  const response = await api.get<ExplorationBlueprintDetailDTO>(
    `${EXPLORATION_ENDPOINTS.blueprints}/${id}`,
  );
  return response.data;
}

export async function approveBlueprintVersion(
  id: string,
  version: number,
): Promise<ExplorationBlueprintDetailDTO> {
  const response = await api.post<ExplorationBlueprintDetailDTO>(
    `${EXPLORATION_ENDPOINTS.blueprints}/${id}/versions/${version}/approve`,
  );
  return response.data;
}

export async function rollbackBlueprintVersion(
  id: string,
  version: number,
): Promise<ExplorationBlueprintDetailDTO> {
  const response = await api.post<ExplorationBlueprintDetailDTO>(
    `${EXPLORATION_ENDPOINTS.blueprints}/${id}/versions/${version}/rollback`,
  );
  return response.data;
}

/** Build the absolute SSE URL for a run stream (EventSource needs an absolute URL). */
export function buildRunStreamUrl(baseUrl: string, runId: string): string {
  return `${baseUrl}/${EXPLORATION_ENDPOINTS.runs}/${runId}/stream`;
}
