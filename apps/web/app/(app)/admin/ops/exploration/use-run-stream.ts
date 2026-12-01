"use client";

import { useEffect, useRef } from "react";

import { env } from "@/lib/env";

import { buildRunStreamUrl } from "./exploration-api";
import type { ExplorationStepDTO, RunStateEventPayload } from "./exploration.types";

export interface RunStreamHandlers {
  onStep?: (step: ExplorationStepDTO) => void;
  onState?: (payload: RunStateEventPayload) => void;
  onDone?: () => void;
  onDisconnect?: () => void;
}

function parseEventData(event: Event): unknown {
  const messageEvent = event as MessageEvent<string>;
  if (typeof messageEvent.data !== "string") return null;
  try {
    return JSON.parse(messageEvent.data) as unknown;
  } catch {
    return null;
  }
}

/**
 * Subscribe to `GET /runs/:id/stream` (SSE). The browser `EventSource` is closed
 * on unmount and on `done`; a transport error closes it and reports
 * `onDisconnect` so the caller can fall back to a REST refresh. In non-browser
 * environments (jsdom tests) it is a no-op.
 */
export function useRunStream(runId: string | null, handlers: RunStreamHandlers): void {
  const handlersRef = useRef(handlers);

  useEffect(() => {
    handlersRef.current = handlers;
  });

  useEffect(() => {
    if (!runId || typeof EventSource === "undefined") return;
    const source = new EventSource(buildRunStreamUrl(env.apiBaseUrl, runId), {
      withCredentials: true,
    });
    const handleStep = (event: Event): void => {
      const payload = parseEventData(event);
      if (payload) handlersRef.current.onStep?.(payload as ExplorationStepDTO);
    };
    const handleState = (event: Event): void => {
      const payload = parseEventData(event);
      if (payload) handlersRef.current.onState?.(payload as RunStateEventPayload);
    };
    const handleDone = (): void => {
      source.close();
      handlersRef.current.onDone?.();
    };
    const handleError = (): void => {
      source.close();
      handlersRef.current.onDisconnect?.();
    };
    source.addEventListener("step", handleStep);
    source.addEventListener("state", handleState);
    source.addEventListener("done", handleDone);
    source.addEventListener("error", handleError);
    return () => {
      source.removeEventListener("step", handleStep);
      source.removeEventListener("state", handleState);
      source.removeEventListener("done", handleDone);
      source.removeEventListener("error", handleError);
      source.close();
    };
  }, [runId]);
}
