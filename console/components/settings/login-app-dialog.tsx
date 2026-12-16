"use client"

import * as React from "react"
import { Check, Copy, RefreshCw } from "lucide-react"
import QRCode from "qrcode"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { copyToClipboard } from "@/lib/clipboard"
import {
  createPairingCode,
  formatCountdown,
  PAIRING_TTL_SECONDS,
  type PairingCode,
} from "@/lib/pairing"
import { cn } from "@/lib/utils"

interface LoginAppDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Master node the app will be pointed at. */
  masterUrl: string
}

const STEPS = [
  "Install TAKO for Android on your phone.",
  "Open the app and tap Scan QR from console on the sign-in screen.",
  "Hold the frame over this code until all four corners turn green.",
]

export function LoginAppDialog({
  open,
  onOpenChange,
  masterUrl,
}: LoginAppDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-[560px]">
        <DialogHeader>
          <DialogTitle>Sign in on your phone</DialogTitle>
          <DialogDescription>
            Pairs the TAKO app with this master node. No password typing on a
            phone keyboard.
          </DialogDescription>
        </DialogHeader>

        {/* Mounted only while open, so every opening issues a fresh code. */}
        {open ? <PairingPanel masterUrl={masterUrl} /> : null}
      </DialogContent>
    </Dialog>
  )
}

function PairingPanel({ masterUrl }: { masterUrl: string }) {
  const [pairing, setPairing] = React.useState<PairingCode>(() =>
    createPairingCode(masterUrl)
  )
  const [qrDataUrl, setQrDataUrl] = React.useState<string | null>(null)
  const [secondsLeft, setSecondsLeft] = React.useState(PAIRING_TTL_SECONDS)
  const [copied, setCopied] = React.useState(false)

  React.useEffect(() => {
    let active = true

    QRCode.toDataURL(pairing.uri, {
      margin: 1,
      width: 432,
      color: { dark: "#0b0c14", light: "#ffffff" },
    })
      .then((url) => {
        if (active) setQrDataUrl(url)
      })
      .catch((error) => {
        console.error("Could not render the pairing QR code:", error)
      })

    return () => {
      active = false
    }
  }, [pairing])

  React.useEffect(() => {
    const timer = window.setInterval(() => {
      setSecondsLeft(
        Math.max(
          0,
          Math.round((pairing.expiresAt.getTime() - Date.now()) / 1000)
        )
      )
    }, 1000)

    return () => window.clearInterval(timer)
  }, [pairing])

  const expired = secondsLeft <= 0

  function issueCode() {
    setPairing(createPairingCode(masterUrl))
    setQrDataUrl(null)
    setSecondsLeft(PAIRING_TTL_SECONDS)
  }

  async function handleCopy() {
    if (await copyToClipboard(pairing.code)) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    }
  }

  return (
    <>
      <div className="flex flex-col gap-6 sm:flex-row">
        <div className="flex shrink-0 flex-col items-center gap-2.5">
          <div className="flex size-[216px] items-center justify-center bg-white p-2">
            {qrDataUrl ? (
              // eslint-disable-next-line @next/next/no-img-element
              <img
                src={qrDataUrl}
                alt="Pairing QR code"
                width={200}
                height={200}
                className={cn("size-[200px]", expired && "opacity-20")}
              />
            ) : (
              <div className="size-[200px] animate-pulse bg-muted" />
            )}
          </div>
          <div className="flex items-center gap-2">
            <span
              className={cn(
                "size-1.5",
                expired ? "bg-destructive" : "bg-[#f59e0b]"
              )}
              aria-hidden
            />
            <span className="font-mono text-[11px] text-muted-foreground">
              {expired
                ? "CODE EXPIRED"
                : `EXPIRES IN ${formatCountdown(secondsLeft)}`}
            </span>
          </div>
        </div>

        <div className="flex min-w-0 flex-1 flex-col gap-4">
          <ol className="flex flex-col gap-3">
            {STEPS.map((step, index) => (
              <li key={step} className="flex items-start gap-2.5">
                <span className="mt-px flex size-5 shrink-0 items-center justify-center border border-border bg-muted font-mono text-[11px] text-muted-foreground">
                  {index + 1}
                </span>
                <span className="text-[13px] leading-snug">{step}</span>
              </li>
            ))}
          </ol>

          <div className="flex flex-col gap-2.5 border-t border-border pt-3.5">
            <span className="font-mono text-[10px] font-medium tracking-wider text-muted-foreground uppercase">
              Can&apos;t scan?
            </span>
            <p className="text-xs leading-relaxed text-muted-foreground">
              Type the master URL in the app, then enter this pairing code.
            </p>
            <div className="flex gap-2">
              <span className="flex h-9 min-w-0 flex-1 items-center bg-card px-3 font-mono text-[15px] tracking-[0.12em] ring-1 ring-border ring-inset">
                {pairing.code}
              </span>
              <Button
                type="button"
                variant="outline"
                size="icon"
                className="size-9"
                onClick={handleCopy}
                aria-label="Copy pairing code"
              >
                {copied ? (
                  <Check className="size-3.5" />
                ) : (
                  <Copy className="size-3.5" />
                )}
              </Button>
            </div>
            <div className="flex items-center gap-2">
              <span className="font-mono text-[11px] text-muted-foreground">
                MASTER
              </span>
              <span className="truncate font-mono text-[11px] text-muted-foreground">
                {masterUrl}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div className="flex flex-col gap-3 border-t border-border pt-3.5 sm:flex-row sm:items-center sm:justify-between">
        <p className="text-xs leading-relaxed text-muted-foreground">
          Anyone who scans this code signs in as you. Don&apos;t share a
          screenshot of it.
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="shrink-0"
          onClick={issueCode}
        >
          <RefreshCw className="size-3.5" />
          New code
        </Button>
      </div>
    </>
  )
}
