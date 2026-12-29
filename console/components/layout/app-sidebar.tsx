"use client"

import Link from "next/link"
import { usePathname } from "next/navigation"
import {
  ArrowSquareOutIcon,
  BookOpenIcon,
  StarIcon,
} from "@phosphor-icons/react"
import { motion } from "motion/react"

import { NavBranch } from "@/components/layout/nav-branch"
import { NavVersion } from "@/components/layout/nav-version"
import { sidebarNavigationGroups } from "@/config/navigation"
import { siteConfig } from "@/config/site"
import { TakoLockup } from "@/components/ui/tako-lockup"
import { TakoLogo } from "@/components/ui/tako-logo"
import { useNavigationGroups } from "@/hooks/use-navigation-groups"
import { isNavigationItemActive } from "@/lib/navigation"
import { cn } from "@/lib/utils"

interface AppSidebarProps {
  isCollapsed: boolean
  navBadges: Record<string, string | undefined>
}

export function AppSidebar({ isCollapsed, navBadges }: AppSidebarProps) {
  const pathname = usePathname()
  const groups = useNavigationGroups(sidebarNavigationGroups)

  return (
    <aside
      className={cn(
        "tk-frame hidden h-full shrink-0 flex-col border-r border-border transition-[width] duration-180 ease-in-out select-none lg:flex",
        isCollapsed ? "w-[68px]" : "w-60"
      )}
    >
      {/* Brand */}
      <div
        className={cn(
          "flex h-16 shrink-0 items-center px-5",
          isCollapsed && "justify-center px-2"
        )}
      >
        <Link
          href="/dashboard"
          className="flex items-center gap-2.5 overflow-hidden font-semibold tracking-tight transition-opacity hover:opacity-85"
          title={isCollapsed ? siteConfig.name : undefined}
        >
          {isCollapsed ? (
            <TakoLogo className="size-7 shrink-0" title={siteConfig.name} />
          ) : (
            <TakoLockup height={26} />
          )}
        </Link>
      </div>

      {/* Navigation Links: Independent Vertical Scroll */}
      <nav className="flex-1 space-y-5 overflow-y-auto px-3 py-2">
        {groups.map((group, groupIdx) => (
          <div key={group.title} className="space-y-1">
            {!isCollapsed ? (
              <div className="px-3 pb-1 tk-label text-muted-foreground">
                {group.title}
              </div>
            ) : groupIdx > 0 ? (
              <div className="mx-1 my-2 border-t border-border" />
            ) : null}

            <div className={cn("relative space-y-1", !isCollapsed && "pl-6")}>
              {!isCollapsed && (
                <NavBranch
                  index={group.items.findIndex((item) =>
                    isNavigationItemActive(pathname, item.href)
                  )}
                  itemHeight={40}
                />
              )}
              {group.items.map((item) => {
                const active = isNavigationItemActive(pathname, item.href)
                const badge = navBadges[item.href]
                const Icon = item.icon
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    title={isCollapsed ? item.name : undefined}
                    aria-current={active ? "page" : undefined}
                    className={cn(
                      "relative flex h-10 items-center rounded-lg text-sm transition-colors duration-120",
                      isCollapsed
                        ? "justify-center px-2.5"
                        : "justify-between px-3",
                      active
                        ? "font-medium text-foreground"
                        : "text-muted-foreground hover:bg-muted hover:text-foreground"
                    )}
                  >
                    {active && (
                      <motion.div
                        layoutId="sidebar-active-indicator"
                        className="absolute inset-0 rounded-lg bg-[var(--tk-frame-active)]"
                        transition={{
                          duration: 0.18,
                          ease: [0.2, 0, 0, 1],
                        }}
                      />
                    )}
                    <div
                      className={cn(
                        "relative z-10 flex items-center gap-2.5",
                        isCollapsed && "justify-center"
                      )}
                    >
                      <Icon
                        className={cn(
                          "size-4 shrink-0",
                          active && "text-[var(--tk-brand)]"
                        )}
                        weight={active ? "duotone" : "regular"}
                      />
                      {!isCollapsed && <span>{item.name}</span>}
                    </div>
                    {!isCollapsed && badge && (
                      <span className="relative z-10 px-1.5 py-0.5 font-mono text-xs">
                        {badge}
                      </span>
                    )}
                    {isCollapsed && badge && (
                      <span className="sr-only">({badge})</span>
                    )}
                  </Link>
                )
              })}
            </div>
          </div>
        ))}
      </nav>

      {/* External links */}
      <div className="mx-3 shrink-0 border-t border-border py-2">
        <a
          href="https://docs.gettako.dev"
          target="_blank"
          rel="noopener noreferrer"
          title={isCollapsed ? "Documentation (docs.gettako.dev)" : undefined}
          className={cn(
            "flex h-9 items-center rounded-xl text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
            isCollapsed ? "justify-center p-2.5" : "justify-between px-3 py-2"
          )}
        >
          <div className="flex items-center gap-2.5">
            <BookOpenIcon className="size-4 shrink-0" />
            {!isCollapsed && <span>Documentation</span>}
          </div>
          {!isCollapsed && (
            <ArrowSquareOutIcon className="size-3 text-muted-foreground/60" />
          )}
        </a>
        <a
          href="https://github.com/gettako/tako"
          target="_blank"
          rel="noopener noreferrer"
          title={isCollapsed ? "Star on GitHub" : undefined}
          className={cn(
            "flex h-9 items-center rounded-xl text-xs text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
            isCollapsed ? "justify-center p-2.5" : "justify-between px-3 py-2"
          )}
        >
          <div className="flex items-center gap-2.5">
            <StarIcon className="size-4 shrink-0" />
            {!isCollapsed && <span>Star on GitHub</span>}
          </div>
          {!isCollapsed && (
            <ArrowSquareOutIcon className="size-3 text-muted-foreground/60" />
          )}
        </a>
        <NavVersion isCollapsed={isCollapsed} className="text-xs" />
      </div>
    </aside>
  )
}
