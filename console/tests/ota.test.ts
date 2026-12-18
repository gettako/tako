import { describe, expect, it } from "bun:test"

import type { ApiOtaRun } from "@/lib/api"
import { isOtaRunning, otaCurrentNode } from "@/lib/ota"

const run = (
  state: ApiOtaRun["state"],
  nodes: ApiOtaRun["nodes"]
): ApiOtaRun => ({
  id: "ota-1",
  target: "bbbbbbb",
  state,
  nodes,
})

describe("ota helpers", () => {
  it("polls only while a run is running", () => {
    expect(isOtaRunning(null)).toBe(false)
    expect(isOtaRunning(run("succeeded", []))).toBe(false)
    expect(isOtaRunning(run("running", []))).toBe(true)
  })

  it("points at the node being updated, else the one that stopped the run", () => {
    const working = run("running", [
      { nodeId: "a", name: "a", master: false, state: "succeeded" },
      { nodeId: "b", name: "b", master: false, state: "updating" },
    ])
    expect(otaCurrentNode(working)?.nodeId).toBe("b")
    const stopped = run("failed", [
      { nodeId: "a", name: "a", master: false, state: "rolled_back" },
      { nodeId: "m", name: "m", master: true, state: "skipped" },
    ])
    expect(otaCurrentNode(stopped)?.nodeId).toBe("a")
    expect(otaCurrentNode(run("succeeded", []))).toBeUndefined()
  })
})
