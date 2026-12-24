"use client"

import * as React from "react"

import { Tooltip, TooltipContent } from "@/components/ui/tooltip"

const DELAY = 300

/**
 * Shows every `title` attribute as a tooltip of the console. The attribute is taken off while the
 * pointer is on the element, so that the browser does not draw its own, and is put back after.
 */
export function TitleTooltip() {
  const [tip, setTip] = React.useState<{ anchor: Element; text: string }>()

  React.useEffect(() => {
    let current: Element | undefined
    let text = ""
    let named = false
    let timer: ReturnType<typeof setTimeout> | undefined

    const take = () => {
      const title = current?.getAttribute("title")
      if (!current || !title) return
      text = title
      // An icon button may have its name from the title alone.
      if (!current.hasAttribute("aria-label") && !current.textContent?.trim()) {
        named = true
      }
      if (named) current.setAttribute("aria-label", title)
      current.removeAttribute("title")
    }
    // The title can change under the pointer, as "Copy" does to "Copied".
    const observer = new MutationObserver(() => {
      if (!current?.hasAttribute("title")) return
      take()
      const anchor = current
      setTip((shown) => shown && { anchor, text })
    })

    const leave = () => {
      clearTimeout(timer)
      observer.disconnect()
      if (current) {
        if (named) current.removeAttribute("aria-label")
        if (!current.hasAttribute("title")) current.setAttribute("title", text)
      }
      current = undefined
      named = false
      setTip(undefined)
    }

    const over = (event: PointerEvent) => {
      if (event.pointerType === "touch") return
      const target = event.target as Element
      if (current?.contains(target) && !target.closest("[title]")) return
      const next = target.closest("[title]")
      leave()
      // The browser shows the title of a field in its own validation message.
      if (!next?.getAttribute("title") || next.matches("input, iframe")) return
      current = next
      take()
      observer.observe(next, { attributeFilter: ["title"] })
      timer = setTimeout(() => setTip({ anchor: next, text }), DELAY)
    }
    const focus = (event: FocusEvent) => {
      const target = event.target as Element
      const title = target.getAttribute("title")
      if (!title || !target.matches(":focus-visible") || current) return
      setTip({ anchor: target, text: title })
    }
    const key = (event: KeyboardEvent) => {
      if (event.key === "Escape") setTip(undefined)
    }
    const blur = () => {
      if (!current) setTip(undefined)
    }

    document.addEventListener("pointerover", over)
    document.addEventListener("pointerdown", leave)
    document.documentElement.addEventListener("pointerleave", leave)
    document.addEventListener("scroll", leave, true)
    document.addEventListener("focusin", focus)
    document.addEventListener("focusout", blur)
    document.addEventListener("keydown", key)
    return () => {
      leave()
      document.removeEventListener("pointerover", over)
      document.removeEventListener("pointerdown", leave)
      document.documentElement.removeEventListener("pointerleave", leave)
      document.removeEventListener("scroll", leave, true)
      document.removeEventListener("focusin", focus)
      document.removeEventListener("focusout", blur)
      document.removeEventListener("keydown", key)
    }
  }, [])

  return (
    <Tooltip open={Boolean(tip)}>
      {tip && (
        <TooltipContent
          anchor={tip.anchor}
          className="pointer-events-none break-words"
        >
          {tip.text}
        </TooltipContent>
      )}
    </Tooltip>
  )
}
