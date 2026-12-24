"use client"

import type { ComponentType, ReactNode } from "react"
import type { Route } from "next"
import Link from "next/link"
import { DotsThreeIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { cn } from "@/lib/utils"

export interface PageHeaderAction {
  label: string
  icon?: ComponentType<{ className?: string }>
  iconClassName?: string
  onClick?: () => void
  href?: Route
  disabled?: boolean
  variant?: "default" | "outline"
  className?: string
  title?: string
  /** Red in the "..." menu. */
  destructive?: boolean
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
  /** The one action this page is for. Full width on phones. */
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
      size="md"
      variant={action.variant ?? "outline"}
      onClick={action.onClick}
      disabled={action.disabled}
      title={action.title}
      className={cn(
        "shrink-0 gap-1.5 text-xs",
        action.className,
        action.href ? "w-full" : className
      )}
    >
      {Icon && <Icon className={cn("size-3.5", action.iconClassName)} />}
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

function ActionsMenu({
  actions,
  className,
}: {
  actions: PageHeaderAction[]
  className?: string
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            size="icon-sm"
            variant="outline"
            className={cn("shrink-0", className)}
            aria-label="More actions"
          >
            <DotsThreeIcon weight="bold" className="size-4" />
          </Button>
        }
      />
      <DropdownMenuContent align="end" className="w-48">
        {actions.map((action) => {
          const Icon = action.icon
          return (
            <DropdownMenuItem
              key={action.label}
              disabled={action.disabled}
              onClick={action.onClick}
              render={action.href ? <Link href={action.href} /> : undefined}
              className={cn(
                "gap-2 text-xs",
                action.destructive &&
                  "text-destructive data-highlighted:bg-destructive/10 data-highlighted:text-destructive"
              )}
            >
              {Icon && (
                <Icon className={cn("size-3.5", action.iconClassName)} />
              )}
              <span>{action.label}</span>
            </DropdownMenuItem>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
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
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0 space-y-1">
        <div className="flex items-center justify-between gap-3 sm:justify-start">
          <div className="flex min-w-0 items-center gap-2.5">
            <h1 className="text-xl leading-7 font-medium text-foreground">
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

          {secondary.length > 0 && (
            <ActionsMenu actions={secondary} className="sm:hidden" />
          )}
        </div>

        {description && (
          <p className="hidden text-xs text-muted-foreground sm:block">
            {description}
          </p>
        )}
      </div>

      {(primary || primarySlot || secondary.length > 0) && (
        <div
          className={cn(
            "flex items-center gap-2",
            !primary && !primarySlot && "hidden sm:flex"
          )}
        >
          {!secondaryInMenu &&
            secondary.map((action) => (
              <ActionButton
                key={action.label}
                action={action}
                className="hidden sm:inline-flex"
              />
            ))}
          {primary && (
            <ActionButton
              action={{ variant: "default", ...primary }}
              className="w-full sm:w-auto"
            />
          )}
          {primarySlot && (
            <div className="w-full sm:w-auto [&>*]:w-full sm:[&>*]:w-auto">
              {primarySlot}
            </div>
          )}
          {secondaryInMenu && secondary.length > 0 && (
            <ActionsMenu
              actions={secondary}
              className="hidden sm:inline-flex"
            />
          )}
        </div>
      )}
    </div>
  )
}
