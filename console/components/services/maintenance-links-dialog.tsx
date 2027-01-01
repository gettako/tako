"use client"

import { confirmAction } from "@/lib/confirm"
import { useEffect, useId, useState } from "react"
import { Field, FieldLabel } from "@/components/ui/field"
import { LinkIcon } from "@phosphor-icons/react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { Button, buttonVariants } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { apiDelete, apiGet, apiPost } from "@/lib/api"
import { copyToClipboard } from "@/lib/clipboard"
import { failureMessage } from "@/lib/failure"
import type { ProjectService } from "@/types/platform"

interface MaintenanceLink {
  id: string
  domain: string
  expiresAt: string
}

function timeLeft(expiresAt: string, now: number) {
  const minutes = Math.max(1, Math.ceil((Date.parse(expiresAt) - now) / 60_000))
  const hours = Math.floor(minutes / 60)
  return hours > 0 ? `${hours}h ${minutes % 60}m left` : `${minutes}m left`
}

export function MaintenanceLinksDialog({
  service,
  onClose,
}: {
  service: ProjectService
  onClose: () => void
}) {
  const domains = service.domains?.filter((domain) => domain.https) ?? []
  const [domainId, setDomainId] = useState(
    () => domains.find((domain) => domain.isPrimary)?.id ?? domains[0]?.id ?? ""
  )
  const [created, setCreated] = useState<
    (MaintenanceLink & { url: string }) | null
  >(null)
  const [copied, setCopied] = useState(false)
  const [now, setNow] = useState(Date.now)
  const domainLabel = useId()
  const urlLabel = useId()
  const client = useQueryClient()
  const endpoint = `/services/${encodeURIComponent(service.id)}/maintenance-bypasses`
  const queryKey = ["maintenance-links", service.id]
  const links = useQuery({
    queryKey,
    queryFn: () => apiGet<MaintenanceLink[]>(endpoint),
    refetchInterval: 30_000,
  })
  const create = useMutation({
    gcTime: 0,
    mutationFn: () =>
      apiPost<MaintenanceLink & { url: string }>(endpoint, { domainId }),
    onSuccess: (link) => {
      setCreated(link)
      setCopied(false)
      const { id, domain, expiresAt } = link
      client.setQueryData<MaintenanceLink[]>(queryKey, (previous) => [
        { id, domain, expiresAt },
        ...(previous ?? []),
      ])
      void client.invalidateQueries({ queryKey })
    },
  })
  const revoke = useMutation({
    mutationFn: (id: string) =>
      apiDelete(`${endpoint}/${encodeURIComponent(id)}`),
    onSuccess: (_, id) => {
      if (created?.id === id) setCreated(null)
      void client.invalidateQueries({ queryKey })
    },
  })
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 15_000)
    return () => clearInterval(timer)
  }, [])
  const active =
    links.data?.filter((link) => Date.parse(link.expiresAt) > now) ?? []
  const current =
    created && active.some(({ id }) => id === created.id) ? created : null
  const busy = create.isPending || revoke.isPending

  const handleRevoke = async (link: { id: string; domain: string }) => {
    const confirmed = await confirmAction({
      title: `Revoke this link to ${link.domain}?`,
      description: "Whoever uses it sees the maintenance page again.",
      label: "Revoke Link",
      destructive: true,
    })
    if (confirmed) revoke.mutate(link.id)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="gap-4">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <LinkIcon className="size-4 shrink-0 text-primary" aria-hidden />
            Maintenance Links
          </DialogTitle>
          <DialogDescription>
            Anyone with a link can preview {service.name} for up to 6 hours.
            Domain passwords and Fugu still apply.
          </DialogDescription>
        </DialogHeader>
        {domains.length > 0 ? (
          <form
            onSubmit={(event) => {
              event.preventDefault()
              if (!busy && domains.some((domain) => domain.id === domainId))
                create.mutate()
            }}
          >
            <Field>
              <FieldLabel htmlFor={domainLabel} className="text-xs">
                HTTPS domain
              </FieldLabel>
              <div className="flex flex-wrap items-center gap-2">
                <SearchableSelect
                  id={domainLabel}
                  options={domains.map((domain) => ({
                    value: domain.id,
                    label:
                      domain.domain +
                      (domain.path && domain.path !== "/" ? domain.path : ""),
                  }))}
                  value={domainId}
                  onChange={setDomainId}
                  disabled={busy}
                  className="min-w-32 flex-1"
                />
                <Button type="submit" disabled={busy || !domainId}>
                  Create Link
                </Button>
              </div>
            </Field>
          </form>
        ) : (
          <p className="text-sm text-muted-foreground">
            Add an HTTPS domain to create a maintenance link.
          </p>
        )}
        {current && (
          <Field>
            <FieldLabel htmlFor={urlLabel} className="text-xs">
              New link
            </FieldLabel>
            <Input id={urlLabel} value={current.url} readOnly />
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={async () =>
                  setCopied(await copyToClipboard(current.url))
                }
              >
                {copied ? "Copied" : "Copy Link"}
              </Button>
              <a
                className={buttonVariants({ variant: "ghost" })}
                href={current.url}
                target="_blank"
                rel="noopener noreferrer"
              >
                Open Link
              </a>
            </div>
          </Field>
        )}
        {(create.error || revoke.error) && (
          <p role="alert" className="text-sm text-destructive">
            {create.error
              ? failureMessage("create the maintenance link", create.error)
              : failureMessage("revoke the maintenance link", revoke.error)}
          </p>
        )}
        <div className="space-y-2">
          <h3 className="text-sm font-medium">Active Links</h3>
          <LoadError what="maintenance links" query={links} />
          {links.isPending && (
            <p className="text-sm text-muted-foreground">Loading links…</p>
          )}
          {links.isSuccess && active.length === 0 && (
            <p className="text-sm text-muted-foreground">No active links.</p>
          )}
          <ul className="divide-y divide-border">
            {active.map((link) => (
              <li
                key={link.id}
                className="flex items-center justify-between gap-3 py-2"
              >
                <div className="min-w-0">
                  <div className="wrap-anywhere">{link.domain}</div>
                  <time
                    dateTime={link.expiresAt}
                    className="text-xs text-muted-foreground"
                  >
                    {timeLeft(link.expiresAt, now)}
                  </time>
                  <span className="ml-2 font-mono text-xs text-muted-foreground">
                    {link.id.slice(0, 8)}
                  </span>
                </div>
                <Button
                  variant="destructive"
                  type="button"
                  size="sm"
                  disabled={busy}
                  onClick={() => void handleRevoke(link)}
                >
                  Revoke
                </Button>
              </li>
            ))}
          </ul>
        </div>
      </DialogContent>
    </Dialog>
  )
}
