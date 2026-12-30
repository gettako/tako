"use client"

import Link from "next/link"
import { ShieldCheckIcon } from "@phosphor-icons/react"

import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import { usePlatformData } from "@/context/platform-data-context"
import { useFuguServices, useSetFuguMode } from "@/hooks/use-fugu"
import { confirmAction, type ConfirmOptions } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { FUGU_MODES } from "@/lib/fugu"
import { isAdminRole } from "@/lib/roles"
import type { FuguMode, FuguServiceMode } from "@/services/fugu.service"

/** What to ask before the mode changes. Nobody notices when Monitor begins. */
function question(
  name: string,
  from: FuguMode,
  to: FuguMode
): ConfirmOptions | undefined {
  if (to === "block")
    return {
      title: `Block attacks on ${name}?`,
      description:
        "Attacks get a 403 error page, and so does an honest request that looks like one.",
      label: "Block Attacks",
    }
  if (to === "off")
    return {
      title: `Switch Fugu off for ${name}?`,
      description:
        "Its requests are no longer checked, and the bans that Fugu began end.",
      label: "Switch Off",
      destructive: true,
    }
  if (from === "block")
    return {
      title: `Stop blocking on ${name}?`,
      description:
        "Attacks reach the service and are only listed. The bans that Fugu began end.",
      label: "Stop Blocking",
      destructive: true,
    }
}

/** The mode of every service that can have web requests. */
export function FuguServicesTab() {
  const { currentUser, services, projects } = usePlatformData()
  const canEdit = isAdminRole(currentUser.role)
  const query = useFuguServices()
  const save = useSetFuguMode()

  const handleChange = async (
    { serviceId, mode }: FuguServiceMode,
    name: string,
    next: FuguMode
  ) => {
    if (next === mode) return
    const ask = question(name, mode, next)
    if (ask && !(await confirmAction(ask))) return
    save.mutate({ serviceId, mode: next })
  }

  const rows = (query.data ?? []).flatMap((row) => {
    const service = services.find(({ id }) => id === row.serviceId)
    return service ? [{ ...row, service }] : []
  })

  return (
    <section
      aria-label="Services"
      className="tk-enter min-w-0 border border-border bg-card"
    >
      {query.error && (
        <div className="p-5">
          <LoadError what="the services" query={query} />
        </div>
      )}
      {save.error && (
        <p role="alert" className="p-5 text-xs wrap-anywhere text-destructive">
          {failureMessage("change the mode", save.error)}
        </p>
      )}
      {query.isPending && (
        <p className="p-5 text-xs text-muted-foreground">Loading...</p>
      )}
      {query.data && rows.length === 0 && (
        <EmptyState
          className="border-0 sm:p-8"
          icon={ShieldCheckIcon}
          title="No services yet"
          description="A service with web requests shows up here."
        />
      )}
      {rows.length > 0 && (
        <div data-slot="panel-table" className="overflow-x-auto">
          <table className="table-bleed w-full text-left text-xs">
            <thead className="border-b border-border tk-label text-muted-foreground">
              <tr>
                <th className="px-4 py-3">Service</th>
                <th className="hidden px-4 py-3 md:table-cell">Project</th>
                <th className="hidden px-4 py-3 sm:table-cell">Node</th>
                <th className="px-4 py-3">Mode</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {rows.map(({ service, ...row }) => (
                <tr
                  key={row.serviceId}
                  className="transition-colors hover:bg-muted/20"
                >
                  <td className="px-4 py-3">
                    <Link
                      href={`/projects/${service.projectId}/services/${service.id}?tab=fugu`}
                      className="font-medium wrap-anywhere text-foreground hover:underline"
                    >
                      {service.name}
                    </Link>
                  </td>
                  <td className="hidden px-4 py-3 text-muted-foreground md:table-cell">
                    {projects.find(({ id }) => id === service.projectId)?.name}
                  </td>
                  <td className="hidden px-4 py-3 text-muted-foreground sm:table-cell">
                    {service.targetNodeName}
                  </td>
                  <td className="px-4 py-3">
                    {!row.installed ? (
                      <Link
                        href={`/nodes/${service.targetNodeId}?tab=fugu`}
                        className="text-muted-foreground underline underline-offset-4 hover:text-foreground"
                      >
                        Fugu is not on this node
                      </Link>
                    ) : canEdit ? (
                      <Segmented
                        size="sm"
                        label={`Mode of ${service.name}`}
                        options={FUGU_MODES}
                        value={row.mode}
                        disabled={save.isPending}
                        onChange={(next) =>
                          void handleChange(row, service.name, next)
                        }
                        className="w-fit"
                      />
                    ) : (
                      FUGU_MODES.find(({ id }) => id === row.mode)?.label
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
