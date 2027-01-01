import { describe, expect, it } from "bun:test"

import { adaptDeployment } from "../lib/adapters"
import { ApiError } from "../lib/api"
import {
  canRollbackDeployment,
  DEPLOYMENT_STATUS_FILTER_OPTIONS,
  formatRollbackError,
  getDeploymentStatusMeta,
  normalizeDeploymentStatus,
} from "../lib/status"
import { DEPLOYMENT_STATUS } from "../types/platform"

describe("normalizeDeploymentStatus", () => {
  it("maps backend live/healthy/success to SUCCESS", () => {
    expect(normalizeDeploymentStatus("live")).toBe(DEPLOYMENT_STATUS.SUCCESS)
    expect(normalizeDeploymentStatus("healthy")).toBe(DEPLOYMENT_STATUS.SUCCESS)
    expect(normalizeDeploymentStatus("success")).toBe(DEPLOYMENT_STATUS.SUCCESS)
  })

  it("maps superseded to SUPERSEDED", () => {
    expect(normalizeDeploymentStatus("superseded")).toBe(
      DEPLOYMENT_STATUS.SUPERSEDED
    )
    expect(normalizeDeploymentStatus("SUPERSEDED")).toBe(
      DEPLOYMENT_STATUS.SUPERSEDED
    )
  })

  it("maps failed/error/failed_rolled_back to FAILED", () => {
    expect(normalizeDeploymentStatus("failed")).toBe(DEPLOYMENT_STATUS.FAILED)
    expect(normalizeDeploymentStatus("error")).toBe(DEPLOYMENT_STATUS.FAILED)
    expect(normalizeDeploymentStatus("failed_rolled_back")).toBe(
      DEPLOYMENT_STATUS.FAILED
    )
  })

  it("maps queued/building/deploying to BUILDING", () => {
    expect(normalizeDeploymentStatus("queued")).toBe(DEPLOYMENT_STATUS.BUILDING)
    expect(normalizeDeploymentStatus("building")).toBe(
      DEPLOYMENT_STATUS.BUILDING
    )
    expect(normalizeDeploymentStatus("deploying")).toBe(
      DEPLOYMENT_STATUS.BUILDING
    )
  })

  it("falls back safely to PENDING on unknown or empty values", () => {
    expect(normalizeDeploymentStatus("unknown_future_state")).toBe(
      DEPLOYMENT_STATUS.PENDING
    )
    expect(normalizeDeploymentStatus("")).toBe(DEPLOYMENT_STATUS.PENDING)
    expect(normalizeDeploymentStatus(null)).toBe(DEPLOYMENT_STATUS.PENDING)
    expect(normalizeDeploymentStatus(undefined)).toBe(DEPLOYMENT_STATUS.PENDING)
  })
})

describe("getDeploymentStatusMeta", () => {
  it("returns neutral badge styling for superseded (neither error nor live green)", () => {
    const meta = getDeploymentStatusMeta(DEPLOYMENT_STATUS.SUPERSEDED)
    expect(meta.label).toBe("Superseded")
    expect(meta.tone).toBe("neutral")
    expect(meta.badgeClass).not.toContain("emerald")
    expect(meta.badgeClass).not.toContain("rose")
    expect(meta.isRollbackEligible).toBe(true)
  })

  it("returns success green styling for live/success", () => {
    const meta = getDeploymentStatusMeta("live")
    expect(meta.label).toBe("Live")
    expect(meta.tone).toBe("success")
    expect(meta.badgeClass).toContain("emerald")
    expect(meta.isRollbackEligible).toBe(true)
  })

  it("returns error styling and disables rollback for failed", () => {
    const meta = getDeploymentStatusMeta(DEPLOYMENT_STATUS.FAILED)
    expect(meta.label).toBe("Failed")
    expect(meta.tone).toBe("error")
    expect(meta.badgeClass).toContain("rose")
    expect(meta.isRollbackEligible).toBe(false)
  })

  it("handles unknown status strings safely without throwing", () => {
    const meta = getDeploymentStatusMeta("archived_v2")
    expect(meta.status).toBe(DEPLOYMENT_STATUS.PENDING)
    expect(meta.label).toBe("Unknown")
    expect(meta.tone).toBe("neutral")
    expect(meta.isRollbackEligible).toBe(false)
  })

  it("exposes Superseded in deployment status filter options", () => {
    expect(
      DEPLOYMENT_STATUS_FILTER_OPTIONS.some(
        (opt) => opt.value === DEPLOYMENT_STATUS.SUPERSEDED
      )
    ).toBe(true)
  })
})

describe("canRollbackDeployment", () => {
  it("allows rollback to a superseded deployment when idle", () => {
    expect(
      canRollbackDeployment(
        { id: "dep-1", status: DEPLOYMENT_STATUS.SUPERSEDED },
        { activeDeploymentId: "dep-2", isDeploying: false }
      )
    ).toBe(true)
  })

  it("blocks rollback to a failed, building, or pending deployment", () => {
    expect(
      canRollbackDeployment({ id: "dep-f", status: DEPLOYMENT_STATUS.FAILED })
    ).toBe(false)
    expect(
      canRollbackDeployment({ id: "dep-b", status: DEPLOYMENT_STATUS.BUILDING })
    ).toBe(false)
    expect(
      canRollbackDeployment({ id: "dep-p", status: DEPLOYMENT_STATUS.PENDING })
    ).toBe(false)
  })

  // #691: the server refuses a version that was never seen working.
  it("blocks rollback to a deployment that was rolled back", () => {
    expect(
      canRollbackDeployment({
        id: "dep-r",
        status: DEPLOYMENT_STATUS.ROLLED_BACK,
      })
    ).toBe(false)
  })

  it("blocks rollback while another deployment is in flight or targeting the active release", () => {
    expect(
      canRollbackDeployment(
        { id: "dep-1", status: DEPLOYMENT_STATUS.SUPERSEDED },
        { activeDeploymentId: "dep-2", isDeploying: true }
      )
    ).toBe(false)
    expect(
      canRollbackDeployment(
        { id: "dep-2", status: DEPLOYMENT_STATUS.SUCCESS },
        { activeDeploymentId: "dep-2", isDeploying: false }
      )
    ).toBe(false)
  })
})

describe("formatRollbackError", () => {
  it("formats 404 deployment-not-found clearly", () => {
    const msg = formatRollbackError(new ApiError("deployment not found", 404))
    expect(msg.toLowerCase()).toContain("not found")
  })

  it("formats 400 invalid rollback target clearly", () => {
    const msg = formatRollbackError(
      new ApiError("cannot rollback to failed deployment", 400)
    )
    expect(msg).toContain("cannot rollback to failed deployment")
  })

  it("handles non-ApiError values safely", () => {
    expect(formatRollbackError(new Error("boom"))).toBe("boom")
    expect(formatRollbackError("unexpected")).toContain("Rollback failed")
  })
})

describe("adaptDeployment with superseded status", () => {
  it("preserves superseded status from backend API payload", () => {
    const record = adaptDeployment({
      id: "dep-old",
      serviceId: "srv-1",
      commitHash: "9c7028d1234",
      commitMessage: "Initial deploy",
      branch: "main",
      author: "admin",
      status: "superseded",
      url: "https://demo.example.com",
      steps: [],
      durationMs: 12000,
      startedAt: new Date().toISOString(),
      createdAt: new Date().toISOString(),
    })
    expect(record.status).toBe(DEPLOYMENT_STATUS.SUPERSEDED)
  })
})
