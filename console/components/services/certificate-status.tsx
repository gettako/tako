"use client"

import * as React from "react"
import { useMutation } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { CERTIFICATE_TONE_CLASS, describeCertificate } from "@/lib/certificate"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { isAdminRole } from "@/lib/roles"
import { retryCertificate } from "@/services/services.service"
import type { DomainCertificate } from "@/types/platform"

/** When the server has read the certificate again after a new try. */
const RESULT_AFTER_MS = [20_000, 50_000]

/** The certificate of a domain, why it is missing or late, and a way to ask for it again. */
export function CertificateStatus({
  serviceId,
  domain,
  nodeName,
  certificate,
}: {
  serviceId: string
  domain: string
  nodeName: string
  certificate?: DomainCertificate
}) {
  const { currentUser, refreshServices } = usePlatformData()
  const { text, tone } = describeCertificate(certificate)
  const status = certificate?.status
  const late =
    status === "expiring" || status === "renewal_late" || status === "expired"
  const missing = status === "default" || status === "mismatch"

  const retry = useMutation({
    mutationFn: () => retryCertificate(serviceId, domain, late),
  })
  const asked = retry.isSuccess
  const { reset } = retry
  React.useEffect(() => {
    if (!asked) return
    const timers = RESULT_AFTER_MS.map((ms, i) =>
      setTimeout(() => {
        void refreshServices()
        if (i === RESULT_AFTER_MS.length - 1) reset()
      }, ms)
    )
    return () => timers.forEach(clearTimeout)
  }, [asked, refreshServices, reset])

  const handleRetry = async () => {
    if (
      late &&
      !(await confirmAction({
        title: "Restart Traefik to try again?",
        description: `Traefik renews a certificate once a day, or when it starts. All sites on ${nodeName} are offline for a few seconds.`,
        label: "Restart Traefik",
      }))
    ) {
      return
    }
    retry.mutate()
  }

  return (
    <div className="mt-1 space-y-1.5 text-xs">
      <p className={CERTIFICATE_TONE_CLASS[tone]}>{text}</p>
      {certificate?.reason && (
        <p className="text-foreground">{certificate.reason}.</p>
      )}
      {certificate?.details && (
        <details className="text-muted-foreground">
          <summary className="w-fit cursor-pointer max-sm:py-2">
            What Traefik said
          </summary>
          <p className="mt-1 font-mono wrap-anywhere">{certificate.details}</p>
        </details>
      )}
      {(late || missing) && isAdminRole(currentUser.role) && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="max-sm:min-h-11"
          aria-label={`Try again to get a certificate for ${domain}`}
          disabled={retry.isPending || asked}
          onClick={() => void handleRetry()}
        >
          {retry.isPending || asked ? "Trying..." : "Try again"}
        </Button>
      )}
      {retry.error && (
        <p role="alert" className="text-destructive">
          {failureMessage("ask for the certificate", retry.error)}
        </p>
      )}
    </div>
  )
}
