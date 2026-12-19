"use client"

import * as React from "react"
import { ArrowLeft, Loader2Icon, RefreshCw } from "lucide-react"
import QRCode from "qrcode"

import { Button } from "@/components/ui/button"
import {
  CONSOLE_LOGIN_TTL_SECONDS,
  createConsoleLoginChallenge,
  formatCountdown,
  type ConsoleLoginChallenge,
} from "@/lib/pairing"
import { cn } from "@/lib/utils"

interface LoginQrPanelProps {
  /** Returns to the email and password form. */
  onBack: () => void
}

/**
 * Signs in to the console from a phone that is already paired: the browser shows a
 * challenge, the TAKO app scans it and approves.
 */
export function LoginQrPanel({ onBack }: LoginQrPanelProps) {
  // The panel only mounts after the operator asks for it, so the first challenge is
  // created during that render rather than from an effect.
  const [challenge, setChallenge] = React.useState<ConsoleLoginChallenge>(() =>
    createConsoleLoginChallenge(
      typeof window === "undefined" ? "" : window.location.origin
    )
  )
  const [qrDataUrl, setQrDataUrl] = React.useState<string | null>(null)
  const [secondsLeft, setSecondsLeft] = React.useState(
    CONSOLE_LOGIN_TTL_SECONDS
  )

  function issueChallenge() {
    const origin = typeof window === "undefined" ? "" : window.location.origin
    setChallenge(createConsoleLoginChallenge(origin))
    setQrDataUrl(null)
    setSecondsLeft(CONSOLE_LOGIN_TTL_SECONDS)
  }

  React.useEffect(() => {
    let active = true

    QRCode.toDataURL(challenge.uri, {
      margin: 1,
      width: 416,
      color: { dark: "#0b0c14", light: "#ffffff" },
    })
      .then((url) => {
        if (active) setQrDataUrl(url)
      })
      .catch((error) => {
        console.error("Could not render the login QR code:", error)
      })

    return () => {
      active = false
    }
  }, [challenge])

  React.useEffect(() => {
    const timer = window.setInterval(() => {
      setSecondsLeft(
        Math.max(
          0,
          Math.round((challenge.expiresAt.getTime() - Date.now()) / 1000)
        )
      )
    }, 1000)

    return () => window.clearInterval(timer)
  }, [challenge])

  const expired = secondsLeft <= 0

  return (
    <div className="flex flex-col gap-6">
      <div className="space-y-1.5 text-center">
        <h1 className="text-xl font-semibold tracking-tight">
          Sign in with the TAKO app
        </h1>
        <p className="text-sm text-muted-foreground">
          Open the app on a paired phone and scan this code.
        </p>
      </div>

      <div className="flex flex-col items-center gap-3">
        <div className="flex size-[224px] items-center justify-center rounded-lg border border-border bg-white p-3">
          {qrDataUrl ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              src={qrDataUrl}
              alt="Console sign-in QR code"
              width={200}
              height={200}
              className={cn("size-[200px]", expired && "opacity-20")}
            />
          ) : (
            <div className="size-[200px] animate-pulse rounded bg-muted" />
          )}
        </div>

        {expired ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={issueChallenge}
          >
            <RefreshCw className="size-3.5" />
            New code
          </Button>
        ) : (
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Loader2Icon className="size-3.5 animate-spin" />
            <span>Waiting for approval · {formatCountdown(secondsLeft)}</span>
          </div>
        )}
      </div>

      <div className="rounded-md border border-border bg-card px-4 py-3">
        <p className="text-xs leading-relaxed text-muted-foreground">
          Only a phone already paired with this master node can approve a
          sign-in. Pair one first under Settings, then Login app.
        </p>
      </div>

      <Button type="button" variant="ghost" onClick={onBack} className="w-full">
        <ArrowLeft className="size-4" />
        Back to email and password
      </Button>
    </div>
  )
}
