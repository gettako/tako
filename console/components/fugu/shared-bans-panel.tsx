"use client"

import * as React from "react"

import { BanSources, useGoingOn } from "@/components/fugu/ban-list"
import { NeverSharedDialog } from "@/components/fugu/never-shared-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useFuguSharing,
  useLiftSharedFuguBan,
  useSaveFuguSharing,
} from "@/hooks/use-fugu"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { formatSpan } from "@/lib/health-history"
import { isAdminRole } from "@/lib/roles"
import { formatRelativeTime } from "@/lib/adapters"

/** Part of Tako Pro: a ban on two services counts for all (#723). */
export function SharedBansPanel() {
  const { currentUser } = usePlatformData()
  const canEdit = isAdminRole(currentUser.role)
  const query = useFuguSharing()
  const turnOff = useSaveFuguSharing()
  const lift = useLiftSharedFuguBan()
  const bans = useGoingOn(query.data?.bans ?? [])
  const [isEditing, setIsEditing] = React.useState(false)
  const { enabled, except = [] } = query.data ?? {}

  const handleTurnOff = async () => {
    const confirmed = await confirmAction({
      title: "Turn Shared Bans off?",
      description:
        "Shared bans end now. Each service keeps the bans that began there.",
      label: "Turn Off",
      destructive: true,
    })
    if (confirmed) turnOff.mutate({ enabled: false, except })
  }

  return (
    <section
      aria-label="Shared Bans"
      className="tk-enter min-w-0 space-y-5 border border-border bg-card p-5 sm:p-6"
    >
      <SettingsSectionHeader
        title="Shared Bans"
        description="When Fugu bans an address on two services at once, every service with bans on refuses it, on all nodes."
        action={
          canEdit &&
          query.data &&
          (enabled ? (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => setIsEditing(true)}
              >
                Never Shared
                <span className="text-muted-foreground tabular-nums">
                  {except.length}
                </span>
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={turnOff.isPending}
                onClick={() => void handleTurnOff()}
              >
                Turn Off
              </Button>
            </>
          ) : (
            <Button type="button" onClick={() => setIsEditing(true)}>
              Turn On
            </Button>
          ))
        }
      />
      <LoadError what="the shared bans" query={query} />
      {turnOff.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("turn shared bans off", turnOff.error)}
        </p>
      )}
      {lift.error && (
        <p role="alert" className="text-xs text-destructive">
          {failureMessage("lift the ban", lift.error)}
        </p>
      )}
      {query.isPending && (
        <p className="text-xs text-muted-foreground">Loading...</p>
      )}
      {query.data && !enabled && !canEdit && (
        <p className="text-xs text-muted-foreground">Off</p>
      )}
      {enabled && bans.length === 0 && (
        <p className="text-xs text-muted-foreground">
          No address is banned everywhere now.
        </p>
      )}
      {enabled && bans.length > 0 && (
        <div
          data-slot="panel-table"
          className="-mx-5 -mb-5 max-h-96 overflow-auto sm:-mx-6 sm:-mb-6"
        >
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-3">Address</th>
                <th className="hidden px-4 py-3 sm:table-cell">Banned On</th>
                <th className="hidden px-4 py-3 lg:table-cell">Since</th>
                <th className="hidden px-4 py-3 sm:table-cell">Ends</th>
                {canEdit && (
                  <th className="px-4 py-3">
                    <span className="sr-only">Actions</span>
                  </th>
                )}
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {bans.map((ban) => (
                <tr key={ban.id} className="hover:bg-muted/20">
                  <td className="px-4 py-3">
                    <span className="font-mono wrap-anywhere text-foreground">
                      {ban.address}
                    </span>
                    <div className="mt-1 space-y-1 text-muted-foreground sm:hidden">
                      <p className="wrap-anywhere">
                        <BanSources services={ban.from} />
                      </p>
                      <p className="tabular-nums">
                        Ends in {formatSpan(ban.left)}
                      </p>
                    </div>
                  </td>
                  <td className="hidden px-4 py-3 wrap-anywhere text-muted-foreground sm:table-cell">
                    <BanSources services={ban.from} />
                  </td>
                  <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground tabular-nums lg:table-cell">
                    {formatRelativeTime(ban.since)}
                  </td>
                  <td className="hidden px-4 py-3 whitespace-nowrap text-muted-foreground tabular-nums sm:table-cell">
                    <time
                      dateTime={ban.until}
                      title={new Date(ban.until).toLocaleString()}
                    >
                      In {formatSpan(ban.left)}
                    </time>
                  </td>
                  {canEdit && (
                    <td className="px-4 py-3">
                      <div className="-my-1.5 flex justify-end">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="max-sm:min-h-11"
                          aria-label={`Lift the ban of ${ban.address} everywhere`}
                          disabled={lift.isPending}
                          onClick={() => lift.mutate(ban.id)}
                        >
                          Lift Everywhere
                        </Button>
                      </div>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {isEditing && query.data && (
        <NeverSharedDialog
          saved={query.data}
          onClose={() => setIsEditing(false)}
        />
      )}
    </section>
  )
}
