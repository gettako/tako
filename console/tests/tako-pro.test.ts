import { describe, expect, it } from "bun:test"

import { withoutRules } from "@/lib/fugu"
import {
  canOpenFeature,
  describeDowntime,
  describeLicense,
  describeStopped,
  describePeriod,
  hasFeature,
  mainBrand,
  orderUrl,
  pageLogo,
  pageName,
  trialUrl,
} from "@/lib/tako-pro"
import {
  fuguReportUrl,
  fuguYearUrl,
  type StatusPage,
  type TakoProStatus,
} from "@/services/tako-pro.service"

const status: TakoProStatus = {
  phase: "active",
  pro: true,
  plan: "pro",
  maxNodes: 3,
  nodesInUse: 3,
  expiresAt: "2028-01-15",
  reportName: "",
  weeklyOff: false,
  online: "check-in",
}

it("orders and tries a license for this installation", () => {
  expect(orderUrl("0123abcd")).toBe(
    "https://lic.gettako.dev/order?installation=0123abcd"
  )
  expect(trialUrl("0123abcd")).toBe(
    "https://lic.gettako.dev/trial?installation=0123abcd"
  )
})

describe("the features of Tako Pro", () => {
  const ended = {
    ...status,
    phase: "ended" as const,
    pro: false,
    licenseId: "l1",
  }

  it("are those it lists, and a new name changes nothing", () => {
    const some = { ...status, features: ["reports", "a-new-one"] }
    expect(hasFeature(some, "reports")).toBe(true)
    expect(hasFeature(some, "review")).toBe(false)
    expect(canOpenFeature(some, "status-pages")).toBe(false)
  })

  it("are all of its time when it sends no list", () => {
    expect(hasFeature(status, "review")).toBe(true)
    expect(hasFeature(status, "network-rules")).toBe(true)
    expect(hasFeature(undefined, "review")).toBe(false)
    expect(hasFeature(status, "slow-alerts")).toBe(false)
  })

  it("end with the license, but what is there can be opened", () => {
    for (const it of [ended, { ...ended, features: [] }]) {
      expect(hasFeature(it, "reports")).toBe(false)
      expect(canOpenFeature(it, "reports")).toBe(true)
    }
    // It was not there yet in one that sends no list.
    expect(canOpenFeature(ended, "report-year")).toBe(false)
    expect(canOpenFeature({ ...ended, features: [] }, "report-year")).toBe(true)
    const never = { ...status, phase: "none" as const, pro: false }
    expect(canOpenFeature(never, "reports")).toBe(false)
  })
})

describe("a license", () => {
  const at = (day: string, change: Partial<TakoProStatus> = {}) =>
    describeLicense({ ...status, ...change }, new Date(day))

  it("says what holds today", () => {
    expect(at("2027-06-01")).toEqual({
      plan: "Pro",
      dateLabel: "Valid Until",
      date: "15 Jan 2028",
      nodes: "3 of 3",
      warn: false,
      hasNoGrace: false,
      notes: [],
    })
    expect(at("2027-12-20")).toMatchObject({ dateLabel: "Ends On", warn: true })
    expect(
      at("2028-01-20", { phase: "grace", until: "2028-02-15T00:00:00Z" })
    ).toMatchObject({
      dateLabel: "Ended On",
      warn: true,
      notes: ["Reports and alerts go on until 14 February 2028."],
    })
    expect(
      at("2028-03-01", { phase: "ended", pro: false })?.notes[0]
    ).toContain("the old ones can still be read.")
  })

  it("has no figures when it does not count", () => {
    expect(at("2027-06-01", { phase: "invalid" })).toBeUndefined()
    expect(at("2027-06-01", { phase: "revoked" })).toBeUndefined()
    expect(
      at("2027-06-01", { phase: "none", expiresAt: undefined })
    ).toBeUndefined()
  })

  it("says shortly before that Pro ends without grace", () => {
    const trial = { expiresAt: "2027-06-14", until: "2027-06-15T00:00:00Z" }
    expect(at("2027-06-01", trial)).toMatchObject({
      warn: false,
      hasNoGrace: true,
      notes: [],
    })
    const note = (now: string) => at(now, trial)?.notes[0]
    expect(note("2027-06-12T09:00:00Z")).toStartWith("Tako Pro ends in 3 days.")
    expect(note("2027-06-14T09:00:00Z")).toContain("in less than a day.")
    // With days of grace nothing stops yet.
    const paid = { ...trial, until: "2027-07-15T00:00:00Z" }
    expect(at("2027-06-12", paid)).toMatchObject({ warn: true, notes: [] })
  })

  it("names what stopped with its end", () => {
    const rule = (...is: ("country" | "path")[]) => ({
      action: "deny" as const,
      enabled: true,
      any: is.map((is) => [
        is === "path"
          ? { field: "path" as const, is: "below" as const, value: "/a" }
          : { field: "ip" as const, is, value: "ID" },
      ]),
    })
    expect(
      describeStopped({
        pages: 2,
        mailings: 1,
        rules: [
          rule("country"),
          rule("country", "path"),
          rule("path"),
          { ...rule("country"), enabled: false },
          { ...rule("country"), action: "allow" },
        ],
        sharesBans: true,
      })
    ).toEqual([
      "2 status pages are offline.",
      "1 report is no longer sent by email.",
      "1 rule on countries or networks stops nobody.",
      "Services no longer share their bans.",
    ])
    expect(describeStopped({})).toEqual([])
  })

  it("never threatens over nodes", () => {
    const more = at("2027-06-01", { nodesInUse: 5 })
    expect(more).toMatchObject({ nodes: "5 of 3", warn: false })
    expect(more?.notes[0]).toContain("Everything keeps working.")
  })
})

it("says how long a service was down", () => {
  for (const [seconds, text] of [
    [0, "None"],
    [59, "Less than a minute"],
    [60, "1 minute"],
    [22 * 60 + 30, "22 minutes"],
    [3600, "1 hour"],
    [2 * 3600 + 60, "2 hours 1 minute"],
    [27 * 3600 + 120, "1 day 3 hours"],
    [48 * 3600 + 120, "2 days"],
  ] as const) {
    expect(describeDowntime(seconds)).toBe(text)
  }
})

describe("a period", () => {
  const period = (first: string, end: string) =>
    describePeriod({
      id: "",
      first: `${first}T00:00:00Z`,
      end: `${end}T00:00:00Z`,
    })

  it("reads like a date", () => {
    expect(period("2027-03-08", "2027-03-15")).toBe("8 to 14 March 2027")
    expect(period("2027-03-29", "2027-04-05")).toBe("29 March to 4 April 2027")
    expect(period("2026-12-28", "2027-01-04")).toBe(
      "28 December 2026 to 3 January 2027"
    )
    expect(period("2027-02-01", "2027-03-01")).toBe("February 2027")
  })

  it("is in the address of its PDF", () => {
    expect(fuguReportUrl("2027-W10", "Café & Co")).toBe(
      "/api/v1/fugu/pro/api/report.pdf?period=2027-W10&project=Caf%C3%A9+%26+Co"
    )
    expect(fuguReportUrl("2027-03", "")).toEndWith("?period=2027-03")
    expect(fuguYearUrl("")).toEndWith("/api/year.csv")
    expect(fuguYearUrl("A & B")).toEndWith("/api/year.csv?project=A+%26+B")
  })
})

it("gives a status page the main brand for what it has none of", () => {
  const branded = {
    ...status,
    features: ["brand"],
    reportName: "Studio",
    logo: "ab12",
  }
  const main = mainBrand(branded)
  expect(main.name).toBe("Studio")
  expect(main.logo).toEndWith("/api/logo?v=ab12")
  expect(mainBrand({ ...branded, logo: "" }).logo).toBe("")
  // An older Tako Pro has the name for reports only.
  expect(mainBrand({ ...status, reportName: "Studio" }).name).toBe("")

  const page = { id: "p1", name: "", domain: "a.example.com", hasLogo: false }
  const named = { ...page, name: "Client", hasLogo: true }
  expect(pageName(page as StatusPage, main)).toBe("Studio")
  expect(pageName(named as StatusPage, main)).toBe("Client")
  expect(pageName(page as StatusPage, mainBrand(undefined))).toBe(
    "a.example.com"
  )
  expect(pageLogo(page as StatusPage)).toBe("")
  expect(pageLogo(named as StatusPage)).toEndWith("/api/logo?id=p1")
})

it("skips a rule once and keeps the other settings", () => {
  const before = {
    mode: "block" as const,
    profile: "strict" as const,
    failClosed: true,
    ban: "30m",
    exclusions: [{ path: "/notes/*", rule: "a" }],
  }
  expect(withoutRules(before, "/notes/1", [{ rule: "a" }])).toBeNull()
  expect(
    withoutRules(before, "/notes/1", [{ rule: "a" }, { rule: "b" }])
  ).toEqual({
    ...before,
    exclusions: [...before.exclusions, { path: "/notes/1", rule: "b" }],
  })
})
