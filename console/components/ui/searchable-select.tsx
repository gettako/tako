"use client"

import * as React from "react"
import {
  CaretDownIcon,
  CheckIcon,
  MagnifyingGlassIcon,
  XIcon,
} from "@phosphor-icons/react"
import { Popover as PopoverPrimitive } from "@base-ui/react/popover"

import { Button } from "@/components/ui/button"
import { Flag } from "@/components/ui/flag"
import { Input } from "@/components/ui/input"
import type { SelectOption } from "@/lib/select-option"
import { cn } from "@/lib/utils"

export type { SelectOption } from "@/lib/select-option"

interface SearchableSelectProps {
  options: SelectOption[]
  value: string
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
  className?: string
  triggerClassName?: string
  dropdownClassName?: string
  size?: "default" | "sm"
  /** Has the line of a card, for a select that filters or navigates instead of filling in a form. */
  quiet?: boolean
  align?: "start" | "end"
  id?: string
  name?: string
  "aria-label"?: string
  "aria-labelledby"?: string
}

export function SearchableSelect({
  options,
  value,
  onChange,
  placeholder = "Select an option...",
  disabled = false,
  className,
  triggerClassName,
  dropdownClassName,
  size = "default",
  quiet = size === "sm",
  align = "start",
  id,
  name,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledby,
}: SearchableSelectProps) {
  const [open, setOpen] = React.useState(false)
  const [searchQuery, setSearchQuery] = React.useState("")
  const inputRef = React.useRef<HTMLInputElement>(null)
  const listboxId = React.useId()

  const selectedOption = options.find((opt) => opt.value === value)

  const filteredOptions = React.useMemo(() => {
    if (!searchQuery.trim()) return options
    const q = searchQuery.toLowerCase()
    return options.filter(
      (opt) =>
        opt.label.toLowerCase().includes(q) ||
        (opt.description && opt.description.toLowerCase().includes(q)) ||
        opt.value.toLowerCase().includes(q) ||
        (opt.badge && opt.badge.toLowerCase().includes(q))
    )
  }, [options, searchQuery])

  const handleOpenChange = React.useCallback((nextOpen: boolean) => {
    setOpen(nextOpen)
    if (!nextOpen) {
      setSearchQuery("")
    }
  }, [])

  return (
    <div className={cn("w-full", className)}>
      <PopoverPrimitive.Root open={open} onOpenChange={handleOpenChange}>
        <PopoverPrimitive.Trigger
          render={
            <Button
              id={id}
              name={name}
              type="button"
              role="combobox"
              aria-label={ariaLabel}
              aria-labelledby={ariaLabelledby}
              aria-expanded={open}
              aria-haspopup="listbox"
              aria-controls={listboxId}
              disabled={disabled}
              variant="outline"
              size={size}
              className={cn(
                size === "sm"
                  ? "w-full justify-between bg-background px-2 text-base font-normal hover:bg-muted/40 md:text-xs"
                  : "w-full justify-between bg-background px-2.5 text-base font-normal hover:bg-muted/30 md:text-sm",
                !selectedOption && "text-muted-foreground",
                quiet
                  ? "border-border dark:border-border"
                  : "border-input dark:border-input",
                open && "border-ring dark:border-ring",
                triggerClassName
              )}
            >
              <span className="flex min-w-0 flex-1 items-center gap-1.5 text-left">
                {selectedOption?.flag && (
                  <Flag
                    src={selectedOption.flag}
                    alt=""
                    width={18}
                    height={12}
                    className="h-3"
                  />
                )}
                {selectedOption?.icon && !selectedOption.flag && (
                  <selectedOption.icon className="size-3.5 shrink-0 text-muted-foreground" />
                )}
                <span className="truncate">
                  {selectedOption ? selectedOption.label : placeholder}
                </span>
                {selectedOption?.badge && (
                  <span className="py-0.2 mr-1 ml-auto shrink-0 bg-muted px-1 font-mono text-xs text-muted-foreground">
                    {selectedOption.badge}
                  </span>
                )}
              </span>
              <CaretDownIcon
                className={cn(
                  "shrink-0 text-muted-foreground transition-transform duration-180",
                  open && "rotate-180"
                )}
              />
            </Button>
          }
        />

        <PopoverPrimitive.Portal>
          <PopoverPrimitive.Positioner
            side="bottom"
            sideOffset={4}
            align={align}
            className="z-[70]"
          >
            <PopoverPrimitive.Popup
              id={listboxId}
              role="listbox"
              initialFocus={inputRef}
              className={cn(
                "max-h-72 w-[var(--anchor-width)] max-w-[var(--available-width)] min-w-[220px] overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-lg duration-120 outline-none data-open:animate-in data-open:fade-in-0 data-open:slide-in-from-bottom-1 data-closed:animate-out data-closed:fade-out-0",
                dropdownClassName
              )}
            >
              {/* Search Input Bar */}
              <div className="flex items-center border-b border-border bg-muted/20 px-2.5 py-1.5">
                <MagnifyingGlassIcon className="mr-2 size-3.5 shrink-0 text-muted-foreground" />
                <Input
                  ref={inputRef}
                  type="text"
                  placeholder="Search..."
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault()
                      e.stopPropagation()
                      const first = filteredOptions.find((o) => !o.disabled)
                      if (first) {
                        onChange(first.value)
                        handleOpenChange(false)
                      }
                    } else if (e.key === "Escape") {
                      e.preventDefault()
                      e.stopPropagation()
                      handleOpenChange(false)
                    }
                  }}
                  className="h-9 border-none bg-transparent p-0 text-xs focus-visible:outline-none sm:h-7"
                />
                {searchQuery && (
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    onClick={(e) => {
                      e.stopPropagation()
                      setSearchQuery("")
                      inputRef.current?.focus()
                    }}
                    className="text-muted-foreground hover:text-foreground"
                    aria-label="Clear Search"
                  >
                    <XIcon />
                  </Button>
                )}
              </div>

              {/* Options List */}
              <div className="max-h-56 overflow-y-auto p-1 text-xs">
                {filteredOptions.length === 0 ? (
                  <div className="py-4 text-center text-xs text-muted-foreground">
                    No matching options found.
                  </div>
                ) : (
                  filteredOptions.map((opt) => {
                    const isSelected = opt.value === value
                    const Icon = opt.icon
                    return (
                      <button
                        key={opt.value}
                        type="button"
                        role="option"
                        aria-selected={isSelected}
                        disabled={opt.disabled}
                        onClick={() => {
                          onChange(opt.value)
                          handleOpenChange(false)
                        }}
                        className={cn(
                          "flex w-full items-center justify-between px-2.5 py-1.5 text-left text-sm transition-colors disabled:pointer-events-none disabled:text-muted-foreground max-sm:min-h-11",
                          isSelected
                            ? "bg-primary font-medium text-primary-foreground"
                            : "text-foreground hover:bg-muted"
                        )}
                      >
                        <div className="flex min-w-0 flex-1 items-center gap-2">
                          {opt.flag && (
                            <Flag
                              src={opt.flag}
                              alt=""
                              width={18}
                              height={12}
                              className="h-3"
                            />
                          )}
                          {Icon && !opt.flag && (
                            <Icon
                              className={cn(
                                "size-3.5 shrink-0",
                                isSelected
                                  ? "text-primary-foreground"
                                  : "text-muted-foreground"
                              )}
                            />
                          )}
                          <div className="truncate">
                            <div className="truncate font-medium">
                              {opt.label}
                            </div>
                            {opt.description && (
                              <div
                                className={cn(
                                  "truncate font-mono text-xs",
                                  isSelected
                                    ? "text-primary-foreground/80"
                                    : "text-muted-foreground"
                                )}
                              >
                                {opt.description}
                              </div>
                            )}
                          </div>
                        </div>
                        {/* The check comes first, so that the badges keep one right edge. */}
                        {isSelected && (
                          <CheckIcon className="ml-2 size-3.5 shrink-0 text-primary-foreground" />
                        )}
                        {opt.badge && (
                          <span
                            className={cn(
                              "py-0.2 ml-2 shrink-0 px-1 font-mono text-xs",
                              isSelected
                                ? "bg-primary-foreground/20 text-primary-foreground"
                                : "bg-muted text-muted-foreground"
                            )}
                          >
                            {opt.badge}
                          </span>
                        )}
                      </button>
                    )
                  })
                )}
              </div>
            </PopoverPrimitive.Popup>
          </PopoverPrimitive.Positioner>
        </PopoverPrimitive.Portal>
      </PopoverPrimitive.Root>
    </div>
  )
}
