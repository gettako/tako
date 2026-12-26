import { stripTerminalCodes } from "@/lib/terminal-codes"
import {
  DEPLOYMENT_STATUS,
  DEPLOYMENT_STEP_STATUS,
  type DeploymentLogEntry,
  type DeploymentPipelineStep,
  type DeploymentRecord,
  type DeploymentStepName,
} from "@/types/platform"

export const STEP_KEYWORDS: Record<DeploymentStepName, string[]> = {
  Queued: ["dispatch", "grpc", "queued", "request"],
  Clone: ["clone", "archive", "workspace", "stream"],
  Build: ["build", "buildkit", "compile", "dockerfile"],
  "Push/Load image": ["push", "load image", "registry", "pulled"],
  Deploy: ["deploy", "container", "routing", "traefik", "started successfully"],
  "Health check": ["health", "probe", "tcp", "http", "checkz", "check passed"],
  Live: ["live", "ready", "traffic", "cutover"],
}

export const CANONICAL_STEPS: {
  name: DeploymentStepName
  defaultDesc: string
}[] = [
  { name: "Queued", defaultDesc: "Waiting for the node" },
  { name: "Clone", defaultDesc: "Git repository source sync" },
  { name: "Build", defaultDesc: "Docker image compilation" },
  { name: "Push/Load image", defaultDesc: "Image ready in container engine" },
  { name: "Deploy", defaultDesc: "Container instantiation on target node" },
  { name: "Health check", defaultDesc: "Container status and health probe" },
  { name: "Live", defaultDesc: "Proxy routing and cutover active" },
]

function deriveStepsFromLogs(
  logs: DeploymentLogEntry[],
  targetNodeId: string,
  isDeploying: boolean
): DeploymentPipelineStep[] {
  // Identify which canonical steps have appeared in the log stream
  const stepLogsMap = new Map<DeploymentStepName, DeploymentLogEntry[]>()
  for (const step of CANONICAL_STEPS) {
    stepLogsMap.set(step.name, [])
  }

  let latestStepIdx = 0
  let hasFailed = false
  let failedStepIdx = -1

  logs.forEach((log) => {
    const sName = CANONICAL_STEPS.find(
      (cs) => cs.name.toLowerCase() === (log.step || "").toLowerCase()
    )?.name
    if (sName) {
      stepLogsMap.get(sName)?.push(log)
      const idx = CANONICAL_STEPS.findIndex((cs) => cs.name === sName)
      if (idx > latestStepIdx) {
        latestStepIdx = idx
      }
      if (log.level === "error" && !hasFailed) {
        hasFailed = true
        failedStepIdx = idx
      }
    }
  })

  return CANONICAL_STEPS.map((step, idx) => {
    const entries = stepLogsMap.get(step.name) || []
    const firstEntry = entries[0]
    const lastEntry = entries[entries.length - 1]
    const startedAt = firstEntry?.timestamp || undefined
    const description =
      lastEntry?.message ||
      (step.name === "Deploy"
        ? `Container instantiation on node ${targetNodeId}`
        : step.defaultDesc)

    if (hasFailed && idx === failedStepIdx) {
      return {
        name: step.name,
        status: "failed",
        duration: "failed",
        startedAt,
        description,
      }
    }

    if (hasFailed && idx > failedStepIdx) {
      return {
        name: step.name,
        status: "skipped",
        duration: "skipped",
        description: "Skipped due to upstream build failure",
      }
    }

    // A step only counts as done when a log line names that step. A Live
    // line, a later step, or a finished deployment does not retroactively
    // prove the steps in between ran.
    if (entries.length === 0) {
      if (isDeploying && idx > latestStepIdx) {
        return {
          name: step.name,
          status: "pending",
          duration: "pending",
          description,
        }
      }
      return {
        name: step.name,
        status: "skipped",
        duration: "skipped",
        description: "No record for this step",
      }
    }

    if (
      hasFailed ||
      !isDeploying ||
      idx < latestStepIdx ||
      step.name === "Live"
    ) {
      return {
        name: step.name,
        status: "success",
        duration: "done",
        startedAt,
        description,
      }
    }

    return {
      name: step.name,
      status: "running",
      duration: "running",
      startedAt,
      description,
    }
  })
}

const PENDING_STEP_DURATION = "-"

function pendingSteps(targetNodeId: string): DeploymentPipelineStep[] {
  return CANONICAL_STEPS.map((step) => ({
    name: step.name,
    status: DEPLOYMENT_STEP_STATUS.PENDING,
    duration: PENDING_STEP_DURATION,
    description:
      step.name === "Deploy"
        ? `Container instantiation on node ${targetNodeId}`
        : step.defaultDesc,
  }))
}

/**
 * Pipeline steps for one deployment. Every state comes from something the
 * server recorded: the live log stream, the stored step list or the stored
 * log text. With none of those it returns an empty list instead of inventing
 * steps, so the caller can say that nothing was recorded.
 */
export function generateStepsForDeployment(
  dep: DeploymentRecord,
  isCurrentlyDeploying: boolean,
  targetNodeId: string,
  activeLogs?: DeploymentLogEntry[]
): DeploymentPipelineStep[] {
  // Real-time step derivation from streaming deployment logs
  if (activeLogs && activeLogs.length > 0) {
    return deriveStepsFromLogs(activeLogs, targetNodeId, isCurrentlyDeploying)
  }

  // Saved but not yet deployed
  if (
    !isCurrentlyDeploying &&
    (!dep.id || dep.status === DEPLOYMENT_STATUS.PENDING)
  ) {
    return pendingSteps(targetNodeId)
  }

  // Deploying, but no log line has arrived yet
  if (isCurrentlyDeploying) {
    return CANONICAL_STEPS.map((step, idx) => ({
      name: step.name,
      status:
        idx === 0
          ? DEPLOYMENT_STEP_STATUS.RUNNING
          : DEPLOYMENT_STEP_STATUS.PENDING,
      duration: idx === 0 ? "running" : "pending",
      description:
        step.name === "Deploy"
          ? `Container instantiation on node ${targetNodeId}`
          : step.defaultDesc,
    }))
  }

  // Historical deployment with steps recorded by the server
  if (dep.steps && dep.steps.length > 0) {
    return CANONICAL_STEPS.map((canonical) => {
      const recorded = dep.steps?.find(
        (s) => s.name.toLowerCase() === canonical.name.toLowerCase()
      )
      if (recorded) {
        return {
          ...recorded,
          description: recorded.description || canonical.defaultDesc,
        }
      }
      return {
        name: canonical.name,
        status: DEPLOYMENT_STEP_STATUS.SKIPPED,
        duration: PENDING_STEP_DURATION,
        description: "No record for this step",
      }
    })
  }

  // Historical deployment with only stored log text
  const storedLogs = parseRawDeploymentLogs(dep)
  if (storedLogs.length > 0) {
    return deriveStepsFromLogs(storedLogs, targetNodeId, false)
  }

  return []
}

function parseRawDeploymentLogs(dep: DeploymentRecord): DeploymentLogEntry[] {
  if (!dep.rawLogs) return []
  // Agents up to v0.6.5 stored the colors of a build, some as a line of their own.
  const lines = stripTerminalCodes(dep.rawLogs)
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l && !/^\[\d{2}:\d{2}:\d{2}\]\s+\[[^\]]+\]$/.test(l))
  return lines.map((line, index): DeploymentLogEntry => {
    let timestamp = ""
    let step = "Log"
    let msg = line
    const match = line.match(
      /^\[(\d{2}:\d{2}:\d{2})\]\s+\[([^\]]+)\]\s+([\s\S]*)$/
    )
    if (match) {
      timestamp = match[1]
      step = match[2]
      msg = match[3]
    }
    return {
      id: `${dep.id}-log-${index}`,
      timestamp,
      level: /error|failed/i.test(msg)
        ? "error"
        : step === "Live"
          ? "success"
          : "info",
      step,
      message: msg.trim(),
    }
  })
}

/**
 * Log lines for one deployment: the live stream if there is one, otherwise
 * the log text stored with the deployment. Nothing is made up; a deployment
 * without recorded logs returns an empty list.
 */
export function generateLogsForDeployment(
  dep: DeploymentRecord,
  activeLogs: DeploymentLogEntry[]
): DeploymentLogEntry[] {
  if (activeLogs && activeLogs.length > 0) {
    return activeLogs
  }
  return parseRawDeploymentLogs(dep)
}
