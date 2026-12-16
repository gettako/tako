"use client"

import * as React from "react"
import { QrCode, Smartphone, Trash2 } from "lucide-react"

import { LoginAppDialog } from "@/components/settings/login-app-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"

/** Devices that completed pairing. Replace with `/api/v1/auth/devices` once it exists. */
const PAIRED_DEVICES = [
  {
    id: "dev-pixel",
    name: "Pixel 8",
    platform: "Android 15",
    lastSeen: "4 minutes ago",
  },
]

interface LoginAppPanelProps {
  /** Master node the app is pointed at. */
  masterUrl?: string
}

export function LoginAppPanel({ masterUrl }: LoginAppPanelProps) {
  const [dialogOpen, setDialogOpen] = React.useState(false)
  const [resolvedUrl, setResolvedUrl] = React.useState(masterUrl ?? "")

  // The console is served from the master node, so its own origin is the URL the
  // phone should talk to unless one was passed in.
  React.useEffect(() => {
    if (masterUrl) {
      setResolvedUrl(masterUrl)
      return
    }
    if (typeof window !== "undefined") {
      setResolvedUrl(window.location.origin)
    }
  }, [masterUrl])

  return (
    <div className="space-y-6">
      <SettingsSectionHeader
        icon={Smartphone}
        title="TAKO Mobile App"
        description="Pair the Android app with this control plane by scanning a one-time code."
        action={
          <Button type="button" onClick={() => setDialogOpen(true)}>
            <QrCode className="size-4" />
            Show pairing code
          </Button>
        }
      />

      <div className="rounded-lg border border-border bg-card p-4">
        <h3 className="text-sm font-semibold">How pairing works</h3>
        <ol className="mt-3 space-y-2 text-xs leading-relaxed text-muted-foreground">
          <li>
            1. The code is valid for five minutes and can be used once. It
            carries this master URL, so the app never has to be configured by
            hand.
          </li>
          <li>
            2. Scanning signs the app in as you, with the same role and
            permissions.
          </li>
          <li>3. Revoke a device here to end its session immediately.</li>
        </ol>
        <div className="mt-4 flex items-center gap-2 border-t border-border pt-3">
          <span className="font-mono text-[10px] tracking-wider text-muted-foreground uppercase">
            Master
          </span>
          <span className="truncate font-mono text-xs">
            {resolvedUrl || "—"}
          </span>
        </div>
      </div>

      <div className="rounded-lg border border-border bg-card">
        <div className="border-b border-border px-4 py-3">
          <h3 className="text-sm font-semibold">Paired devices</h3>
        </div>
        {PAIRED_DEVICES.length === 0 ? (
          <p className="px-4 py-6 text-center text-xs text-muted-foreground">
            No phones paired yet.
          </p>
        ) : (
          <ul>
            {PAIRED_DEVICES.map((device) => (
              <li
                key={device.id}
                className="flex items-center gap-3 border-b border-border px-4 py-3 last:border-b-0"
              >
                <Smartphone className="size-4 shrink-0 text-muted-foreground" />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{device.name}</p>
                  <p className="truncate font-mono text-[11px] text-muted-foreground">
                    {device.platform} · last seen {device.lastSeen}
                  </p>
                </div>
                <Button type="button" variant="ghost" size="sm">
                  <Trash2 className="size-3.5" />
                  Revoke
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      <LoginAppDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        masterUrl={resolvedUrl}
      />
    </div>
  )
}
