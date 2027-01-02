"use client"

import * as React from "react"
import {
  CalendarBlankIcon,
  CaretLeftIcon,
  CaretRightIcon,
} from "@phosphor-icons/react"
import { Popover } from "@base-ui/react/popover"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  addDays,
  addMonths,
  clockOf,
  formatClock,
  formatDateTime,
  isSameDay,
  monthGrid,
  parseClock,
  withClock,
  zoneOf,
} from "@/lib/date-time"
import { cn } from "@/lib/utils"

const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]
const HALF_HOURS = Array.from({ length: 48 }, (_, i) => i * 30)
const SELECTED = "bg-primary font-medium text-primary-foreground"

/** A moment in the zone of the browser. */
export function DateTimePicker({
  id,
  labelId,
  value,
  min,
  suggested,
  onChange,
}: {
  id: string
  /** The label of the field, which is read together with the value. */
  labelId: string
  value?: Date
  /** Nothing before it can be chosen. */
  min?: Date
  /** Where it opens without a value, and what a choice of only a day or a time is completed with. */
  suggested: Date
  onChange: (value: Date) => void
}) {
  const [isOpen, setIsOpen] = React.useState(false)
  const dayRef = React.useRef<HTMLButtonElement>(null)

  return (
    <Popover.Root open={isOpen} onOpenChange={setIsOpen}>
      <Popover.Trigger
        render={
          <Button
            id={id}
            type="button"
            variant="outline"
            aria-labelledby={`${labelId} ${id}`}
            className={cn(
              "w-full justify-start gap-2 border-input bg-background px-2.5 text-base font-normal tabular-nums hover:bg-muted/30 md:text-sm dark:border-input",
              isOpen && "border-ring dark:border-ring"
            )}
          >
            <CalendarBlankIcon className="text-muted-foreground" />
            {value ? (
              <>
                <span className="truncate">{formatDateTime(value)}</span>
                <span className="ml-auto text-xs text-muted-foreground">
                  {zoneOf(value)}
                </span>
              </>
            ) : (
              <span className="truncate text-muted-foreground">
                Choose a date and time
              </span>
            )}
          </Button>
        }
      />
      <Popover.Portal>
        <Popover.Positioner
          side="bottom"
          sideOffset={4}
          align="start"
          collisionPadding={8}
          className="z-[70]"
        >
          <Popover.Popup
            initialFocus={dayRef}
            aria-labelledby={labelId}
            className="max-h-(--available-height) w-[calc(100vw-2rem)] overflow-y-auto rounded-xl border border-border bg-popover text-popover-foreground shadow-lg duration-120 outline-none sm:w-auto data-open:animate-in data-open:fade-in-0 data-open:slide-in-from-bottom-1 data-closed:animate-out data-closed:fade-out-0"
          >
            <Choices
              dayRef={dayRef}
              value={value}
              min={min}
              base={value ?? suggested}
              onChange={onChange}
              onClose={() => setIsOpen(false)}
            />
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}

/** It is mounted with the popup, so each opening starts at the value. */
function Choices({
  dayRef,
  value,
  min,
  base,
  onChange,
  onClose,
}: {
  dayRef: React.RefObject<HTMLButtonElement | null>
  value?: Date
  min?: Date
  base: Date
  onChange: (value: Date) => void
  onClose: () => void
}) {
  // The day that the arrow keys start from. Its month is the one in view.
  const [cursor, setCursor] = React.useState(base)
  const [typed, setTyped] = React.useState<string>()
  const isMoving = React.useRef(false)
  const timesRef = React.useRef<HTMLDivElement>(null)
  const clock = clockOf(base)

  React.useEffect(() => {
    if (isMoving.current) dayRef.current?.focus()
    isMoving.current = false
  }, [cursor, dayRef])

  React.useEffect(() => {
    const list = timesRef.current
    const item = list?.children[Math.floor(clock / 30)] as
      | HTMLElement
      | undefined
    if (!list || !item) return
    list.scrollTo({
      top: item.offsetTop - list.clientHeight / 2 + item.offsetHeight / 2,
      left: item.offsetLeft - list.clientWidth / 2 + item.offsetWidth / 2,
    })
  }, [clock])

  const isTooEarly = (day: Date) =>
    Boolean(min && addDays(day, 1).getTime() <= min.getTime())

  const handleKeyDown = (event: React.KeyboardEvent) => {
    const weekday = (cursor.getDay() + 6) % 7
    const next = {
      ArrowLeft: () => addDays(cursor, -1),
      ArrowRight: () => addDays(cursor, 1),
      ArrowUp: () => addDays(cursor, -7),
      ArrowDown: () => addDays(cursor, 7),
      Home: () => addDays(cursor, -weekday),
      End: () => addDays(cursor, 6 - weekday),
      PageUp: () => addMonths(cursor, -1),
      PageDown: () => addMonths(cursor, 1),
    }[event.key]
    if (!next) return
    event.preventDefault()
    isMoving.current = true
    setCursor(next())
  }

  const handleType = (text: string) => {
    setTyped(text)
    const minutes = parseClock(text)
    if (minutes !== undefined) onChange(withClock(base, minutes))
  }

  return (
    <>
      <div className="flex flex-col sm:flex-row">
        <div className="p-3">
          <div className="flex items-center justify-between">
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label="Previous Month"
              onClick={() => setCursor(addMonths(cursor, -1))}
            >
              <CaretLeftIcon />
            </Button>
            <p aria-live="polite" className="text-sm font-medium">
              {cursor.toLocaleDateString("en-GB", {
                month: "long",
                year: "numeric",
              })}
            </p>
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label="Next Month"
              onClick={() => setCursor(addMonths(cursor, 1))}
            >
              <CaretRightIcon />
            </Button>
          </div>
          <div role="grid" aria-label="Day" className="mt-2">
            <div role="row" className="grid grid-cols-7">
              {WEEKDAYS.map((day) => (
                <span
                  key={day}
                  role="columnheader"
                  className="py-1 text-center text-xs text-muted-foreground"
                >
                  {day}
                </span>
              ))}
            </div>
            {monthGrid(cursor).map((week) => (
              <div
                key={week[0].getTime()}
                role="row"
                className="grid grid-cols-7"
              >
                {week.map((day) => {
                  const isSelected = Boolean(value && isSameDay(day, value))
                  const isCursor = isSameDay(day, cursor)
                  const isToday = isSameDay(day, new Date())
                  return (
                    <div
                      key={day.getTime()}
                      role="gridcell"
                      aria-selected={isSelected}
                    >
                      <button
                        ref={isCursor ? dayRef : undefined}
                        type="button"
                        tabIndex={isCursor ? 0 : -1}
                        aria-label={day.toLocaleDateString("en-GB", {
                          weekday: "long",
                          day: "numeric",
                          month: "long",
                          year: "numeric",
                        })}
                        aria-current={isToday ? "date" : undefined}
                        // It stays in reach of the arrow keys.
                        aria-disabled={isTooEarly(day) || undefined}
                        onKeyDown={handleKeyDown}
                        onClick={() => {
                          if (isTooEarly(day)) return
                          setCursor(day)
                          setTyped(undefined)
                          onChange(withClock(day, clock))
                        }}
                        className={cn(
                          "flex h-10 w-full items-center justify-center rounded-md text-sm tabular-nums transition-colors sm:size-9",
                          isSelected
                            ? SELECTED
                            : isTooEarly(day)
                              ? "cursor-not-allowed text-muted-foreground line-through opacity-50"
                              : day.getMonth() === cursor.getMonth()
                                ? "hover:bg-muted"
                                : "text-muted-foreground hover:bg-muted",
                          isToday && "font-medium underline underline-offset-4"
                        )}
                      >
                        {day.getDate()}
                      </button>
                    </div>
                  )
                })}
              </div>
            ))}
          </div>
        </div>
        <div className="relative border-border max-sm:border-t sm:w-20 sm:border-l">
          <div
            ref={timesRef}
            role="group"
            aria-label="Time"
            className="flex gap-1 overflow-auto p-2 sm:absolute sm:inset-0 sm:flex-col sm:gap-0"
          >
            {HALF_HOURS.map((minutes) => {
              const isSelected = value && minutes === clock
              const isBeforeMin = Boolean(
                min && withClock(base, minutes).getTime() < min.getTime()
              )
              return (
                <button
                  key={minutes}
                  type="button"
                  // One stop for the keyboard. The field below takes any time.
                  tabIndex={minutes === Math.floor(clock / 30) * 30 ? 0 : -1}
                  aria-pressed={Boolean(isSelected)}
                  disabled={isBeforeMin}
                  onClick={() => {
                    setTyped(undefined)
                    onChange(withClock(base, minutes))
                  }}
                  className={cn(
                    "shrink-0 rounded-md px-2.5 py-1.5 text-sm tabular-nums transition-colors disabled:opacity-50 max-sm:min-h-10",
                    isSelected ? SELECTED : "hover:bg-muted"
                  )}
                >
                  {formatClock(minutes)}
                </button>
              )
            })}
          </div>
        </div>
      </div>
      <div className="flex items-center gap-2 border-t border-border p-3">
        <Input
          aria-label="Exact time"
          inputMode="numeric"
          autoComplete="off"
          maxLength={5}
          size="sm"
          value={typed ?? formatClock(clock)}
          onFocus={(e) => e.target.select()}
          onChange={(e) => handleType(e.target.value)}
          onBlur={() => setTyped(undefined)}
          onKeyDown={(e) => {
            if (e.key !== "Enter") return
            e.preventDefault()
            onClose()
          }}
          className="w-18 text-center tabular-nums"
        />
        <span className="text-xs text-muted-foreground">{zoneOf(base)}</span>
        <Button
          type="button"
          size="sm"
          className="ml-auto"
          onClick={() => {
            if (!value) onChange(base)
            onClose()
          }}
        >
          Done
        </Button>
      </div>
    </>
  )
}
