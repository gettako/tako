"use client"

import { Fragment, type ComponentType, type ReactNode } from "react"
import type { Route } from "next"
import Link from "next/link"
import { DotsThreeIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { cn } from "@/lib/utils"

export interface Action {
  label: string
  icon: ComponentType<{ className?: string }>
  iconClassName?: string
  onClick?: () => void
  href?: Route
  disabled?: boolean
  /** Deletes or stops something: red, last, and under a line. */
  destructive?: boolean
  /** Starts another group in a long menu. */
  separatorBefore?: boolean
}

/** The "..." menu. Every menu of actions in the console is this one, so that all look the same. */
export function ActionsMenu({
  label = "More actions",
  actions,
  inHeader = false,
  icon,
  className,
}: {
  label?: string
  actions: Action[]
  /** Beside the buttons of a page header, not in a card or a toolbar. */
  inHeader?: boolean
  /** In place of the dots for a moment, such as a check after a copy. */
  icon?: ReactNode
  className?: string
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            size={inHeader ? "icon" : "icon-sm"}
            variant={inHeader ? "outline" : "ghost"}
            className={cn(
              "shrink-0",
              !inHeader && "relative z-10 text-muted-foreground",
              className
            )}
            title={label}
            aria-label={label}
          >
            {icon || <DotsThreeIcon weight="bold" />}
          </Button>
        }
      />
      <DropdownMenuContent>
        {actions.map((action, i) => {
          const Icon = action.icon
          return (
            <Fragment key={action.label}>
              {i > 0 &&
                (action.separatorBefore ||
                  (action.destructive && !actions[i - 1].destructive)) && (
                  <DropdownMenuSeparator />
                )}
              <DropdownMenuItem
                disabled={action.disabled}
                onClick={action.onClick}
                render={action.href ? <Link href={action.href} /> : undefined}
                className={cn(
                  action.destructive &&
                    "text-destructive data-highlighted:bg-destructive/10 data-highlighted:text-destructive"
                )}
              >
                <Icon
                  className={cn(
                    "size-4 shrink-0",
                    !action.destructive && "text-muted-foreground",
                    action.iconClassName
                  )}
                />
                <span>{action.label}</span>
              </DropdownMenuItem>
            </Fragment>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** The three main actions of a table row, as icons. */
const IN_SIGHT = 3

/** The actions of a table row: the first three as icons, the rest in the "..." menu. */
export function RowActions({
  name,
  actions,
}: {
  name: string
  actions: Action[]
}) {
  const more = actions.slice(IN_SIGHT)
  return (
    <>
      {actions
        .slice(0, IN_SIGHT)
        .map(({ label, icon: Icon, onClick, disabled, destructive }) => (
          <Button
            key={label}
            type="button"
            size="icon-sm"
            variant="ghost"
            title={label}
            aria-label={`${label} ${name}`}
            disabled={disabled}
            onClick={onClick}
            className={cn(
              "text-muted-foreground",
              destructive && "hover:bg-destructive/10 hover:text-destructive"
            )}
          >
            <Icon />
          </Button>
        ))}
      {more.length > 0 && (
        <ActionsMenu label={`More actions for ${name}`} actions={more} />
      )}
    </>
  )
}
