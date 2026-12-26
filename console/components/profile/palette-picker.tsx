"use client"

import * as React from "react"
import { PaletteIcon } from "@phosphor-icons/react"

import { Checkbox } from "@/components/ui/checkbox"
import {
  currentPalette,
  PALETTES,
  setPalette,
  type PaletteId,
} from "@/lib/palette"

const noSubscription = () => () => {}

type Colors = (typeof PALETTES)[number]["light" | "dark"]

function Preview({ colors }: { colors: Colors }) {
  return (
    <span
      className="flex flex-1 items-center p-4"
      style={{ background: colors.page }}
    >
      <span
        className="flex w-full flex-col gap-2 rounded-[10px_10px_4px_4px] border p-3"
        style={{ background: colors.card, borderColor: colors.line }}
      >
        <span
          className="h-1.5 w-3/4 rounded-full"
          style={{ background: colors.line }}
        />
        <span
          className="h-3 w-8 rounded-sm"
          style={{ background: colors.accent }}
        />
      </span>
    </span>
  )
}

export function PalettePicker() {
  const saved = React.useSyncExternalStore(
    noSubscription,
    currentPalette,
    () => null
  )
  const [chosen, setChosen] = React.useState<PaletteId | null>(null)
  const selected = chosen ?? saved

  return (
    <section
      aria-labelledby="palette-title"
      className="border border-border bg-card p-5"
    >
      <h2
        id="palette-title"
        className="flex items-center gap-2 border-b border-border pb-3 text-sm font-semibold"
      >
        <PaletteIcon className="size-4 text-primary" />
        Theme
      </h2>
      <div
        role="radiogroup"
        aria-labelledby="palette-title"
        className="grid gap-4 pt-4 sm:grid-cols-2 lg:max-w-2xl"
      >
        {PALETTES.map((palette) => (
          <label
            key={palette.id}
            className="cursor-pointer overflow-hidden rounded-lg border border-border has-checked:border-primary has-focus-visible:outline has-focus-visible:outline-offset-2 has-focus-visible:outline-ring"
          >
            <span aria-hidden className="flex">
              <Preview colors={palette.light} />
              <Preview colors={palette.dark} />
            </span>
            <span className="flex min-h-11 items-center gap-2 border-t border-border px-3 text-xs font-medium">
              <Checkbox
                type="radio"
                name="palette"
                checked={selected === palette.id}
                onChange={() => {
                  setPalette(palette.id)
                  setChosen(palette.id)
                }}
              />
              {palette.name}
            </span>
          </label>
        ))}
      </div>
    </section>
  )
}
