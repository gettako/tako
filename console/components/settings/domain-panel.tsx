"use client"

import * as React from "react"
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Copy,
  Globe,
  Loader2,
  Save,
} from "lucide-react"
import { z } from "zod"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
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
import { cn } from "@/lib/utils"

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

export function DomainPanel() {
  const { nodes, settings, updateSettings } = usePlatformData()
  const { data: initialDomainConfig } = useDomainConfig()
  const updateDomainMutation = useUpdateDomainConfig()
  const verifyDomainMutation = useVerifyDomain()

  const fallbackDomainConfig = React.useMemo(
    () => ({
      domain: "",
      sslActive: false,
      sslAutoRenew: true,
      dnsProvider: "http01" as const,
      cloudflareApiToken: "",
      customDnsIp: "",
      sslStatus: "pending_dns" as const,
      dnsVerified: false,
    }),
    []
  )

  const domainConfig = initialDomainConfig ?? fallbackDomainConfig

  const detectedLeaderIp = resolveClusterDnsTargetIp(nodes) || "Pending node IP"

  const [domain, setDomain] = React.useState(domainConfig.domain)
  const [showCustomIp, setShowCustomIp] = React.useState(
    Boolean(domainConfig.customDnsIp)
  )
  const [customIp, setCustomIp] = React.useState(domainConfig.customDnsIp || "")
  const { errors, validate, clearError } = useZodForm(domainSchema)

  // Keyed on each value: Verify reloads the config and must keep unsaved input.
  const storedDomain = initialDomainConfig?.domain
  const storedIp = initialDomainConfig?.customDnsIp
  React.useEffect(() => {
    if (storedDomain !== undefined) setDomain(storedDomain)
  }, [storedDomain])
  React.useEffect(() => {
    if (storedIp === undefined) return
    setCustomIp(storedIp)
    setShowCustomIp(Boolean(storedIp))
  }, [storedIp])

  const [verificationResult, setVerificationResult] = React.useState<{
    ok: boolean
    message: string
  } | null>(() =>
    domainConfig.dnsVerified && domainConfig.domain
      ? {
          ok: true,
          message: `DNS A-Record verified successfully for ${domainConfig.domain}`,
        }
      : null
  )
  const [saved, setSaved] = React.useState(false)
  const [saveError, setSaveError] = React.useState<string | null>(null)
  const [copiedIp, setCopiedIp] = React.useState(false)

  const isVerifying = verifyDomainMutation.isPending
  const isSaving = updateDomainMutation.isPending

  const effectiveIp = customIp.trim() || detectedLeaderIp

  const handleVerifyDns = async () => {
    if (!validate({ domain, customIp })) return
    try {
      const res = await verifyDomainMutation.mutateAsync({
        domain: domain.trim(),
        expectedIp: customIp.trim() || undefined,
      })
      setVerificationResult({
        ok: res.ok,
        message: res.message,
      })
    } catch (err: unknown) {
      setVerificationResult({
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
    setSaved(true)
    setTimeout(() => setSaved(false), 3000)
  }

  return (
    <div className="space-y-6">
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={Globe}
          title="Console Domain"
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
                className="max-w-lg font-mono text-xs"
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
                    DNS Configuration Instructions
                  </span>
                  <p className="text-xs text-muted-foreground">
                    Add the following A-Record at your DNS provider (Cloudflare,
                    Route53, Namecheap):
                  </p>
                </div>

                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={handleVerifyDns}
                  disabled={isVerifying}
                  className="shrink-0 gap-1.5 text-xs"
                >
                  {isVerifying ? (
                    <>
                      <Loader2 className="size-3 animate-spin" />
                      <span>Verifying...</span>
                    </>
                  ) : (
                    <>
                      <CheckCircle2 className="size-3 text-emerald-500" />
                      <span>Verify DNS & SSL</span>
                    </>
                  )}
                </Button>
              </div>

              {/* Record Spec Box */}
              <div className="grid grid-cols-1 gap-2 border border-border bg-card p-3 font-mono text-xs sm:grid-cols-3">
                <div>
                  <span className="block font-sans text-xs text-muted-foreground">
                    Record Type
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
                      className="text-muted-foreground hover:text-foreground"
                      title={copiedIp ? "Copied IP address" : "Copy IP"}
                      aria-label={
                        copiedIp ? "Copied IP address" : "Copy IP address"
                      }
                    >
                      {copiedIp ? (
                        <Check className="size-3 text-emerald-500" />
                      ) : (
                        <Copy className="size-3" />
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
                    <CheckCircle2 className="size-3.5 shrink-0" />
                  ) : (
                    <AlertCircle className="size-3.5 shrink-0" />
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
                      Custom Ingress IP / Load Balancer IPv4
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
                      className="h-8 font-mono text-xs"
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
              <Button type="submit" size="sm" className="gap-1.5 text-xs">
                {saved ? (
                  <>
                    <Check className="size-3 text-emerald-500" />
                    <span>Domain Settings Saved</span>
                  </>
                ) : (
                  <>
                    <Save className="size-3" />
                    <span>Save Domain Settings</span>
                  </>
                )}
              </Button>
            </div>
          </FieldGroup>
        </form>
      </div>

      <div className="tk-enter flex items-center justify-between gap-4 border border-border bg-card p-5 sm:p-6">
        <label
          htmlFor="placeholder-branding"
          className="text-sm font-medium text-foreground"
        >
          Show Tako on the page for undeployed domains
        </label>
        <input
          id="placeholder-branding"
          type="checkbox"
          checked={settings.placeholderBranding !== false}
          onChange={(e) =>
            updateSettings({ placeholderBranding: e.target.checked })
          }
          className="size-4 cursor-pointer accent-primary"
        />
      </div>
    </div>
  )
}
