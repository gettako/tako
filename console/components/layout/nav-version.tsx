"use client"

import Link from "next/link"

import { useSystemVersion } from "@/hooks/use-settings"

/** The running version at the foot of the navigation, with a mark when a newer one is out. */
export function NavVersion({ onClick }: { onClick?: () => void }) {
  const { data } = useSystemVersion()
  if (!data) return null

  return (
    <Link
      href="/settings"
      onClick={onClick}
      className="flex items-center justify-between px-3 py-2 font-mono text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
    >
      <span className="truncate">{data.currentVersion}</span>
      {data.updateAvailable && (
        <span className="inline-flex shrink-0 items-center gap-1.5 text-primary">
          <span className="size-1.5 bg-primary" />
          Update
        </span>
      )}
    </Link>
  )
}
