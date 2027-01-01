"use client"

import { Popover } from "@base-ui/react/popover"
import { InfoIcon, WarningCircleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import type { useDiskUsage } from "@/hooks/use-nodes"
import { formatBytes } from "@/lib/adapters"

const PARTS = [
  ["Images", "images"],
  ["Containers", "containers"],
  ["Volumes", "volumes"],
  ["Build Cache", "buildCache"],
  ["Container Logs", "logs"],
] as const

/** From the color of the disk to gray, for the largest part to the smallest. */
const SHADES = [100, 75, 50, 25, 0].map(
  (percent) =>
    `color-mix(in oklab, var(--tk-disk) ${percent}%, var(--tk-line-strong))`
)

/** A button in the corner of the disk card that opens what Docker takes of the disk. */
export function NodeDockerUsage({
  usage: { data, error, isLoading },
}: {
  usage: Pick<ReturnType<typeof useDiskUsage>, "data" | "error" | "isLoading">
}) {
  // An agent that is offline is not asked.
  if (!data && !error && !isLoading) return null

  // A part below zero was not measured.
  const parts = data
    ? PARTS.map(([label, part]) => ({ label, bytes: data[part] }))
        .filter(({ bytes }) => bytes >= 0)
        .sort((a, b) => b.bytes - a.bytes)
    : []

  return (
    <Popover.Root>
      <Popover.Trigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            className="-my-2 -mr-2 text-muted-foreground"
            aria-label={
              error ? "What Docker uses, not measured" : "What Docker uses"
            }
          />
        }
      >
        {error ? (
          <WarningCircleIcon className="text-amber-500" />
        ) : (
          <InfoIcon />
        )}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner
          align="end"
          sideOffset={4}
          collisionPadding={12}
          className="z-50"
        >
          <Popover.Popup className="w-72 max-w-[calc(100vw-1.5rem)] rounded-xl border border-border bg-popover p-4 text-xs text-popover-foreground shadow-lg outline-none">
            <Popover.Title className="text-sm font-medium">
              What Docker Uses
            </Popover.Title>
            {error ? (
              <p className="mt-2 wrap-anywhere text-muted-foreground">
                Docker data not measured: {error.message}
              </p>
            ) : data ? (
              <>
                <div
                  aria-hidden
                  className="mt-3 flex h-2 gap-0.5 overflow-hidden rounded-full"
                >
                  {parts.map(
                    ({ label, bytes }, i) =>
                      bytes > 0 && (
                        <div
                          key={label}
                          className="min-w-0.5"
                          style={{
                            flex: `${bytes} 1 0`,
                            background: SHADES[i],
                          }}
                        />
                      )
                  )}
                </div>
                <dl className="mt-3 space-y-1.5">
                  {parts.map(({ label, bytes }, i) => (
                    <div key={label} className="flex items-center gap-2">
                      <dt className="flex items-center gap-2 text-muted-foreground">
                        <span
                          className="size-2"
                          style={{ background: SHADES[i] }}
                        />
                        {label}
                      </dt>
                      <dd className="ml-auto font-mono font-medium tabular-nums">
                        {formatBytes(bytes)}
                      </dd>
                    </div>
                  ))}
                </dl>
              </>
            ) : (
              <output className="mt-2 block text-muted-foreground">
                Measuring...
              </output>
            )}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}
