"use client"

import * as React from "react"
import DottedMap from "dotted-map"
import Image from "next/image"

import { percentToLatLng, projectCoordinatesToPercent } from "@/lib/node-geo"
import { roundCoordinate } from "@/lib/node-location"

interface LocationPinPickerProps {
  /** Current position, or null when the node is not on the map. */
  value: { lat: number; lng: number } | null
  onChange: (position: { lat: number; lng: number }) => void
  disabled?: boolean
}

/** A small world map: click or drag to put the pin where the node is. */
export function LocationPinPicker({
  value,
  onChange,
  disabled,
}: LocationPinPickerProps) {
  const boxRef = React.useRef<HTMLButtonElement>(null)
  const [dragging, setDragging] = React.useState(false)

  const maps = React.useMemo(() => {
    const map = new DottedMap({ height: 100, grid: "diagonal" })
    const svg = (color: string) =>
      `data:image/svg+xml;utf8,${encodeURIComponent(
        map.getSVG({
          radius: 0.22,
          color,
          shape: "circle",
          backgroundColor: "transparent",
        })
      )}`
    return { light: svg("#47556960"), dark: svg("#FFFFFF35") }
  }, [])

  const pick = (clientX: number, clientY: number) => {
    const rect = boxRef.current?.getBoundingClientRect()
    if (!rect || rect.width === 0) return
    const x = Math.max(
      0,
      Math.min(100, ((clientX - rect.left) / rect.width) * 100)
    )
    const y = Math.max(
      0,
      Math.min(100, ((clientY - rect.top) / rect.height) * 100)
    )
    const { lat, lng } = percentToLatLng(x, y)
    onChange({ lat: roundCoordinate(lat), lng: roundCoordinate(lng) })
  }

  const handlePointerDown = (e: React.PointerEvent<HTMLButtonElement>) => {
    if (disabled) return
    e.preventDefault()
    pick(e.clientX, e.clientY)
    setDragging(true)
    const move = (ev: PointerEvent) => pick(ev.clientX, ev.clientY)
    const up = () => {
      setDragging(false)
      window.removeEventListener("pointermove", move)
      window.removeEventListener("pointerup", up)
    }
    window.addEventListener("pointermove", move)
    window.addEventListener("pointerup", up)
  }

  const pin = value ? projectCoordinatesToPercent(value.lat, value.lng) : null

  return (
    <button
      ref={boxRef}
      type="button"
      disabled={disabled}
      onPointerDown={handlePointerDown}
      aria-label="Pick a position on the map. The fields below do the same with numbers."
      className={`relative block aspect-[198/100] w-full touch-none overflow-hidden rounded-md border border-border bg-muted/20 select-none ${
        disabled
          ? "cursor-not-allowed opacity-60"
          : dragging
            ? "cursor-grabbing"
            : "cursor-crosshair"
      }`}
    >
      <Image
        src={maps.light}
        alt=""
        width={1980}
        height={1000}
        unoptimized
        draggable={false}
        className="pointer-events-none h-full w-full dark:hidden"
      />
      <Image
        src={maps.dark}
        alt=""
        width={1980}
        height={1000}
        unoptimized
        draggable={false}
        className="pointer-events-none hidden h-full w-full dark:block"
      />
      {pin && (
        <span
          style={{ left: `${pin.percentX}%`, top: `${pin.percentY}%` }}
          className="pointer-events-none absolute size-3 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-background bg-primary"
        />
      )}
    </button>
  )
}
