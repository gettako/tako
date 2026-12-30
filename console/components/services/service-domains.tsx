"use client"

import * as React from "react"
import { CheckIcon, CopyIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { copyToClipboard } from "@/lib/clipboard"
import { domainUrl } from "@/lib/domain"
import type { ServiceDomain } from "@/types/platform"

const shortUrl = (domain: ServiceDomain) =>
  domainUrl(domain).replace(/^https?:\/\//, "")

/** The primary domain of a service, to open or copy. The others are in a menu that copies them. */
export function ServiceDomains({
  domains,
  routed,
}: {
  domains: ServiceDomain[]
  /** Without a proxy on the node there is nothing to open. */
  routed: boolean
}) {
  const [copied, setCopied] = React.useState<string | null>(null)
  const primary = domains.find((domain) => domain.isPrimary) ?? domains[0]
  if (!primary) return null
  const others = domains.filter((domain) => domain !== primary)

  const copy = async (domain: ServiceDomain) => {
    if (!(await copyToClipboard(domainUrl(domain)))) return
    setCopied(domain.id)
    setTimeout(() => setCopied(null), 2000)
  }
  const copyIcon = (domain: ServiceDomain) =>
    copied === domain.id ? (
      <CheckIcon className="text-emerald-500" />
    ) : (
      <CopyIcon />
    )
  const copyLabel = copied === primary.id ? "Copied address" : "Copy address"

  return (
    <div className="mt-1 flex min-w-0 items-center gap-1 text-sm">
      {routed ? (
        <a
          href={domainUrl(primary)}
          target="_blank"
          rel="noopener noreferrer"
          title={shortUrl(primary)}
          className="tk-hit min-w-0 truncate font-medium text-foreground underline-offset-4 hover:underline"
        >
          {shortUrl(primary)}
        </a>
      ) : (
        <span className="min-w-0 truncate" title={shortUrl(primary)}>
          {shortUrl(primary)}
        </span>
      )}
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="shrink-0 text-muted-foreground"
        title={copyLabel}
        aria-label={copyLabel}
        onClick={() => void copy(primary)}
      >
        {copyIcon(primary)}
      </Button>
      {others.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="shrink-0 text-muted-foreground"
                aria-label={`${others.length} more ${others.length === 1 ? "domain" : "domains"}`}
              >
                +{others.length}
              </Button>
            }
          />
          <DropdownMenuContent align="start" className="max-w-[90vw]">
            {others.map((domain) => (
              <DropdownMenuItem
                key={domain.id}
                closeOnClick={false}
                title="Copy Address"
                onClick={() => void copy(domain)}
              >
                <span className="min-w-0 flex-1 truncate">
                  {shortUrl(domain)}
                </span>
                {copyIcon(domain)}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  )
}
