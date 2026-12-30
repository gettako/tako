"use client"

import * as React from "react"
import {
  CheckCircleIcon,
  CheckIcon,
  CircleNotchIcon,
  CopyIcon,
  FloppyDiskIcon,
  GlobeIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"
import { z } from "zod"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Checkbox } from "@/components/ui/checkbox"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import { resolveClusterDnsTargetIp } from "@/lib/domain"
import {
  useDomainConfig,
  useUpdateDomainConfig,
  useVerifyDomain,
} from "@/hooks/use-domain"
import { useZodForm } from "@/hooks/use-zod-form"
import { copyToClipboard } from "@/lib/clipboard"
import { isValidHostname, isValidIpv4 } from "@/lib/validation"
import { failureMessage } from "@/lib/failure"
import { cn } from "@/lib/utils"
import type { ClusterDomainConfig } from "@/types/platform"

const domainSchema = z.object({
  domain: z
    .string()
    .trim()
    .min(1, "Console domain is required.")
    .refine(isValidHostname, "Enter a valid domain name."),
  customIp: z
    .string()
    .trim()
    .refine(
      (value) => !value || isValidIpv4(value),
      "Enter a valid IPv4 address."
    ),
})

/** The server checks a saved domain by itself, about 10 seconds after the save. */
const SERVER_CHECK_MS = 15_000

export function DomainPanel() {
  const query = useDomainConfig()
  if (query.data)
    return <DomainForm domainConfig={query.data} reload={query.refetch} />
  return query.error ? (
    <LoadError what="the settings" query={query} />
  ) : (
    <p className="text-xs text-muted-foreground">Loading...</p>
  )
}

function DomainForm({
  domainConfig,
  reload,
}: {
  domainConfig: ClusterDomainConfig
  reload: () => unknown
}) {
  const { nodes, settings, settingsQuery, updateSettings } = usePlatformData()
  const updateDomainMutation = useUpdateDomainConfig()
  const verifyDomainMutation = useVerifyDomain()

  const detectedLeaderIp = resolveClusterDnsTargetIp(nodes) || "Pending node IP"

  const [domain, setDomain] = React.useState(domainConfig.domain)
  const [showCustomIp, setShowCustomIp] = React.useState(
    Boolean(domainConfig.customDnsIp)
  )
  const [customIp, setCustomIp] = React.useState(domainConfig.customDnsIp || "")
  const { errors, validate, clearError } = useZodForm(domainSchema)

  // Keyed on each value, so a reload of the config keeps unsaved input.
  const storedDomain = domainConfig.domain
  const storedIp = domainConfig.customDnsIp || ""
  const [stored, setStored] = React.useState({
    domain: storedDomain,
    ip: storedIp,
  })
  if (stored.domain !== storedDomain || stored.ip !== storedIp) {
    setStored({ domain: storedDomain, ip: storedIp })
    if (stored.domain !== storedDomain) setDomain(storedDomain)
    if (stored.ip !== storedIp) {
      setCustomIp(storedIp)
      setShowCustomIp(Boolean(storedIp))
    }
  }

  const [checked, setChecked] = React.useState<{
    ok: boolean
    message: string
  } | null>(null)
  const verificationResult =
    checked ??
    (domainConfig.sslProblem && domainConfig.domain
      ? {
          ok: false,
          message: `Browsers reject the certificate of ${domainConfig.domain}: ${domainConfig.sslProblem}`,
        }
      : domainConfig.dnsVerified && domainConfig.domain
        ? {
            ok: true,
            message: `DNS A-Record verified successfully for ${domainConfig.domain}`,
          }
        : null)
  const [saved, setSaved] = React.useState(false)
  const [saveError, setSaveError] = React.useState<string | null>(null)
  const [brandingError, setBrandingError] = React.useState("")
  const [copiedIp, setCopiedIp] = React.useState(false)

  const isVerifying = verifyDomainMutation.isPending

  const effectiveIp = customIp.trim() || detectedLeaderIp

  const handleVerifyDns = async () => {
    if (!validate({ domain, customIp })) return
    try {
      const res = await verifyDomainMutation.mutateAsync({
        domain: domain.trim(),
        expectedIp: customIp.trim() || undefined,
      })
      setChecked({
        ok: res.ok,
        message: res.message,
      })
    } catch (err: unknown) {
      setChecked({
        ok: false,
        message:
          err instanceof Error
            ? err.message
            : "Failed to verify domain DNS resolution.",
      })
    }
  }

  const handleCopyIp = async () => {
    if (await copyToClipboard(effectiveIp)) {
      setCopiedIp(true)
      setTimeout(() => setCopiedIp(false), 2000)
    }
  }

  const handleSaveDomain = async (e: React.FormEvent) => {
    e.preventDefault()
    const valid = validate({ domain, customIp })
    if (!valid) return

    setSaved(false)
    setSaveError(null)
    try {
      await updateDomainMutation.mutateAsync({
        domain: domain.trim(),
        customDnsIp: customIp.trim(),
      })
    } catch (err: unknown) {
      setSaveError(
        err instanceof Error
          ? err.message
          : "Failed to save the domain settings."
      )
      return
    }
    setChecked(null)
    void settingsQuery.refetch()
    setTimeout(() => {
      void reload()
      void settingsQuery.refetch()
    }, SERVER_CHECK_MS)
    setSaved(true)
    setTimeout(() => setSaved(false), 3000)
  }

  return (
    <div className="space-y-6">
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={GlobeIcon}
          title="Console domain"
          description="The domain this console answers on. Traefik gets its Let's Encrypt certificate over HTTP-01."
        />

        <form onSubmit={handleSaveDomain} noValidate className="space-y-5">
          <FieldGroup className="gap-4">
            {/* Domain input */}
            <Field data-invalid={Boolean(errors.domain)}>
              <FieldLabel className="text-xs">Console domain</FieldLabel>
              <Input
                placeholder="e.g. tako.example.com"
                value={domain}
                onChange={(e) => {
                  setDomain(e.target.value)
                  clearError("domain")
                }}
                aria-invalid={Boolean(errors.domain)}
                aria-describedby={
                  errors.domain ? "cluster-domain-error" : undefined
                }
                className="max-w-lg font-mono"
              />
              <FieldError id="cluster-domain-error" className="text-xs">
                {errors.domain}
              </FieldError>
              <p className="mt-1 text-xs text-muted-foreground">
                Point this domain at the master node. Service domains are set
                per service.
              </p>
            </Field>

            {/* DNS Instructions Card */}
            <div className="space-y-3 border-t border-border pt-3">
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <span className="block text-xs font-semibold text-foreground">
                    DNS configuration instructions
                  </span>
                  <p className="text-xs text-muted-foreground">
                    Add the following A-Record at your DNS provider (Cloudflare,
                    Route53, Namecheap):
                  </p>
                </div>

                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={handleVerifyDns}
                  disabled={isVerifying}
                  className="shrink-0"
                >
                  {isVerifying ? (
                    <>
                      <CircleNotchIcon className="animate-spin" />
                      <span>Verifying...</span>
                    </>
                  ) : (
                    <>
                      <CheckCircleIcon className="text-emerald-500" />
                      <span>Verify DNS & SSL</span>
                    </>
                  )}
                </Button>
              </div>

              {/* Record Spec Box */}
              <div className="grid grid-cols-1 gap-2 border border-border bg-card p-3 font-mono text-xs sm:grid-cols-3">
                <div>
                  <span className="block font-sans text-xs text-muted-foreground">
                    Record type
                  </span>
                  <span className="font-semibold text-foreground">A</span>
                </div>
                <div>
                  <span className="block font-sans text-xs text-muted-foreground">
                    Hostname
                  </span>
                  <span className="font-semibold text-foreground">
                    {domain ? domain.split(".")[0] || "@" : "@"}
                  </span>
                </div>
                <div>
                  <span className="block font-sans text-xs text-muted-foreground">
                    Target IPv4
                  </span>
                  <div className="flex items-center gap-1.5">
                    <span className="font-semibold text-foreground">
                      {effectiveIp}
                    </span>
                    <button
                      type="button"
                      onClick={handleCopyIp}
                      className="tk-hit text-muted-foreground hover:text-foreground"
                      title={copiedIp ? "Copied IP address" : "Copy IP"}
                      aria-label={
                        copiedIp ? "Copied IP address" : "Copy IP address"
                      }
                    >
                      {copiedIp ? (
                        <CheckIcon className="size-3 text-emerald-500" />
                      ) : (
                        <CopyIcon className="size-3" />
                      )}
                    </button>
                  </div>
                </div>
              </div>

              {verificationResult && (
                <div
                  className={cn(
                    "flex items-center gap-2 border p-2.5 text-xs",
                    verificationResult.ok
                      ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-500"
                      : "border-destructive/30 bg-destructive/10 text-destructive"
                  )}
                >
                  {verificationResult.ok ? (
                    <CheckCircleIcon className="size-3.5 shrink-0" />
                  ) : (
                    <WarningCircleIcon className="size-3.5 shrink-0" />
                  )}
                  <span className="font-mono text-xs leading-relaxed">
                    {verificationResult.message}
                  </span>
                </div>
              )}

              {/* Custom DNS IP Override Toggle */}
              <div className="pt-1">
                <button
                  type="button"
                  onClick={() => setShowCustomIp(!showCustomIp)}
                  className="text-xs font-medium text-primary hover:underline"
                >
                  {showCustomIp
                    ? "Hide custom DNS IP override"
                    : "Need a custom DNS IP (e.g. Cloudflare proxy or load balancer)?"}
                </button>

                {showCustomIp && (
                  <Field
                    data-invalid={Boolean(errors.customIp)}
                    className="mt-2 max-w-sm"
                  >
                    <FieldLabel className="text-xs">
                      Custom ingress IP / load balancer IPv4
                    </FieldLabel>
                    <Input
                      value={customIp}
                      onChange={(e) => {
                        setCustomIp(e.target.value.trim())
                        clearError("customIp")
                      }}
                      placeholder="e.g. 198.51.100.42"
                      aria-invalid={Boolean(errors.customIp)}
                      aria-describedby={
                        errors.customIp ? "custom-ip-error" : undefined
                      }
                      className="font-mono"
                    />
                    <FieldError id="custom-ip-error" className="text-xs">
                      {errors.customIp}
                    </FieldError>
                    <p className="mt-1 text-xs text-muted-foreground">
                      The address shown above and checked by Verify. Leave blank
                      to use the detected master node IP ({detectedLeaderIp}).
                    </p>
                  </Field>
                )}
              </div>
            </div>

            {saveError && (
              <p role="alert" className="text-xs text-destructive">
                {saveError}
              </p>
            )}

            <div className="flex justify-end border-t border-border pt-3">
              <Button type="submit">
                {saved ? (
                  <>
                    <CheckIcon className="text-emerald-500" />
                    <span>Domain settings saved</span>
                  </>
                ) : (
                  <>
                    <FloppyDiskIcon />
                    <span>Save domain settings</span>
                  </>
                )}
              </Button>
            </div>
          </FieldGroup>
        </form>
      </div>

      <div className="tk-enter flex items-center justify-between gap-4 border border-border bg-card p-5 sm:p-6">
        <div>
          <label
            htmlFor="placeholder-branding"
            className="text-sm font-medium text-foreground"
          >
            Show Tako on the pages for visitors
          </label>
          {brandingError && (
            <p role="alert" className="mt-1 text-xs text-destructive">
              {brandingError}
            </p>
          )}
        </div>
        <Checkbox
          id="placeholder-branding"
          checked={settings.placeholderBranding !== false}
          onChange={async (e) => {
            setBrandingError("")
            try {
              await updateSettings({ placeholderBranding: e.target.checked })
            } catch (error) {
              setBrandingError(failureMessage("save the setting", error))
            }
          }}
        />
      </div>
    </div>
  )
}
