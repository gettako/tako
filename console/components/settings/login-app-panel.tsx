"use client"

import * as React from "react"
import { QrCode, ShieldCheck, Smartphone, Trash2 } from "lucide-react"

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

const PAIRING_STEPS = [
  "The code is valid for five minutes and can be used once. It carries this master URL, so the app never has to be configured by hand.",
  "Scanning signs the app in as you, with the same role and permissions.",
  "Revoke a device here to end its session immediately.",
]

interface LoginAppPanelProps {
  /** Master node the app is pointed at. */
  masterUrl?: string
}

export function LoginAppPanel({ masterUrl }: LoginAppPanelProps) {
  const [dialogOpen, setDialogOpen] = React.useState(false)

  // The console is served from the master node, so its own origin is the URL the phone
  // should talk to unless one was passed in. Read after hydration, since the server has
  // no location to render.
  const origin = React.useSyncExternalStore(
    () => () => {},
    () => window.location.origin,
    () => ""
  )
  const resolvedUrl = masterUrl ?? origin

  return (
    <div className="space-y-6">
      {/* 1. Pairing */}
      <div className="space-y-5 rounded-lg border border-border bg-card p-5 shadow-xs sm:p-6">
        <SettingsSectionHeader
          icon={Smartphone}
          title="TAKO Mobile App"
          description="Pair the Android operator app with this control plane by scanning a one-time code."
          action={
            <Button type="button" size="sm" onClick={() => setDialogOpen(true)}>
              <QrCode className="size-3.5" />
              <span>Show pairing code</span>
            </Button>
          }
        />

        <div className="space-y-4 rounded-lg border border-border bg-muted/10 p-4">
          <ol className="space-y-2 text-xs leading-relaxed text-muted-foreground">
            {PAIRING_STEPS.map((step, index) => (
              <li key={step} className="flex gap-2.5">
                <span className="font-mono text-[11px] text-foreground">
                  {index + 1}.
                </span>
                <span>{step}</span>
              </li>
            ))}
          </ol>

          <div className="flex items-center gap-2 border-t border-border pt-3">
            <span className="font-mono text-[10px] tracking-wider text-muted-foreground uppercase">
              Master
            </span>
            <span className="truncate font-mono text-xs text-foreground">
              {resolvedUrl || "—"}
            </span>
          </div>
        </div>
      </div>

      {/* 2. Paired devices */}
      <div className="space-y-5 rounded-lg border border-border bg-card p-5 shadow-xs sm:p-6">
        <SettingsSectionHeader
          icon={ShieldCheck}
          title="Paired Devices"
          description="Phones holding a session issued by a pairing code on this master node."
          badge={
            PAIRED_DEVICES.length > 0 ? (
              <span className="rounded border border-border/50 bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                {PAIRED_DEVICES.length}
              </span>
            ) : undefined
          }
        />

        {PAIRED_DEVICES.length === 0 ? (
          <div className="space-y-3 rounded-lg border border-dashed border-border px-4 py-12 text-center">
            <Smartphone className="mx-auto size-10 text-muted-foreground/60" />
            <div className="space-y-1">
              <p className="text-sm font-medium text-foreground">
                No phones paired yet
              </p>
              <p className="mx-auto max-w-sm text-xs text-muted-foreground">
                Show a pairing code and scan it with the TAKO app to manage this
                cluster from your phone.
              </p>
            </div>
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {PAIRED_DEVICES.map((device) => (
              <div
                key={device.id}
                className="flex items-center gap-3 rounded-lg border border-border bg-muted/10 p-4 transition-colors hover:border-border/80"
              >
                <Smartphone className="size-4 shrink-0 text-primary" />
                <div className="min-w-0 flex-1 space-y-1">
                  <p className="truncate text-xs font-semibold text-foreground">
                    {device.name}
                  </p>
                  <p className="truncate font-mono text-[11px] text-muted-foreground">
                    {device.platform} · last seen {device.lastSeen}
                  </p>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-7 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                  title="Revoke device"
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </div>
            ))}
          </div>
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
