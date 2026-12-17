import { afterEach, describe, expect, it, mock } from "bun:test"

import { manualUninstallCommand, nodeRemovalQuery } from "../lib/node-removal"
import { deleteNode } from "../services/nodes.service"

const originalFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = originalFetch
})

describe("node removal (#uninstaller)", () => {
  it("maps each mode to the API query", () => {
    expect(nodeRemovalQuery({ mode: "detach" })).toBe("?force=true")
    expect(nodeRemovalQuery({ mode: "uninstall" })).toBe("?uninstall=true")
    expect(nodeRemovalQuery({ mode: "uninstall", purge: true })).toBe(
      "?uninstall=true&purge=true"
    )
  })

  it("never purges when only detaching", () => {
    expect(nodeRemovalQuery({ mode: "detach", purge: true })).toBe(
      "?force=true"
    )
  })

  it("offers the matching command for an offline machine", () => {
    expect(manualUninstallCommand(false)).toContain("--uninstall")
    expect(manualUninstallCommand(false)).not.toContain("--purge")
    expect(manualUninstallCommand(true)).toContain("--uninstall --purge")
  })

  it("sends the uninstall flags on DELETE /nodes/{id}", async () => {
    const fetchMock = mock(async () => new Response("{}", { status: 200 }))
    globalThis.fetch = fetchMock as unknown as typeof fetch

    await deleteNode("w1", { mode: "uninstall", purge: true })

    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ]
    expect(String(url)).toContain("/nodes/w1?uninstall=true&purge=true")
    expect(init.method).toBe("DELETE")
  })
})
