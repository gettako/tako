"use client"

import { LoadError } from "@/components/ui/load-error"
import { useComposeVolumes } from "@/hooks/use-services"
import { formatBackupBytes } from "@/services/volume-backups.service"

/** What the containers of a Compose service mount now, as the node tells it. */
export function ComposeVolumes({ serviceId }: { serviceId: string }) {
  const query = useComposeVolumes(serviceId)
  const volumes = query.data

  return (
    <section
      aria-labelledby="volumes-heading"
      className="tk-enter min-w-0 overflow-x-auto border border-border bg-card"
    >
      <h2
        id="volumes-heading"
        className="border-b border-border px-4 py-3 text-sm font-medium text-foreground"
      >
        Volumes
      </h2>
      {query.error ? (
        <div className="p-4">
          <LoadError what="the volumes" query={query} />
        </div>
      ) : !volumes?.length ? (
        <p className="px-4 py-3 text-xs text-muted-foreground">
          {volumes ? "The containers mount no volumes." : "Loading..."}
        </p>
      ) : (
        <table className="w-full text-left text-xs">
          <thead className="text-muted-foreground">
            <tr className="border-b border-border">
              <th className="px-4 py-2 font-normal">Name</th>
              <th className="hidden px-4 py-2 font-normal sm:table-cell">
                Service
              </th>
              <th className="px-4 py-2 font-normal">Mounted At</th>
              <th className="px-4 py-2 font-normal">Size</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {volumes.map((v) => (
              <tr key={`${v.service} ${v.target} ${v.name}`}>
                <td className="px-4 py-2 font-mono break-all text-foreground">
                  {v.name}
                </td>
                <td className="hidden px-4 py-2 text-muted-foreground sm:table-cell">
                  {v.service}
                </td>
                <td className="px-4 py-2 font-mono break-all text-muted-foreground">
                  {v.target}
                </td>
                <td className="px-4 py-2 whitespace-nowrap text-muted-foreground tabular-nums">
                  {v.sizeBytes !== undefined
                    ? formatBackupBytes(v.sizeBytes)
                    : v.type === "bind"
                      ? "Folder"
                      : "Unknown"}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
