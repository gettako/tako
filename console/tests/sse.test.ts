import { afterEach, beforeEach, describe, expect, it } from "bun:test"

import { subscribeSse } from "../lib/api"

const scope = globalThis as Record<string, unknown>
const original = { window: scope.window, EventSource: scope.EventSource }

class FakeEventSource {
  static CLOSED = 2
  static all: FakeEventSource[] = []
  readyState = 0
  onerror: (() => void) | null = null
  constructor() {
    FakeEventSource.all.push(this)
  }
  addEventListener() {}
  close() {
    this.readyState = 2
  }
  fail(readyState: number) {
    this.readyState = readyState
    this.onerror?.()
  }
}

describe("subscribeSse (#321)", () => {
  const originalSetTimeout = globalThis.setTimeout
  const originalClearTimeout = globalThis.clearTimeout
  let timers: (() => void)[]

  beforeEach(() => {
    timers = []
    FakeEventSource.all = []
    scope.window = {}
    scope.EventSource = FakeEventSource
    scope.setTimeout = (run: () => void) => timers.push(run)
    scope.clearTimeout = (id?: number) => {
      if (id) timers[id - 1] = () => {}
    }
  })
  afterEach(() => {
    Object.assign(scope, original)
    globalThis.setTimeout = originalSetTimeout
    globalThis.clearTimeout = originalClearTimeout
  })

  it("opens a new stream when the browser gave up", () => {
    subscribeSse("/events/nodes")
    FakeEventSource.all[0].fail(FakeEventSource.CLOSED)
    expect(FakeEventSource.all).toHaveLength(1)
    timers.forEach((run) => run())
    expect(FakeEventSource.all).toHaveLength(2)
  })

  it("leaves a stream alone that the browser reconnects itself", () => {
    subscribeSse("/events/nodes")
    FakeEventSource.all[0].fail(0)
    expect(timers).toHaveLength(0)
  })

  it("does not reconnect after it was closed", () => {
    const close = subscribeSse("/events/nodes")
    FakeEventSource.all[0].fail(FakeEventSource.CLOSED)
    close()
    timers.forEach((run) => run())
    expect(FakeEventSource.all).toHaveLength(1)
  })
})
