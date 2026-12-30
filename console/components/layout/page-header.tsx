"use client"

import { type ReactNode } from "react"
import Link from "next/link"

import { Button } from "@/components/ui/button"
import { ActionsMenu, type Action } from "@/components/ui/actions-menu"
import { cn } from "@/lib/utils"

export interface PageHeaderAction extends Action {
  variant?: "default" | "outline"
  className?: string
  title?: string
  /** Never a button: in the "..." menu on every screen size. */
  menuOnly?: boolean
}

export interface PageHeaderStatus {
  label: string
  dotClass: string
  badgeClass: string
}

interface PageHeaderProps {
  title: string
  /** Hidden on phones: the title already names the page. */
  description?: string
  /** A dot on phones, a labelled badge from `sm` up. */
  status?: PageHeaderStatus
  /** Extra badge next to the title, such as an environment. */
  badge?: ReactNode
  /** The one action this page is for. */
  primary?: PageHeaderAction
  /** A custom control in the primary slot, for example a dropdown. */
  primarySlot?: ReactNode
  /** Everything else: buttons from `sm` up, a "..." menu on phones. */
  secondary?: PageHeaderAction[]
  /** Keep the secondary actions in the "..." menu on every screen size. */
  secondaryInMenu?: boolean
}

function ActionButton({
  action,
  className,
}: {
  action: PageHeaderAction
  className?: string
}) {
  const Icon = action.icon
  const button = (
    <Button
      type="button"
      variant={action.variant ?? "outline"}
      onClick={action.onClick}
      disabled={action.disabled}
      title={action.title}
      className={cn(
        "shrink-0",
        action.className,
        action.href ? "w-full" : className
      )}
    >
      {Icon && <Icon className={action.iconClassName} />}
      <span>{action.label}</span>
    </Button>
  )
  return action.href ? (
    <Link href={action.href} className={className}>
      {button}
    </Link>
  ) : (
    button
  )
}

export function PageHeader({
  title,
  description,
  status,
  badge,
  primary,
  primarySlot,
  secondary = [],
  secondaryInMenu = false,
}: PageHeaderProps) {
  // From `sm` up the menu holds only what is not already a button beside it.
  const inMenu = secondaryInMenu
    ? secondary
    : secondary.filter((action) => action.menuOnly)
  return (
    <div className="flex items-center justify-between gap-3">
      <div className="min-w-0 space-y-1">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
          <h1 className="min-w-0 text-xl leading-7 font-medium break-words text-foreground">
            {title}
          </h1>
          {status && (
            <>
              <span title={status.label} className="shrink-0 sm:hidden">
                <span className={cn("block size-2.5", status.dotClass)} />
                <span className="sr-only">{status.label}</span>
              </span>
              <div
                className={cn(
                  "hidden items-center gap-1.5 border px-2.5 py-0.5 font-mono text-xs font-medium tracking-wide sm:inline-flex",
                  status.badgeClass
                )}
              >
                <span className={cn("size-1.5", status.dotClass)} />
                <span>{status.label}</span>
              </div>
            </>
          )}
          {badge}
        </div>

        {description && (
          <p className="hidden text-xs text-muted-foreground sm:block">
            {description}
          </p>
        )}
      </div>

      {(primary || primarySlot || secondary.length > 0) && (
        <div className="flex shrink-0 items-center gap-2">
          {!secondaryInMenu &&
            secondary
              .filter((action) => !action.menuOnly)
              .map((action) => (
                <ActionButton
                  key={action.label}
                  action={action}
                  className="hidden sm:inline-flex"
                />
              ))}
          {primary && (
            <ActionButton action={{ variant: "default", ...primary }} />
          )}
          {primarySlot}
          {inMenu.length > 0 && (
            <ActionsMenu inHeader actions={inMenu} className="max-sm:hidden" />
          )}
          {secondary.length > 0 && (
            <ActionsMenu inHeader actions={secondary} className="sm:hidden" />
          )}
        </div>
      )}
    </div>
  )
}
