import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders } from "@/test/render";

import { BlueprintMemoryPanel } from "./blueprint-memory-panel";
import {
  ExplorationBlueprintStatus,
  type ExplorationBlueprintDTO,
  type ExplorationBlueprintDetailDTO,
} from "./exploration.types";

const apiMock = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
}));

vi.mock("@/lib/api-client", () => ({
  createApiClient: () => ({
    get: (...args: unknown[]) => apiMock.get(...args),
    post: (...args: unknown[]) => apiMock.post(...args),
    patch: vi.fn(),
    delete: vi.fn(),
  }),
}));

vi.mock("@/lib/client-telemetry", () => ({
  captureClientError: vi.fn(),
}));

const CANDIDATE: ExplorationBlueprintDTO = {
  id: "bp-1",
  matchHost: "news.example.com",
  name: "News Example",
  status: ExplorationBlueprintStatus.Candidate,
  reliabilityScore: 0.72,
  activeVersion: 2,
  latestVersion: 3,
  candidateVersion: 3,
  updatedAt: "2026-11-30T10:00:00.000Z",
  createdAt: "2026-11-01T10:00:00.000Z",
};

const DEGRADED: ExplorationBlueprintDTO = {
  id: "bp-2",
  matchHost: "tech.example.com",
  name: null,
  status: ExplorationBlueprintStatus.Degraded,
  reliabilityScore: 0.4,
  activeVersion: 1,
  latestVersion: 1,
  candidateVersion: null,
  updatedAt: "2026-11-30T09:00:00.000Z",
  createdAt: "2026-10-01T10:00:00.000Z",
};

const DETAIL: ExplorationBlueprintDetailDTO = {
  ...CANDIDATE,
  versions: [
    {
      version: 3,
      status: ExplorationBlueprintStatus.Candidate,
      diffSummary: "Added /ai/ article selector; widened the list regex.",
      reliabilityScore: 0.72,
      articleLift: 0.18,
      noiseReduction: 0.05,
      createdAt: "2026-11-30T10:00:00.000Z",
      promotedAt: null,
    },
    {
      version: 2,
      status: ExplorationBlueprintStatus.Active,
      diffSummary: "Baseline homepage + category hubs.",
      reliabilityScore: 0.65,
      articleLift: null,
      noiseReduction: null,
      createdAt: "2026-11-10T10:00:00.000Z",
      promotedAt: "2026-11-11T10:00:00.000Z",
    },
  ],
};

describe("BlueprintMemoryPanel", () => {
  beforeEach(() => {
    apiMock.get.mockReset();
    apiMock.post.mockReset();
  });

  it("lists blueprints, shows drift/candidate hints, and approves/rolls back versions", async () => {
    apiMock.get.mockImplementation((url: string) => {
      if (url === "admin/exploration/blueprints") {
        return Promise.resolve({ data: { items: [CANDIDATE, DEGRADED] } });
      }
      if (url.startsWith("admin/exploration/blueprints/")) {
        return Promise.resolve({ data: DETAIL });
      }
      return Promise.resolve({ data: { items: [] } });
    });
    apiMock.post.mockImplementation(() => Promise.resolve({ data: DETAIL }));

    renderWithProviders(<BlueprintMemoryPanel />);

    await screen.findByText("News Example");
    expect(screen.getByText(/candidate v3/i)).toBeInTheDocument();
    expect(screen.getByText(/drift detected/i)).toBeInTheDocument();

    fireEvent.click(screen.getAllByRole("button", { name: /details/i })[0]!);

    await screen.findByText(/added \/ai\/ article selector/i);

    fireEvent.click(screen.getByRole("button", { name: /approve/i }));
    await waitFor(() =>
      expect(apiMock.post).toHaveBeenCalledWith("admin/exploration/blueprints/bp-1/versions/3/approve"),
    );

    const rollbackButtons = screen.getAllByRole("button", { name: /rollback/i });
    fireEvent.click(rollbackButtons[0]!);
    await waitFor(() =>
      expect(apiMock.post).toHaveBeenCalledWith("admin/exploration/blueprints/bp-1/versions/3/rollback"),
    );
  });
});
