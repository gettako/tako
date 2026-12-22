import type { DomainCertificate } from "@/types/platform"

export interface CertificateSummary {
  text: string
  tone: "ok" | "warning" | "error" | "unknown"
}

const formatDate = (iso: string) =>
  new Date(iso).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  })

/** One line about the certificate Traefik serves for a domain. */
export function describeCertificate(
  cert: DomainCertificate | undefined
): CertificateSummary {
  if (!cert) return { text: "Certificate not checked yet", tone: "unknown" }

  const days = cert.daysLeft === 1 ? "1 day" : `${cert.daysLeft} days`
  const expiry = cert.expiresAt ? formatDate(cert.expiresAt) : ""
  const by = cert.issuer ? `, issued by ${cert.issuer}` : ""
  switch (cert.status) {
    case "valid":
      return {
        text: `Certificate valid until ${expiry} (${days})${by}`,
        tone: "ok",
      }
    case "expiring":
      return {
        text: `Certificate expires in ${days}, on ${expiry}${by}`,
        tone: "warning",
      }
    case "renewal_late":
      return {
        text: `Certificate renewal is overdue, ${days} left until ${expiry}${by}`,
        tone: "warning",
      }
    case "expired":
      return { text: `Certificate expired on ${expiry}${by}`, tone: "error" }
    case "default":
      return {
        text: "No certificate issued, Traefik serves its default one",
        tone: "error",
      }
    case "mismatch":
      return {
        text: `Certificate is for another name${by}`,
        tone: "error",
      }
    default:
      return {
        text: `Certificate check failed: ${cert.error || "no answer"}`,
        tone: "unknown",
      }
  }
}

export const CERTIFICATE_TONE_CLASS: Record<
  CertificateSummary["tone"],
  string
> = {
  ok: "text-muted-foreground",
  warning: "text-amber-700 dark:text-amber-400",
  error: "text-destructive",
  unknown: "text-muted-foreground",
}
