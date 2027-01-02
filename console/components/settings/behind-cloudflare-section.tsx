"use client"

import * as React from "react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { useBehindCloudflare, useSetBehindCloudflare } from "@/hooks/use-domain"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import type { BehindCloudflareNode } from "@/services/domain.service"
import { USER_ROLE } from "@/types/platform"

const RESULT: Record<
  BehindCloudflareNode["result"],
  { label: string; className: string }
> = {
  done: { label: "Done", className: "text-muted-foreground" },
  waiting: { label: "Waiting", className: "text-muted-foreground" },
  offline: {
    label: "Offline: it gets the change when it connects again",
    className: "text-amber-700 dark:text-amber-500",
  },
  failed: { label: "Failed", className: "text-destructive" },
}

const RESTART =
  "Traefik restarts on every node, one after the other, and its sites are unreachable for a few seconds."

/** Has Traefik and Fugu take the address of a visitor from Cloudflare (#716). */
export function BehindCloudflareSection() {
  const { currentUser } = usePlatformData()
  const canEdit =
    currentUser?.role === USER_ROLE.ADMIN ||
    currentUser?.role === USER_ROLE.OWNER
  const setting = useBehindCloudflare()
  const save = useSetBehindCloudflare()
  const section = React.useRef<HTMLDivElement>(null)

  // The page is still loading when the browser looks for the section of a link.
  React.useEffect(() => {
    if (window.location.hash === "#cloudflare") {
      section.current?.scrollIntoView({ block: "center" })
    }
  }, [])

  const data = setting.data
  const busy = save.isPending || !!data?.applying
  const change = async (
    enabled: boolean,
    title: string,
    description: string,
    label: string
  ) => {
    const ok = await confirmAction({
      title,
      description,
      label,
      destructive: !enabled,
    })
    if (ok) save.mutate(enabled)
  }
  // Once all nodes are done, the state above says it all.
  const nodes =
    busy || data?.nodes.some(({ result }) => result !== "done")
      ? (data?.nodes ?? [])
      : []

  return (
    <div
      ref={section}
      id="cloudflare"
      className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Behind Cloudflare"
        description={
          data?.enabled
            ? "On for every node. Fugu and the rate limit see your visitors, not Cloudflare."
            : "Turn this on if a domain uses the proxy of Cloudflare. Fugu and the rate limit then see your visitors, not Cloudflare."
        }
        action={
          canEdit && (
            <>
              {data?.outdated && (
                <Button
                  type="button"
                  size="sm"
                  disabled={busy}
                  onClick={() =>
                    void change(
                      true,
                      "Update the networks of Cloudflare?",
                      RESTART,
                      "Update and Restart"
                    )
                  }
                >
                  Update Networks
                </Button>
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!data || busy}
                onClick={() =>
                  void (data?.enabled
                    ? change(
                        false,
                        "Turn Behind Cloudflare off?",
                        `Fugu and the rate limit take Cloudflare for one visitor again. ${RESTART}`,
                        "Turn Off and Restart"
                      )
                    : change(
                        true,
                        "Turn Behind Cloudflare on?",
                        RESTART,
                        "Turn On and Restart"
                      ))
                }
              >
                {busy
                  ? "Restarting Traefik..."
                  : data?.enabled
                    ? "Turn Off"
                    : "Turn On"}
              </Button>
            </>
          )
        }
      />
      {data?.outdated && !busy && (
        <p className="text-xs text-amber-700 dark:text-amber-500">
          Cloudflare has changed its networks. Visitors who come through a new
          one count as Cloudflare until you update them.
        </p>
      )}
      {!data && setting.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("read the Cloudflare setting", setting.error)}
        </p>
      )}
      {save.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("change the Cloudflare setting", save.error)}
        </p>
      )}
      {nodes.length > 0 && (
        <ul
          className="space-y-1 font-mono text-xs"
          aria-label="Nodes behind Cloudflare"
        >
          {nodes.map((n) => (
            <li key={n.id} className="flex flex-wrap gap-x-3">
              <span className="text-foreground">{n.name}</span>
              <span className={RESULT[n.result].className}>
                {RESULT[n.result].label}
                {n.error ? `: ${n.error}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
