import * as React from "react"

/**
 * Keeps the active tab visible inside a horizontally scrolling tab bar.
 * The active tab is the button carrying `font-semibold`.
 */
export function useScrollActiveTab<T extends HTMLElement>(activeKey: unknown) {
  const ref = React.useRef<T>(null)
  React.useEffect(() => {
    ref.current
      ?.querySelector<HTMLElement>("button.font-semibold")
      ?.scrollIntoView({
        inline: "center",
        block: "nearest",
        behavior: "smooth",
      })
  }, [activeKey])
  return ref
}
