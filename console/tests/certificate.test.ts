import { describe, expect, it } from "bun:test"

import { describeCertificate } from "../lib/certificate"
import type { DomainCertificate } from "../types/platform"

const cert = (over: Partial<DomainCertificate>): DomainCertificate => ({
  status: "valid",
  issuer: "Let's Encrypt R11",
  expiresAt: "2027-03-12T10:00:00Z",
  daysLeft: 80,
  checkedAt: "2026-12-22T00:00:00Z",
  ...over,
})

describe("describeCertificate", () => {
  it("never calls a certificate valid without a check", () => {
    expect(describeCertificate(undefined)).toEqual({
      text: "Certificate not checked yet",
      tone: "unknown",
    })
    expect(
      describeCertificate(cert({ status: "unchecked", error: "timeout" }))
    ).toEqual({ text: "Certificate check failed: timeout", tone: "unknown" })
  })

  it("shows issuer, date and days left", () => {
    expect(describeCertificate(cert({})).text).toBe(
      "Certificate valid until 12 Mar 2027 (80 days), issued by Let's Encrypt R11"
    )
    expect(
      describeCertificate(cert({ status: "expiring", daysLeft: 1 }))
    ).toEqual({
      text: "Certificate expires in 1 day, on 12 Mar 2027, issued by Let's Encrypt R11",
      tone: "warning",
    })
  })

  it("flags the default certificate as an error", () => {
    expect(describeCertificate(cert({ status: "default" })).tone).toBe("error")
  })
})
