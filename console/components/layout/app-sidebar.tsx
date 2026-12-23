"use client"

import Link from "next/link"
import { usePathname } from "next/navigation"
import { BookOpen, ExternalLink, Star } from "lucide-react"
import { motion } from "motion/react"

import { NavVersion } from "@/components/layout/nav-version"
import { sidebarNavigationGroups } from "@/config/navigation"
import { siteConfig } from "@/config/site"
import { TakoLockup } from "@/components/ui/tako-lockup"
import { TakoLogo } from "@/components/ui/tako-logo"
import { isNavigationItemActive } from "@/lib/navigation"
import { cn } from "@/lib/utils"

interface AppSidebarProps {
  isCollapsed: boolean
  navBadges: Record<string, string | undefined>
}

export function AppSidebar({ isCollapsed, navBadges }: AppSidebarProps) {
  const pathname = usePathname()

  return (
    <aside
      className={cn(
        "hidden h-full shrink-0 flex-col border-r border-border bg-sidebar transition-[width] duration-180 ease-in-out select-none lg:flex",
        isCollapsed ? "w-[68px]" : "w-64"
      )}
    >
      {/* Brand Header: Exactly h-14 to seamlessly align with the top header border */}
      <div
        className={cn(
          "flex h-14 shrink-0 items-center border-b border-border px-4",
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
      <nav className="flex-1 space-y-4 overflow-y-auto p-2.5">
        {sidebarNavigationGroups.map((group, groupIdx) => (
          <div key={group.title} className="space-y-1">
            {!isCollapsed ? (
              <div className="px-2.5 pb-1 tk-label text-muted-foreground">
                {group.title}
              </div>
            ) : groupIdx > 0 ? (
              <div className="mx-1 my-2 border-t border-border/40" />
            ) : null}

            {group.items.map((item) => {
              const active = isNavigationItemActive(pathname, item.href)
              const badge = navBadges[item.href]
              const Icon = item.icon
              return (
                <Link
                  key={item.href}
                  href={item.href}
                  title={isCollapsed ? item.name : undefined}
                  className={cn(
                    "relative flex items-center text-[13px] font-medium transition-colors duration-120",
                    isCollapsed
                      ? "justify-center p-2.5"
                      : "justify-between px-3 py-2",
                    active
                      ? "font-semibold text-foreground"
                      : "text-muted-foreground hover:bg-muted/80 hover:text-foreground"
                  )}
                >
                  {active && (
                    <motion.div
                      layoutId="sidebar-active-indicator"
                      className="absolute inset-0 border-l-2 border-primary bg-[var(--tk-tako-tint)]"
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
                    <Icon className="size-4 shrink-0" />
                    {!isCollapsed && <span>{item.name}</span>}
                  </div>
                  {!isCollapsed && badge && (
                    <span
                      className={cn(
                        "relative z-10 px-1.5 py-0.5 font-mono text-xs",
                        active
                          ? "bg-background text-foreground"
                          : "bg-muted text-muted-foreground"
                      )}
                    >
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
        ))}
      </nav>

      {/* External links */}
      <div className="shrink-0 border-t border-border p-2">
        <a
          href="https://docs.gettako.dev"
          target="_blank"
          rel="noopener noreferrer"
          title={isCollapsed ? "Documentation (docs.gettako.dev)" : undefined}
          className={cn(
            "flex items-center text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
            isCollapsed ? "justify-center p-2.5" : "justify-between px-3 py-2"
          )}
        >
          <div className="flex items-center gap-2.5">
            <BookOpen className="size-4 shrink-0" />
            {!isCollapsed && <span>Documentation</span>}
          </div>
          {!isCollapsed && (
            <ExternalLink className="size-3 text-muted-foreground/60" />
          )}
        </a>
        <a
          href="https://github.com/gettako/tako"
          target="_blank"
          rel="noopener noreferrer"
          title={isCollapsed ? "Star on GitHub" : undefined}
          className={cn(
            "flex items-center text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
            isCollapsed ? "justify-center p-2.5" : "justify-between px-3 py-2"
          )}
        >
          <div className="flex items-center gap-2.5">
            <Star className="size-4 shrink-0" />
            {!isCollapsed && <span>Star on GitHub</span>}
          </div>
          {!isCollapsed && (
            <ExternalLink className="size-3 text-muted-foreground/60" />
          )}
        </a>
        <NavVersion isCollapsed={isCollapsed} className="text-xs" />
      </div>
    </aside>
  )
}
