"use client"

import Link from "next/link"
import { usePathname } from "next/navigation"
import {
  ArrowSquareOutIcon,
  BookOpenIcon,
  StarIcon,
  XIcon,
} from "@phosphor-icons/react"

import { NavVersion } from "@/components/layout/nav-version"
import { Button } from "@/components/ui/button"
import { NavBranch } from "@/components/layout/nav-branch"
import { sidebarNavigationGroups } from "@/config/navigation"
import { TakoLockup } from "@/components/ui/tako-lockup"
import { useNavigationGroups } from "@/hooks/use-navigation-groups"
import { isNavigationItemActive } from "@/lib/navigation"
import { cn } from "@/lib/utils"

interface MobileNavigationProps {
  open: boolean
  onClose: () => void
  navBadges: Record<string, string | undefined>
}

export function MobileNavigation({
  open,
  onClose,
  navBadges,
}: MobileNavigationProps) {
  const pathname = usePathname()
  const groups = useNavigationGroups(sidebarNavigationGroups)

  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 lg:hidden">
      <button
        type="button"
        aria-label="Close navigation"
        className="fixed inset-0 h-full w-full cursor-default border-none bg-black/60 p-0"
        onClick={onClose}
      />

      <div className="tk-frame relative z-10 h-full w-72 overflow-y-auto p-4">
        <div className="flex items-center justify-between border-b border-border pb-4">
          <Link
            href="/dashboard"
            onClick={onClose}
            className="flex items-center gap-2 font-semibold"
          >
            <TakoLockup height={26} />
          </Link>
          <Button
            size="icon-sm"
            variant="ghost"
            onClick={onClose}
            aria-label="Close navigation"
          >
            <XIcon className="size-4" />
          </Button>
        </div>

        <nav className="mt-4 space-y-4">
          {groups.map((group) => (
            <div key={group.title} className="space-y-1">
              <div className="px-3 pb-1 tk-label text-muted-foreground">
                {group.title}
              </div>
              <div className="relative space-y-1 pl-6">
                <NavBranch
                  index={group.items.findIndex((item) =>
                    isNavigationItemActive(pathname, item.href)
                  )}
                  itemHeight={44}
                />
                {group.items.map((item) => {
                  const active = isNavigationItemActive(pathname, item.href)
                  const badge = navBadges[item.href]
                  const Icon = item.icon
                  return (
                    <Link
                      key={item.href}
                      href={item.href}
                      onClick={onClose}
                      className={cn(
                        "flex h-11 items-center justify-between rounded-lg px-3 text-sm",
                        active
                          ? "bg-[var(--tk-frame-active)] font-medium text-foreground"
                          : "text-muted-foreground hover:bg-muted hover:text-foreground"
                      )}
                    >
                      <div className="flex items-center gap-2.5">
                        <Icon
                          className={cn(
                            "size-4 shrink-0",
                            active && "text-[var(--tk-brand)]"
                          )}
                          weight={active ? "duotone" : "regular"}
                        />
                        <span>{item.name}</span>
                      </div>
                      {badge && (
                        <span className="px-1.5 py-0.5 font-mono text-xs">
                          {badge}
                        </span>
                      )}
                    </Link>
                  )
                })}
              </div>
            </div>
          ))}

          <div className="border-t border-border pt-2">
            <a
              href="https://docs.gettako.dev"
              target="_blank"
              rel="noopener noreferrer"
              onClick={onClose}
              className="flex min-h-11 items-center justify-between rounded-xl px-3 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              <div className="flex items-center gap-2.5">
                <BookOpenIcon className="size-4 shrink-0" />
                <span>Documentation</span>
              </div>
              <ArrowSquareOutIcon className="size-3.5 text-muted-foreground/60" />
            </a>
            <a
              href="https://github.com/gettako/tako"
              target="_blank"
              rel="noopener noreferrer"
              onClick={onClose}
              className="flex min-h-11 items-center justify-between rounded-xl px-3 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              <div className="flex items-center gap-2.5">
                <StarIcon className="size-4 shrink-0" />
                <span>Star on GitHub</span>
              </div>
              <ArrowSquareOutIcon className="size-3.5 text-muted-foreground/60" />
            </a>
            <NavVersion onClick={onClose} className="text-sm" />
          </div>
        </nav>
      </div>
    </div>
  )
}
