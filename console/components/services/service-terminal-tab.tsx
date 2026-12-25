"use client"

import "@xterm/xterm/css/xterm.css"

import * as React from "react"
import {
  ArrowsClockwiseIcon,
  ArrowsInIcon,
  ArrowsOutIcon,
  CheckIcon,
  CopyIcon,
  TerminalIcon,
} from "@phosphor-icons/react"
import { useTheme } from "next-themes"
import type { Terminal } from "@xterm/xterm"

import { Button } from "@/components/ui/button"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { DEFAULT_PORTS } from "@/lib/api"
import { copyToClipboard } from "@/lib/clipboard"
import { getServiceContainers } from "@/lib/container"
import { failureMessage } from "@/lib/failure"
import { cn } from "@/lib/utils"
import { getTerminalTicket } from "@/services/services.service"
import type { ProjectService } from "@/types/platform"

type Session =
  | { state: "connecting" | "connected" }
  | { state: "closed"; message: string; failed: boolean }

/** Control messages from the server. Output itself comes in binary frames. */
type ServerMessage =
  | { type: "ready" }
  | { type: "exit"; code: number }
  | { type: "error"; message: string }

function terminalUrl(serviceId: string, params: Record<string, string>) {
  let protocol = window.location.protocol === "https:" ? "wss:" : "ws:"
  let host = window.location.host

  const customServer =
    process.env.NEXT_PUBLIC_TAKO_SERVER_URL ||
    localStorage.getItem("tako_server_url") ||
    ""

  if (customServer && customServer.trim()) {
    try {
      const parsed = new URL(customServer)
      host = parsed.host
      if (parsed.protocol === "https:") {
        protocol = "wss:"
      } else if (parsed.protocol === "http:") {
        protocol = "ws:"
      }
    } catch {
      // retain default host and protocol
    }
  } else if (
    window.location.port === "3000" ||
    window.location.port === "3001" ||
    window.location.hostname === "localhost" ||
    window.location.hostname === "127.0.0.1" ||
    window.location.hostname.startsWith("192.168.") ||
    window.location.hostname.startsWith("10.") ||
    /^172\.(1[6-9]|2[0-9]|3[0-1])\./.test(window.location.hostname)
  ) {
    host = `${window.location.hostname}:${DEFAULT_PORTS.HTTP}`
  }
  return `${protocol}//${host}/api/v1/services/${encodeURIComponent(serviceId)}/terminal?${new URLSearchParams(params)}`
}

function terminalColors(host: HTMLElement) {
  const style = getComputedStyle(host)
  return {
    background: style.backgroundColor,
    foreground: style.color,
    cursor: style.color,
    cursorAccent: style.backgroundColor,
    selectionBackground: "#d9775766",
  }
}

export function ServiceTerminalTab({ service }: { service: ProjectService }) {
  const [isFullscreen, setIsFullscreen] = React.useState(false)
  const [copied, setCopied] = React.useState(false)
  const [preferredContainer, setPreferredContainer] = React.useState("")
  const [session, setSession] = React.useState<Session>({ state: "connecting" })
  const [attempt, setAttempt] = React.useState(0)
  const hostRef = React.useRef<HTMLDivElement>(null)
  const termRef = React.useRef<Terminal | null>(null)
  const { resolvedTheme } = useTheme()

  const containers = getServiceContainers(service)
  const container = (
    containers.find((c) => c.name === preferredContainer) ??
    containers.find((c) => c.isMain) ??
    containers[0]
  ).name
  const containerOptions: SelectOption[] = containers.map((c) => ({
    value: c.name,
    label: `${c.name}${c.isMain ? " (main)" : ""}`,
  }))

  React.useEffect(() => {
    const host = hostRef.current
    if (!host) return
    let disposed = false
    let cleanup = () => {}

    const start = async () => {
      // xterm needs a window, so it cannot be part of the server render.
      const [{ Terminal }, { FitAddon }, ticket] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
        getTerminalTicket(service.id),
      ])
      if (disposed) return

      const term = new Terminal({
        cursorBlink: true,
        fontFamily: getComputedStyle(host).fontFamily,
        fontSize: 13,
        minimumContrastRatio: 4.5,
        scrollback: 5000,
        theme: terminalColors(host),
      })
      const fit = new FitAddon()
      term.loadAddon(fit)
      term.open(host)
      fit.fit()
      termRef.current = term

      const ws = new WebSocket(
        terminalUrl(service.id, {
          ticket,
          container,
          cols: String(term.cols),
          rows: String(term.rows),
        })
      )
      ws.binaryType = "arraybuffer"
      let ended = false
      const end = (message: string, failed: boolean) => {
        if (disposed || ended) return
        ended = true
        term.options.disableStdin = true
        term.options.cursorBlink = false
        setSession({ state: "closed", message, failed })
      }
      const send = (data: Uint8Array<ArrayBuffer> | string) => {
        if (ws.readyState === WebSocket.OPEN) ws.send(data)
      }

      ws.onmessage = (event: MessageEvent<ArrayBuffer | string>) => {
        if (typeof event.data !== "string") {
          const bytes = new Uint8Array(event.data)
          // The node sends more only once this is drawn, so a flood of output stays interruptible.
          term.write(bytes, () =>
            send(JSON.stringify({ type: "ack", bytes: bytes.length }))
          )
          return
        }
        const message = JSON.parse(event.data) as ServerMessage
        if (message.type === "ready") {
          setSession({ state: "connected" })
          term.focus()
        } else if (message.type === "exit") {
          end(`The shell ended with exit code ${message.code}.`, false)
        } else {
          end(message.message, true)
        }
      }
      ws.onclose = () => end("The connection to the server was lost.", true)

      const encoder = new TextEncoder()
      term.onData((data) => send(encoder.encode(data)))
      // Mouse reports may hold bytes that are not valid UTF-8.
      term.onBinary((data) =>
        send(Uint8Array.from(data, (char) => char.charCodeAt(0)))
      )
      term.onResize(({ cols, rows }) =>
        send(JSON.stringify({ type: "resize", cols, rows }))
      )
      const observer = new ResizeObserver(() => fit.fit())
      observer.observe(host)

      cleanup = () => {
        observer.disconnect()
        ws.close()
        term.dispose()
        termRef.current = null
      }
    }
    start().catch((err) => {
      if (!disposed)
        setSession({
          state: "closed",
          message: failureMessage("open the terminal", err),
          failed: true,
        })
    })

    return () => {
      disposed = true
      cleanup()
    }
  }, [service.id, container, attempt])

  React.useEffect(() => {
    // The theme class lands on the page after this effect.
    const frame = requestAnimationFrame(() => {
      if (termRef.current && hostRef.current)
        termRef.current.options.theme = terminalColors(hostRef.current)
    })
    return () => cancelAnimationFrame(frame)
  }, [resolvedTheme])

  const reconnect = () => {
    setSession({ state: "connecting" })
    setAttempt((n) => n + 1)
  }

  const copyOutput = async () => {
    const term = termRef.current
    if (!term) return
    let text = term.getSelection()
    if (!text) {
      term.selectAll()
      text = term.getSelection().trimEnd()
      term.clearSelection()
    }
    if (await copyToClipboard(text)) {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }

  const fullscreenLabel = isFullscreen ? "Exit full screen" : "Full screen"
  const copyLabel = copied ? "Copied" : "Copy selection or all output"

  return (
    <div
      className={cn(
        "flex flex-col border border-border bg-card",
        isFullscreen ? "fixed inset-0 z-50 border-none" : "h-[540px]"
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-3 py-2">
        <div className="flex items-center gap-2 text-xs">
          <TerminalIcon className="size-4 text-primary" />
          <span className="font-semibold text-foreground">Terminal</span>
          <span
            className={cn(
              "size-1.5",
              session.state === "connecting" && "bg-amber-500",
              session.state === "connected" && "bg-emerald-500",
              session.state === "closed" && "bg-muted-foreground"
            )}
          />
          <output className="text-muted-foreground">
            {session.state === "connecting"
              ? "Connecting"
              : session.state === "connected"
                ? "Connected"
                : "Disconnected"}
          </output>
        </div>

        <div className="flex items-center gap-2">
          <div className="w-40 sm:w-56">
            <SearchableSelect
              size="sm"
              value={container}
              onChange={(name) => {
                if (name === container) return
                setSession({ state: "connecting" })
                setPreferredContainer(name)
              }}
              options={containerOptions}
              aria-label="Container"
            />
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            onClick={copyOutput}
            className="size-7 text-muted-foreground hover:text-foreground"
            title={copyLabel}
            aria-label={copyLabel}
          >
            {copied ? (
              <CheckIcon className="size-3 text-emerald-500" />
            ) : (
              <CopyIcon className="size-3" />
            )}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            onClick={reconnect}
            className="size-7 text-muted-foreground hover:text-foreground"
            title="Start a new session"
            aria-label="Start a new session"
          >
            <ArrowsClockwiseIcon className="size-3" />
          </Button>
          <Button
            type="button"
            variant="outline"
            size="icon-xs"
            onClick={() => setIsFullscreen((prev) => !prev)}
            className="size-7"
            title={fullscreenLabel}
            aria-label={fullscreenLabel}
          >
            {isFullscreen ? (
              <ArrowsInIcon className="size-3" />
            ) : (
              <ArrowsOutIcon className="size-3" />
            )}
          </Button>
        </div>
      </div>

      {session.state === "closed" && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 border-b border-border px-3 py-2 text-xs"
        >
          <span
            className={
              session.failed ? "text-destructive" : "text-muted-foreground"
            }
          >
            {session.message}
          </span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="text-xs"
            onClick={reconnect}
          >
            Reconnect
          </Button>
        </div>
      )}

      <div className="min-h-0 flex-1 bg-background p-3">
        <div
          ref={hostRef}
          className="h-full overflow-hidden bg-background font-mono text-foreground"
        />
      </div>
    </div>
  )
}
