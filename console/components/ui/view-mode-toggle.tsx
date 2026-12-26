"use client"

import { GridFourIcon, NetworkIcon, TableIcon } from "@phosphor-icons/react"

import { Segmented } from "@/components/ui/segmented"
import type { ViewMode } from "@/context/platform-data-context"

const MODES = {
  grid: { label: "Grid", icon: GridFourIcon },
  table: { label: "Table", icon: TableIcon },
  topology: { label: "Topology", icon: NetworkIcon },
} as const

export function ViewModeToggle({
  mode,
  modes = ["grid", "table"],
  onModeChange,
}: {
  mode: ViewMode
  modes?: ViewMode[]
  onModeChange: (mode: ViewMode) => void
}) {
  return (
    <Segmented
      label="View mode toggle"
      options={modes.map((id) => ({ id, ...MODES[id] }))}
      value={mode}
      onChange={onModeChange}
    />
  )
}
