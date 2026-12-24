import { describe, expect, it } from "bun:test"

import type { ApiChannelInfo, ApiOtaRun } from "@/lib/api"
import {
  channelMove,
  channelMoveBlocked,
  isOtaRunning,
  otaCurrentNode,
  otaNodesToShow,
  otaSummary,
} from "@/lib/ota"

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

describe("channel move", () => {
  const info: ApiChannelInfo = {
    channel: "nightly",
    schemaVersion: 16,
    protocolVersion: 1,
    options: [
      { channel: "stable", allowed: false, reason: "schema 15, runs 16" },
      { channel: "nightly", current: true, allowed: false },
    ],
  }

  it("is a move only to the other channel", () => {
    expect(channelMove(info, null)).toBeUndefined()
    expect(channelMove(info, "nightly")).toBeUndefined()
    expect(channelMove(null, "stable")).toBeUndefined()
    expect(channelMove(info, "stable")?.reason).toBe("schema 15, runs 16")
  })

  it("cannot start when the server refuses it", () => {
    expect(channelMoveBlocked(channelMove(info, "stable"), true)).toBe(true)
  })

  it("waits for confirmation when the move needs one", () => {
    const move = {
      channel: "nightly" as const,
      allowed: true,
      requiresConfirmation: true,
    }
    expect(channelMoveBlocked(move, false)).toBe(true)
    expect(channelMoveBlocked(move, true)).toBe(false)
    expect(
      channelMoveBlocked({ channel: "stable", allowed: true }, false)
    ).toBe(false)
  })

  it("does not block a plain update", () => {
    expect(channelMoveBlocked(undefined, false)).toBe(false)
  })
})

describe("a run in one line", () => {
  const states = [
    ...Array(7).fill("succeeded"),
    "failed",
    "skipped",
    "skipped",
  ] as const
  const run = {
    id: "r",
    target: "0123456789",
    state: "failed" as const,
    nodes: states.map((state, i) => ({
      nodeId: `n${i}`,
      name: `n${i}`,
      master: false,
      state,
    })),
  }

  it("counts what went well and what did not", () => {
    expect(otaSummary(run)).toBe("7 of 10 updated, 1 failed, 2 skipped")
  })

  it("only the node that needs a look is listed", () => {
    expect(otaNodesToShow(run).map((n) => n.nodeId)).toEqual(["n7"])
  })
})
