import { describe, expect, it } from "bun:test"

import { withoutRules } from "@/lib/fugu"
import {
  describeLicense,
  describePeriod,
  orderUrl,
  trialRequestUrl,
} from "@/lib/tako-pro"
import { fuguReportUrl, type TakoProStatus } from "@/services/tako-pro.service"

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

it("orders a license for this installation", () => {
  expect(orderUrl("0123abcd")).toBe(
    "https://lic.gettako.dev/order?installation=0123abcd"
  )
})

describe("a trial request", () => {
  it("is an email with the subject and the installation", () => {
    const url = trialRequestUrl("0123abcd")
    // Mail apps show a plus sign as it is.
    expect(url).toStartWith(
      "mailto:license@octopy.dev?subject=Tako%20Pro%20trial%20request&body="
    )
    const body = decodeURIComponent(url.split("&body=")[1])
    expect(body.split("\r\n")).toContain("Installation ID: 0123abcd")
  })
})

describe("a license", () => {
  const at = (day: string, change: Partial<TakoProStatus> = {}) =>
    describeLicense({ ...status, ...change }, new Date(day))

  it("says what holds today", () => {
    expect(at("2027-06-01")).toEqual({
      plan: "Pro",
      dateLabel: "Valid until",
      date: "15 Jan 2028",
      nodes: "3 of 3",
      warn: false,
      notes: [],
    })
    expect(at("2027-12-20")).toMatchObject({ dateLabel: "Ends on", warn: true })
    expect(
      at("2028-01-20", { phase: "grace", until: "2028-02-15T00:00:00Z" })
    ).toMatchObject({
      dateLabel: "Ended on",
      warn: true,
      notes: ["Reports and alerts go on until 14 February 2028."],
    })
    expect(
      at("2028-03-01", { phase: "ended", pro: false })?.notes[0]
    ).toContain("Fugu settings stay")
  })

  it("has no figures when it does not count", () => {
    expect(at("2027-06-01", { phase: "invalid" })).toBeUndefined()
    expect(at("2027-06-01", { phase: "revoked" })).toBeUndefined()
    expect(
      at("2027-06-01", { phase: "none", expiresAt: undefined })
    ).toBeUndefined()
  })

  it("never threatens over nodes", () => {
    const more = at("2027-06-01", { nodesInUse: 5 })
    expect(more).toMatchObject({ nodes: "5 of 3", warn: false })
    expect(more?.notes[0]).toContain("Everything keeps working.")
  })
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
  })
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
