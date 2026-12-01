-- Exploration Engine V2 durable storage (EXPLORE-CORE-001).
-- Six tenant-scoped tables back the AI autonomous exploration system. Every
-- table carries orgId with an ON DELETE CASCADE foreign key so deleting an Org
-- never leaves orphaned exploration rows behind.

CREATE TABLE `ExplorationBlueprint` (
  `id` VARCHAR(191) NOT NULL,
  `orgId` VARCHAR(191) NOT NULL,
  `name` VARCHAR(191) NOT NULL,
  `description` VARCHAR(191) NULL,
  `matchHost` VARCHAR(191) NOT NULL,
  `status` ENUM('draft', 'candidate', 'active', 'degraded', 'archived') NOT NULL DEFAULT 'draft',
  `activeVersion` INTEGER NULL,
  `config` JSON NOT NULL,
  `reliabilityScore` DOUBLE NOT NULL DEFAULT 0.5,
  `consecutiveFailures` INTEGER NOT NULL DEFAULT 0,
  `lastVerifiedAt` DATETIME(3) NULL,
  `createdById` VARCHAR(191) NOT NULL,
  `updatedById` VARCHAR(191) NULL,
  `createdAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updatedAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

  UNIQUE INDEX `ExplorationBlueprint_orgId_name_key`(`orgId`, `name`),
  INDEX `ExplorationBlueprint_orgId_matchHost_status_idx`(`orgId`, `matchHost`, `status`),
  PRIMARY KEY (`id`)
) DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE `ExplorationBlueprintVersion` (
  `id` VARCHAR(191) NOT NULL,
  `blueprintId` VARCHAR(191) NOT NULL,
  `orgId` VARCHAR(191) NOT NULL,
  `version` INTEGER NOT NULL,
  `status` ENUM('draft', 'candidate', 'active', 'degraded', 'archived') NOT NULL DEFAULT 'candidate',
  `sourceRunId` VARCHAR(191) NULL,
  `rationale` TEXT NULL,
  `evidenceMetrics` JSON NULL,
  `config` JSON NOT NULL,
  `diffSummary` JSON NULL,
  `createdById` VARCHAR(191) NOT NULL,
  `approvedById` VARCHAR(191) NULL,
  `approvedAt` DATETIME(3) NULL,
  `createdAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

  UNIQUE INDEX `ExplorationBlueprintVersion_blueprintId_version_key`(`blueprintId`, `version`),
  INDEX `ExplorationBlueprintVersion_orgId_blueprintId_status_idx`(`orgId`, `blueprintId`, `status`),
  PRIMARY KEY (`id`)
) DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE `ExplorationMission` (
  `id` VARCHAR(191) NOT NULL,
  `orgId` VARCHAR(191) NOT NULL,
  `name` VARCHAR(191) NOT NULL,
  `description` VARCHAR(191) NULL,
  `goalPrompt` TEXT NOT NULL,
  `seedUrls` JSON NOT NULL,
  `topicKeywords` JSON NOT NULL,
  `blueprintId` VARCHAR(191) NULL,
  `newsSourceId` VARCHAR(191) NULL,
  `guardrails` JSON NOT NULL,
  `deliveryPolicy` JSON NOT NULL,
  `isActive` BOOLEAN NOT NULL DEFAULT true,
  `createdById` VARCHAR(191) NOT NULL,
  `updatedById` VARCHAR(191) NULL,
  `createdAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updatedAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

  UNIQUE INDEX `ExplorationMission_orgId_name_key`(`orgId`, `name`),
  INDEX `ExplorationMission_orgId_isActive_updatedAt_idx`(`orgId`, `isActive`, `updatedAt`),
  PRIMARY KEY (`id`)
) DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE `ExplorationRun` (
  `id` VARCHAR(191) NOT NULL,
  `orgId` VARCHAR(191) NOT NULL,
  `missionId` VARCHAR(191) NULL,
  `blueprintId` VARCHAR(191) NULL,
  `blueprintVersion` INTEGER NULL,
  `mode` ENUM('production', 'dry_run', 'replay') NOT NULL DEFAULT 'production',
  `status` ENUM('pending', 'planning', 'exploring', 'reflecting', 'paused', 'completed', 'failed', 'canceled', 'budget_exhausted') NOT NULL DEFAULT 'pending',
  `goalPrompt` TEXT NOT NULL,
  `seedUrls` JSON NOT NULL,
  `topicKeywords` JSON NOT NULL,
  `guardrails` JSON NOT NULL,
  `deliveryPolicy` JSON NOT NULL,
  `budgetUsage` JSON NOT NULL,
  `counters` JSON NOT NULL,
  `pagesFetched` INTEGER NOT NULL DEFAULT 0,
  `articlesFound` INTEGER NOT NULL DEFAULT 0,
  `articlesDelivered` INTEGER NOT NULL DEFAULT 0,
  `llmCallsUsed` INTEGER NOT NULL DEFAULT 0,
  `tokensUsed` INTEGER NOT NULL DEFAULT 0,
  `failedNodes` INTEGER NOT NULL DEFAULT 0,
  `stopReason` VARCHAR(191) NULL,
  `lastError` TEXT NULL,
  `startedAt` DATETIME(3) NULL,
  `finishedAt` DATETIME(3) NULL,
  `createdById` VARCHAR(191) NOT NULL,
  `createdAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updatedAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

  INDEX `ExplorationRun_orgId_status_createdAt_idx`(`orgId`, `status`, `createdAt`),
  INDEX `ExplorationRun_orgId_missionId_createdAt_idx`(`orgId`, `missionId`, `createdAt`),
  PRIMARY KEY (`id`)
) DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE `ExplorationNode` (
  `id` VARCHAR(191) NOT NULL,
  `runId` VARCHAR(191) NOT NULL,
  `orgId` VARCHAR(191) NOT NULL,
  `parentNodeId` VARCHAR(191) NULL,
  `url` TEXT NOT NULL,
  `canonicalUrl` TEXT NULL,
  `urlFingerprint` VARCHAR(64) NOT NULL,
  `kind` ENUM('seed', 'hub', 'list', 'article', 'feed', 'unknown') NOT NULL DEFAULT 'unknown',
  `status` ENUM('queued', 'fetching', 'completed', 'skipped', 'failed', 'canceled') NOT NULL DEFAULT 'queued',
  `depth` INTEGER NOT NULL DEFAULT 0,
  `clusterKey` VARCHAR(191) NULL,
  `title` VARCHAR(191) NULL,
  `priorityScore` DOUBLE NOT NULL DEFAULT 0,
  `freshnessScore` DOUBLE NOT NULL DEFAULT 0,
  `qualityScore` DOUBLE NULL,
  `decisionAction` VARCHAR(191) NULL,
  `decisionSource` VARCHAR(191) NULL,
  `decisionReason` TEXT NULL,
  `decisionConfidence` DOUBLE NULL,
  `crawlResultId` VARCHAR(191) NULL,
  `deliveredItemId` VARCHAR(191) NULL,
  `httpStatus` INTEGER NULL,
  `contentSnippet` TEXT NULL,
  `lastError` TEXT NULL,
  `discoveredAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `fetchedAt` DATETIME(3) NULL,
  `createdAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updatedAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

  UNIQUE INDEX `ExplorationNode_runId_urlFingerprint_key`(`runId`, `urlFingerprint`),
  INDEX `ExplorationNode_runId_status_priorityScore_idx`(`runId`, `status`, `priorityScore`),
  INDEX `ExplorationNode_orgId_runId_kind_idx`(`orgId`, `runId`, `kind`),
  PRIMARY KEY (`id`)
) DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE TABLE `ExplorationStep` (
  `id` VARCHAR(191) NOT NULL,
  `runId` VARCHAR(191) NOT NULL,
  `orgId` VARCHAR(191) NOT NULL,
  `sequence` INTEGER NOT NULL,
  `phase` ENUM('observe', 'plan', 'act', 'reflect', 'deliver', 'guardrail') NOT NULL,
  `nodeId` VARCHAR(191) NULL,
  `title` VARCHAR(191) NOT NULL,
  `summary` TEXT NOT NULL,
  `decisionPayload` JSON NULL,
  `metrics` JSON NULL,
  `durationMs` INTEGER NOT NULL DEFAULT 0,
  `error` TEXT NULL,
  `createdAt` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

  UNIQUE INDEX `ExplorationStep_runId_sequence_key`(`runId`, `sequence`),
  INDEX `ExplorationStep_runId_phase_sequence_idx`(`runId`, `phase`, `sequence`),
  PRIMARY KEY (`id`)
) DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

ALTER TABLE `ExplorationBlueprint`
  ADD CONSTRAINT `ExplorationBlueprint_orgId_fkey`
    FOREIGN KEY (`orgId`) REFERENCES `Org`(`id`) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE `ExplorationBlueprintVersion`
  ADD CONSTRAINT `ExplorationBlueprintVersion_orgId_fkey`
    FOREIGN KEY (`orgId`) REFERENCES `Org`(`id`) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE `ExplorationMission`
  ADD CONSTRAINT `ExplorationMission_orgId_fkey`
    FOREIGN KEY (`orgId`) REFERENCES `Org`(`id`) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE `ExplorationRun`
  ADD CONSTRAINT `ExplorationRun_orgId_fkey`
    FOREIGN KEY (`orgId`) REFERENCES `Org`(`id`) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE `ExplorationNode`
  ADD CONSTRAINT `ExplorationNode_orgId_fkey`
    FOREIGN KEY (`orgId`) REFERENCES `Org`(`id`) ON DELETE CASCADE ON UPDATE CASCADE;

ALTER TABLE `ExplorationStep`
  ADD CONSTRAINT `ExplorationStep_orgId_fkey`
    FOREIGN KEY (`orgId`) REFERENCES `Org`(`id`) ON DELETE CASCADE ON UPDATE CASCADE;
