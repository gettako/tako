import * as React from "react"

/**
 * Keeps the active tab visible inside a horizontally scrolling tab bar, and
 * fades the edges behind which there is more.
 * The active tab is the button carrying `font-semibold`.
 */
export function useScrollActiveTab<T extends HTMLElement>(activeKey: unknown) {
  const ref = React.useRef<T>(null)
  React.useEffect(() => {
    const bar = ref.current
    const tab = bar?.querySelector<HTMLElement>("button.font-semibold")
    if (!bar || !tab) return
    // Only the bar: scrollIntoView would also move a page whose tabs are below the fold.
    const offset =
      tab.getBoundingClientRect().left - bar.getBoundingClientRect().left
    bar.scrollBy({
      left: offset - (bar.clientWidth - tab.clientWidth) / 2,
      behavior: "smooth",
    })
  }, [activeKey])
  React.useEffect(() => {
    const el = ref.current
    if (!el) return
    const fade = () => {
      const rest = el.scrollWidth - el.clientWidth - el.scrollLeft
      const left = el.scrollLeft > 1 ? "transparent, black 2rem" : "black"
      const right = rest > 1 ? "black calc(100% - 2rem), transparent" : "black"
      el.style.maskImage =
        el.scrollLeft > 1 || rest > 1
          ? `linear-gradient(to right, ${left}, ${right})`
          : ""
    }
    fade()
    el.addEventListener("scroll", fade, { passive: true })
    const observer = new ResizeObserver(fade)
    observer.observe(el)
    return () => {
      el.removeEventListener("scroll", fade)
      observer.disconnect()
    }
  }, [])
  return ref
}
