"use client"

import Link from "next/link"
import { usePathname } from "next/navigation"
import { DotsThreeIcon } from "@phosphor-icons/react"

import { sidebarNavigationGroups } from "@/config/navigation"
import { isNavigationItemActive } from "@/lib/navigation"
import { cn } from "@/lib/utils"

const PRIMARY_HREFS = ["/dashboard", "/projects", "/deployments", "/nodes"]

const primaryItems = sidebarNavigationGroups
  .flatMap((group) => group.items)
  .filter((item) => PRIMARY_HREFS.includes(item.href))

const tabClass =
  "flex min-w-0 flex-1 flex-col items-center justify-center gap-0.5 py-1 text-xs font-medium tracking-normal transition-colors"

/** Phone-only tab bar. Everything outside the primary four lives behind "More". */
export function MobileBottomBar({ onOpenMore }: { onOpenMore: () => void }) {
  const pathname = usePathname()

  return (
    <nav
      aria-label="Primary"
      className="flex h-14 shrink-0 border-t border-border bg-background lg:hidden"
    >
      {primaryItems.map((item) => {
        const active = isNavigationItemActive(pathname, item.href)
        const Icon = item.icon
        return (
          <Link
            key={item.href}
            href={item.href}
            aria-current={active ? "page" : undefined}
            className={cn(
              tabClass,
              active ? "text-primary" : "text-muted-foreground"
            )}
          >
            <span
              className={cn(
                "rounded-full px-3 py-0.5",
                active && "bg-[var(--tk-primary-tint)]"
              )}
            >
              <Icon
                className="size-5 shrink-0"
                weight={active ? "duotone" : "regular"}
              />
            </span>
            <span className="truncate">{item.name}</span>
          </Link>
        )
      })}
      <button
        type="button"
        onClick={onOpenMore}
        className={cn(tabClass, "text-muted-foreground")}
      >
        <DotsThreeIcon weight="bold" className="my-0.5 size-5 shrink-0" />
        <span>More</span>
      </button>
    </nav>
  )
}
