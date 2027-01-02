import {
  describeCondition,
  operatorOf,
  operatorOptions,
  readOperator,
} from "@/lib/fugu-rules"
import type { FuguCondition, FuguField } from "@/services/fugu.service"
import { afterEach, describe, expect, it, mock } from "bun:test"

import { actionMessage } from "@/lib/action-messages"
import {
  activeRules,
  axisTop,
  banOptions,
  describeFuguAction,
  describeFuguTest,
  describeHealth,
  describeImpact,
  describeProtection,
  isOwnRule,
  parseLines,
  attackKinds,
  describeRepeats,
  describeRule,
  fillHours,
  fuguVerdict,
  matchedProfile,
  requestParts,
  formatMemory,
  fuguSettings,
  isExcluded,
  skippableFields,
  memoryWarning,
  readableUrl,
  retentionOptions,
} from "@/lib/fugu"
import {
  getFuguEvents,
  removeNodeFugu,
  saveServiceFugu,
  type FuguEvent,
  type FuguExclusion,
  type FuguNode,
  type FuguTest,
  type ServiceFugu,
} from "@/services/fugu.service"

const event: FuguEvent = {
  seq: 7,
  id: "e7",
  serviceId: "s1",
  serviceName: "Shop",
  projectId: "p1",
  at: "2026-12-27T10:00:00Z",
  action: "blocked",
  clientIp: "203.0.113.7",
  method: "GET",
  host: "shop.test",
  path: "/notes/1",
  rules: [
    { name: "native_rule:942100", variables: ["ARGS.q"] },
    { name: "native_rule:942100", variables: ["ARGS.r"] },
    { name: "crowdsecurity/vpatch-git-config", variables: [] },
  ],
}

const saved: ServiceFugu = {
  mode: "block",
  profile: "standard",
  failClosed: false,
  ban: "",
  exclusions: [],
  node: {
    installed: true,
    applying: false,
    queued: false,
    removing: false,
    error: "",
    usage: {},
    rules: {},
  },
  bans: [],
}

describe("the parts of a request", () => {
  const caught = (variables: string[]) =>
    requestParts({
      path: "/a%20b",
      query: "id=1%27+OR+1&page=2&flag",
      userAgent: "sqlmap",
      rules: [{ name: "native_rule:942100", variables }],
    } as FuguEvent)

  it("are readable, with what matched marked", () => {
    const parts = caught(["ARGS.id", "ARGS.content"])
    expect(parts.path).toEqual({ value: "/a b", matched: false })
    expect(parts.query).toEqual([
      { name: "id", value: "1' OR 1", matched: true },
      { name: "page", value: "2", matched: false },
      { name: "flag", value: "", matched: false },
    ])
    // A field of a body: Fugu names it and keeps nothing of it.
    expect(parts.unseen).toEqual(["ARGS.content"])
  })

  it("are all marked when the whole address matched", () => {
    const parts = caught(["REQUEST_URI", "REQUEST_HEADERS.User-Agent"])
    expect([parts.path, ...parts.query].every((p) => p.matched)).toBe(true)
    expect(parts.userAgent?.matched).toBe(true)
    expect(parts.unseen).toEqual([])
  })
})

it("has one verdict, whatever the reason", () => {
  expect(fuguVerdict("banned")).toBe("banned")
  expect(fuguVerdict("engine_timeout_blocked")).toBe("blocked")
  expect(fuguVerdict("would_ban")).toBe("allowed")
})

it("names the profile that caught a request", () => {
  const by = (...names: string[]) =>
    matchedProfile(names.map((name) => ({ name, variables: [] })))
  expect(by("crowdsecurity/vpatch-env-access")).toBe("Standard")
  expect(by("crowdsecurity/vpatch-env-access", "native_rule:942100")).toBe(
    "Strict"
  )
  expect(by("protocol error")).toBeUndefined()
})

describe("an attack", () => {
  it("can be read as it was meant", () => {
    expect(readableUrl("a.test/x+y?id=1%27+OR+%271%27%3D%271")).toBe(
      "a.test/x+y?id=1' OR '1'='1"
    )
    expect(readableUrl("a.test/?a=%ff&b=%C3%A9&c=100%")).toBe(
      "a.test/?a=%ff&b=\u00e9&c=100%"
    )
  })

  it("has the kind its rule looks for", () => {
    expect(describeRule("native_rule:942100")).toBe("SQLi")
    expect(describeRule("native_rule:932100")).toBe("RCE")
    expect(describeRule("crowdsecurity/vpatch-env-access")).toBe(
      "Virtual patch"
    )
    expect(describeRule("crowdsecurity/vpatch-CVE-2017-9841")).toBe(
      "CVE-2017-9841"
    )
    expect(describeRule("native_rule:200002")).toBeUndefined()
  })

  it("says how often it came, and in what time", () => {
    const at = "2026-12-28T10:04:00Z"
    expect(describeRepeats({ at })).toBe("1×")
    expect(describeRepeats({ at, since: at, count: 3 })).toBe("3×")
    expect(
      describeRepeats({ at, since: "2026-12-28T10:00:00Z", count: 38 })
    ).toBe("38× in 4m")
    expect(
      describeRepeats({ at, since: "2026-12-27T08:00:00Z", count: 12_480 })
    ).toBe("12K× in 1d")
  })

  it("is counted in every hour up to now, also in those without any", () => {
    const now = new Date("2026-12-28T10:30:00Z")
    const hours = fillHours(
      [
        { at: "2026-12-26T00:00:00Z", stopped: 9, banned: 0, passed: 9 },
        { at: "2026-12-27T11:00:00Z", stopped: 1, banned: 0, passed: 0 },
        { at: "2026-12-28T10:00:00Z", stopped: 2, banned: 1, passed: 3 },
      ],
      1,
      now
    )
    expect(hours).toHaveLength(24)
    expect(hours[0]).toMatchObject({ blocked: 1, passed: 0 })
    expect(hours[1]).toMatchObject({ blocked: 0, passed: 0 })
    expect(hours[23]).toEqual({
      at: new Date("2026-12-28T10:00:00Z"),
      blocked: 1,
      banned: 1,
      passed: 3,
    })
    expect([0, 1, 3, 10, 11, 60, 5000].map(axisTop)).toEqual([
      1, 1, 5, 10, 20, 100, 5000,
    ])
  })

  it("names each kind once, and an unknown rule only when there is no kind", () => {
    const rules = (...names: string[]) =>
      names.map((name) => ({ name, variables: [] }))
    expect(
      attackKinds(
        rules(
          "native_rule:942100",
          "native_rule:942190",
          "native_rule:941100",
          "native_rule:200002"
        )
      )
    ).toEqual(["SQLi", "XSS"])
    expect(attackKinds(rules("protocol error"))).toEqual(["protocol error"])
    expect(attackKinds([])).toEqual([])
  })
})

describe("skipped rules", () => {
  it("cover one path, or all below it but not the path itself", () => {
    const rule = "native_rule:942100"
    const one = [{ path: "/notes", rule }]
    const below = [{ path: "/notes/*", rule }]
    expect(isExcluded(one, "/notes", rule)).toBe(true)
    expect(isExcluded(one, "/notes/1", rule)).toBe(false)
    expect(isExcluded(below, "/notes/1", rule)).toBe(true)
    expect(isExcluded(below, "/notes", rule)).toBe(false)
    expect(isExcluded(below, "/notes-old", rule)).toBe(false)
    expect(isExcluded(below, "/notes/1", "other")).toBe(false)
  })

  it("leave the other rules of an event, each named once", () => {
    const names = (exclusions: FuguExclusion[]) =>
      activeRules(event, exclusions).map((rule) => rule.name)
    expect(names([])).toEqual([
      "native_rule:942100",
      "crowdsecurity/vpatch-git-config",
    ])
    expect(names([{ path: "/notes/*", rule: "native_rule:942100" }])).toEqual([
      "crowdsecurity/vpatch-git-config",
    ])
  })
})

describe("a rule skipped in one field", () => {
  const rule = "native_rule:942100"
  const caught = (...variables: string[]): FuguEvent => ({
    ...event,
    path: "/edit",
    rules: [{ name: rule, variables }],
  })
  const off = [{ path: "/edit", rule, field: "ARGS.text" }]

  it("is offered only when it matched nothing but named fields", () => {
    const fields = (...variables: string[]) =>
      skippableFields({ name: rule, variables })
    expect(fields("ARGS.text", "ARGS.json.a.0", "ARGS.text")).toEqual([
      "ARGS.text",
      "ARGS.json.a.0",
    ])
    expect(fields()).toEqual([])
    expect(fields("ARGS.text", "ARGS")).toEqual([])
    expect(fields("REQUEST_FILENAME")).toEqual([])
  })

  it("still applies to other fields and paths", () => {
    expect(activeRules(caught("ARGS.text"), off)).toEqual([])
    expect(activeRules(caught("ARGS.text", "ARGS.id"), off)).toHaveLength(1)
    expect(activeRules(caught("ARGS"), off)).toHaveLength(1)
    expect(isExcluded(off, "/edit", rule)).toBe(false)
    expect(isExcluded(off, "/login", rule, "ARGS.text")).toBe(false)
  })
})

describe("settings", () => {
  it("keep a ban that was set through the API", () => {
    expect(banOptions("30m").map((o) => o.label)).toEqual([
      "Never",
      "30 minutes",
      "4 hours",
    ])
    expect(banOptions("1h").at(-1)).toEqual({ id: "1h", label: "1 hour" })
  })

  it("go back without the state of the node", () => {
    expect(fuguSettings(saved)).not.toHaveProperty("node")
  })
})

it("an unknown action keeps its name", () => {
  expect(describeFuguAction("blocked").refused).toBe(true)
  expect(describeFuguAction("body_too_large_blocked").refused).toBe(true)
  expect(describeFuguAction("body_too_large").refused).toBeUndefined()
  expect(describeFuguAction("new_action")).toEqual({ label: "new_action" })
})

it("the toasts name what changed", () => {
  expect(actionMessage("PUT", "/services/s/fugu")).toBe("Fugu settings saved")
  expect(actionMessage("POST", "/nodes/n/fugu")).toBe(
    "Fugu installation started"
  )
  expect(actionMessage("DELETE", "/nodes/n/fugu")).toBe("Fugu uninstalled")
})

it("shows less than a megabyte as such", () => {
  expect([0, 1, 105].map(formatMemory)).toEqual(["< 1 MB", "1 MB", "105 MB"])
})

describe("memory for an install", () => {
  it("warns when too little is free, whatever the size of the node", () => {
    expect(memoryWarning({ totalMemoryGb: 1, memoryPercent: 60 })).toContain(
      "410 MB of memory free"
    )
    expect(memoryWarning({ totalMemoryGb: 8, memoryPercent: 95 })).toContain(
      "410 MB of memory free"
    )
  })

  it("says nothing with enough of it, or before the node reported any", () => {
    expect(
      memoryWarning({ totalMemoryGb: 1, memoryPercent: 50 })
    ).toBeUndefined()
    expect(
      memoryWarning({ totalMemoryGb: 0, memoryPercent: 0 })
    ).toBeUndefined()
    expect(
      memoryWarning({ totalMemoryGb: 1, memoryPercent: 0 })
    ).toBeUndefined()
  })
})

describe("requests to the server", () => {
  const originalFetch = global.fetch
  afterEach(() => {
    global.fetch = originalFetch
  })

  it("name the filters, the page and what to delete", async () => {
    const calls: string[] = []
    global.fetch = mock(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? "GET"} ${url} ${init?.body ?? ""}`.trim())
      return new Response("[]", {
        headers: { "content-type": "application/json" },
      })
    }) as unknown as typeof fetch

    await getFuguEvents({ service: "s", search: "a b&c", result: "banned" })
    await getFuguEvents({}, 7)
    await removeNodeFugu("n", true)
    const settings = fuguSettings(saved)
    await saveServiceFugu("s", settings)
    expect(calls).toEqual([
      "GET /api/v1/fugu/events?service=s&search=a+b%26c&result=banned",
      "GET /api/v1/fugu/events?before=7",
      "DELETE /api/v1/nodes/n/fugu?purge=true",
      `PUT /api/v1/services/s/fugu ${JSON.stringify(settings)}`,
    ])
  })
})

describe("the health of Fugu", () => {
  const now = new Date("2027-01-01T12:00:00Z")
  const node = (over: Partial<FuguNode> = {}): FuguNode => ({
    installed: true,
    applying: false,
    queued: false,
    removing: false,
    error: "",
    health: "running",
    healthSince: "2027-01-01T11:48:00Z",
    usage: {},
    rules: {},
    ...over,
  })
  const service = (
    over: Partial<FuguNode>,
    settings: Partial<ServiceFugu> = {}
  ): ServiceFugu => ({
    mode: "block",
    profile: "standard",
    failClosed: false,
    ban: "",
    exclusions: [],
    bans: [],
    ...settings,
    node: node(over),
  })

  it("says since when something is wrong", () => {
    expect(describeHealth(node(), now)).toBe("Running")
    expect(describeHealth(node({ health: "engine_down" }), now)).toBe(
      "CrowdSec down for 12m"
    )
    expect(
      describeHealth(node({ health: "degraded", healthSince: undefined }), now)
    ).toBe("Degraded")
  })

  it("says what it means for the requests of a service", () => {
    const engine = { health: "engine_down" } as const
    const down = { health: "down" } as const
    const says = (...args: Parameters<typeof service>) =>
      describeProtection(service(...args), now)
    expect(says({})).toBeUndefined()
    expect(says({ installed: false, health: undefined })).toContain("no Fugu")
    expect(says(engine)).toContain("not checked")
    expect(says(engine, { failClosed: true })).toContain("refused")
    expect(says(engine, { failClosed: true, mode: "monitor" })).toContain(
      "not checked"
    )
    expect(says(down, { failClosed: true, mode: "monitor" })).toContain(
      "refused"
    )
    expect(says({ health: "degraded" })).toContain("CrowdSec was down")
    expect(says({ health: "degraded", error: "x" })).toContain("last change")
  })
})

describe("how long caught requests are kept", () => {
  it("offers the usual times, with another one that is set", () => {
    const labels = (days: number) => retentionOptions(days).map((o) => o.label)
    expect(labels(14)[0]).toBe("1 day")
    expect(labels(14)).toHaveLength(6)
    expect(labels(10).slice(2, 5)).toEqual(["7 days", "10 days", "14 days"])
  })
})

describe("a rule of the operator", () => {
  it("is no rule to skip", () => {
    expect(describeRule("fugu:01A")).toBe("Your rule")
    expect(isOwnRule("fugu:01A")).toBe(true)
    expect(isOwnRule("native_rule:942100")).toBe(false)
  })

  it("has one value per line, spaces included", () =>
    expect(parseLines(" /a \n\n/b c\n/a")).toEqual(["/a", "/b c"]))

  it.each([
    [
      { field: "ip", is: "in", value: "192.0.2.7/32" },
      "Source IP in CIDR 192.0.2.7",
    ],
    [{ field: "path", is: "contains", value: "/a, b" }, "Path contains /a, b"],
    [
      { field: "ip", is: "country", not: true, value: "ID,SG" },
      "Source IP not in country Indonesia, Singapore",
    ],
    [
      { field: "ip", is: "asn", value: "7713,15169" },
      "Source IP in ASN 7713, 15169",
    ],
  ] as [FuguCondition, string][])("%o", (condition, text) =>
    expect(describeCondition(condition)).toBe(text)
  )

  it("reads every operator it offers", () => {
    const pro = { isPro: true, denies: true }
    for (const { value, disabled } of operatorOptions("ip", pro)) {
      if (!disabled) expect(operatorOf(readOperator(value))).toBe(value)
    }
    const disabled = (field: FuguField, given: typeof pro) =>
      operatorOptions(field, given).filter((o) => o.disabled).length
    expect(disabled("ip", pro)).toBe(2)
    expect(disabled("ip", { ...pro, isPro: false })).toBe(6)
    expect(disabled("ip", { ...pro, denies: false })).toBe(6)
    expect(disabled("path", { isPro: false, denies: false })).toBe(0)
  })
})

describe("a test of the protection", () => {
  const say = (
    results: FuguTest["samples"][number]["result"][],
    more: Partial<FuguTest> = {}
  ) =>
    describeFuguTest({
      domain: "shop.test",
      mode: "block",
      profile: "standard",
      samples: results.map((result) => ({ name: "known_hole", result })),
      ...more,
    })

  it("is no failure when Standard lets in what it does not look for", () => {
    expect(say(["blocked", "expected", "expected"])).toEqual({
      ok: true,
      text: "Fugu blocks attacks on shop.test.",
    })
  })

  it("names Monitor as the reason", () => {
    const seen = say(["caught", "expected", "expected"], { mode: "monitor" })
    expect(seen).toEqual({
      ok: true,
      text: "Fugu sees attacks on shop.test and lets them in, because the mode is Monitor.",
    })
    expect(say(["caught", "caught", "caught"]).ok).toBe(false)
  })

  it("is never good news when something is in the way", () => {
    expect(say(["missed", "missed", "missed"]).text).toContain("any of the 3")
    expect(say(["blocked", "missed", "blocked"]).text).toContain("1 of the 3")
    expect(say(["missed", "untested", "untested"]).ok).toBe(false)
    expect(say(["untested", "untested", "untested"]).ok).toBe(false)
    const elsewhere = say(["blocked", "blocked", "blocked"], {
      domainProblem: "It has no DNS record",
    })
    expect(elsewhere.ok).toBe(false)
    expect(elsewhere.text).toEndWith("It has no DNS record.")
  })
})

describe("describeImpact", () => {
  const impact = {
    of: "strict",
    requests: 0,
    addresses: 0,
    pathCount: 0,
  } as const
  const since = "2027-01-01T12:00:00Z"

  it("says what a trial does before the first one", () => {
    expect(describeImpact({ ...impact, paths: [] })).toStartWith("For 7 days")
  })

  it("counts, and says whether the trial goes on", () => {
    expect(
      describeImpact({ ...impact, paths: [], since, requests: 1, addresses: 1 })
    ).toBe(
      "Strict would have refused 1 request from 1 address since Jan 01, 2027. The trial is over."
    )
    expect(
      describeImpact({
        ...impact,
        paths: [],
        since,
        until: "2027-01-08T12:00:00Z",
      })
    ).toBe(
      "Strict would have refused nothing since Jan 01, 2027. The trial ends on Jan 08, 2027."
    )
    expect(
      describeImpact({
        ...impact,
        of: "block",
        paths: [],
        since,
        requests: 2,
        addresses: 1,
      })
    ).toBe(
      "Block would have refused 2 requests from 1 address since Jan 01, 2027."
    )
  })
})
