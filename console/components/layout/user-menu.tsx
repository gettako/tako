"use client"

import * as React from "react"
import Link from "next/link"
import { useRouter } from "next/navigation"
import {
  ArrowSquareOutIcon,
  BookOpenIcon,
  GearIcon,
  SignOutIcon,
  UserIcon,
} from "@phosphor-icons/react"

import { usePlatformData } from "@/context/platform-data-context"
import { UserAvatar } from "@/components/ui/user-avatar"
import { cn } from "@/lib/utils"

export function UserMenu() {
  const { currentUser, logout } = usePlatformData()
  const router = useRouter()
  const [open, setOpen] = React.useState(false)
  const [isLoggingOut, setIsLoggingOut] = React.useState(false)
  const menuRef = React.useRef<HTMLDivElement>(null)

  // Close the dropdown on outside click or Escape
  React.useEffect(() => {
    if (!open) return

    const handleClickOutside = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) {
        setOpen(false)
      }
    }

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setOpen(false)
      }
    }

    document.addEventListener("mousedown", handleClickOutside)
    document.addEventListener("keydown", handleKeyDown)
    return () => {
      document.removeEventListener("mousedown", handleClickOutside)
      document.removeEventListener("keydown", handleKeyDown)
    }
  }, [open])

  const handleLogout = async () => {
    setIsLoggingOut(true)
    try {
      await logout()
      setOpen(false)
      router.replace("/login")
    } catch {
      setOpen(false)
      router.replace("/login")
    } finally {
      setIsLoggingOut(false)
    }
  }

  return (
    <div ref={menuRef} className="relative">
      <button
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        aria-expanded={open}
        aria-haspopup="menu"
        title="Account profile & options"
        className={cn(
          "relative flex size-8 items-center justify-center overflow-clip rounded-lg border border-border bg-card text-xs font-semibold text-foreground transition-all hover:border-line-strong hover:bg-muted focus-visible:border-ring focus-visible:outline-hidden",
          open && "border-primary"
        )}
      >
        <UserAvatar
          id={currentUser?.id}
          name={currentUser?.name}
          avatarUrl={currentUser?.avatarUrl}
          className="size-full text-xs"
        />
      </button>

      {open && (
        <div
          role="menu"
          aria-orientation="vertical"
          className="absolute top-full right-0 z-50 mt-2 w-64 animate-in rounded-xl border border-border bg-popover p-1.5 shadow-lg fade-in-0 slide-in-from-bottom-1"
        >
          {/* User Profile Header */}
          <div className="border-b border-border px-3 py-2.5">
            <div className="flex items-center gap-2.5">
              <UserAvatar
                id={currentUser?.id}
                name={currentUser?.name}
                avatarUrl={currentUser?.avatarUrl}
                className="size-9 border border-border text-xs"
              />
              <div className="flex min-w-0 flex-col">
                <span className="truncate text-xs font-bold text-foreground">
                  {currentUser?.name || currentUser?.email || "Account"}
                </span>
                {currentUser?.email && (
                  <span className="truncate font-mono text-xs text-muted-foreground">
                    {currentUser.email}
                  </span>
                )}
              </div>
            </div>
          </div>

          {/* Navigation Links */}
          <div className="py-1">
            <Link
              href="/profile"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex items-center gap-2.5 px-2.5 py-2 text-xs font-medium text-foreground transition-colors hover:bg-muted"
            >
              <UserIcon className="size-3.5 text-muted-foreground" />
              <span>Profile & account</span>
            </Link>
            <Link
              href="/settings"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex items-center gap-2.5 px-2.5 py-2 text-xs font-medium text-foreground transition-colors hover:bg-muted"
            >
              <GearIcon className="size-3.5 text-muted-foreground" />
              <span>Cluster settings</span>
            </Link>
            <a
              href="https://docs.gettako.dev"
              target="_blank"
              rel="noopener noreferrer"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="flex items-center justify-between px-2.5 py-2 text-xs font-medium text-foreground transition-colors hover:bg-muted"
            >
              <div className="flex items-center gap-2.5">
                <BookOpenIcon className="size-3.5 text-muted-foreground" />
                <span>Documentation</span>
              </div>
              <ArrowSquareOutIcon className="size-3 text-muted-foreground/60" />
            </a>
          </div>

          {/* Logout Row */}
          <div className="border-t border-border pt-1">
            <button
              type="button"
              role="menuitem"
              onClick={handleLogout}
              disabled={isLoggingOut}
              className="flex w-full items-center gap-2.5 px-2.5 py-2 text-left text-xs font-medium text-destructive transition-colors hover:bg-destructive/10 disabled:opacity-50"
            >
              <SignOutIcon className="size-3.5" />
              <span>{isLoggingOut ? "Logging out..." : "Log out"}</span>
            </button>
          </div>
        </div>
      )}
    </div>
  )
}
