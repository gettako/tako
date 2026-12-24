"use client"

import Link from "next/link"
import { TagIcon } from "@phosphor-icons/react"

import { useSystemVersion } from "@/hooks/use-settings"
import { cn } from "@/lib/utils"

/** The running version at the foot of the navigation, with a mark when a newer one is out. */
export function NavVersion({
  isCollapsed = false,
  className,
  onClick,
}: {
  isCollapsed?: boolean
  className?: string
  onClick?: () => void
}) {
  const { data } = useSystemVersion()
  if (!data) return null

  const label = data.updateAvailable
    ? `${data.currentVersion}, update available`
    : data.currentVersion

  return (
    <Link
      href="/settings"
      onClick={onClick}
      title={isCollapsed ? label : undefined}
      aria-label={isCollapsed ? label : undefined}
      className={cn(
        "flex items-center font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
        isCollapsed ? "justify-center p-2.5" : "justify-between px-3 py-2",
        className
      )}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="relative shrink-0">
          <TagIcon className="size-4" />
          {isCollapsed && data.updateAvailable && (
            <span className="absolute -top-0.5 -right-0.5 size-1.5 bg-primary" />
          )}
        </span>
        {!isCollapsed && (
          <span className="truncate">{data.currentVersion}</span>
        )}
      </div>
      {!isCollapsed && data.updateAvailable && (
        <span className="inline-flex shrink-0 items-center gap-1.5 text-primary">
          <span className="size-1.5 bg-primary" />
          Update
        </span>
      )}
    </Link>
  )
}
