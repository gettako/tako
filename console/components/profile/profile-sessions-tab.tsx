"use client"

import * as React from "react"
import {
  AlertTriangle,
  CheckCircle2,
  Globe,
  Laptop,
  Loader2,
  LogOut,
  Radio,
  ShieldAlert,
  Smartphone,
  Terminal,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  useSessions,
  useRevokeSession,
  useRevokeAllOtherSessions,
} from "@/hooks/use-auth"
import { formatSessionError } from "@/services/auth.service"
import { cn } from "@/lib/utils"
import type { UserSession } from "@/types/platform"

export function ProfileSessionsTab() {
  const {
    data: sessions = [],
    isPending: isSessionsPending,
    refetch: refetchSessions,
  } = useSessions()
  const revokeSessionMutation = useRevokeSession()
  const revokeAllOtherSessionsMutation = useRevokeAllOtherSessions()

  const [revokeAllModalOpen, setRevokeAllModalOpen] = React.useState(false)
  const [revokeTarget, setRevokeTarget] = React.useState<UserSession | null>(
    null
  )
  const [feedback, setFeedback] = React.useState<{
    tone: "error" | "success"
    message: string
  } | null>(null)

  const otherSessions = sessions.filter((s) => !s.isCurrent)
  const currentSession = sessions.find((s) => s.isCurrent) || sessions[0]

  const getDeviceIcon = (device: string, browser: string) => {
    if (
      device.toLowerCase().includes("iphone") ||
      device.toLowerCase().includes("mobile")
    ) {
      return <Smartphone className="size-4" />
    }
    if (
      browser.toLowerCase().includes("cli") ||
      device.toLowerCase().includes("terminal")
    ) {
      return <Terminal className="size-4" />
    }
    return <Laptop className="size-4" />
  }

  const handleRevokeConfirm = async () => {
    if (!revokeTarget || revokeSessionMutation.isPending) return
    setFeedback(null)
    try {
      await revokeSessionMutation.mutateAsync(revokeTarget.id)
      setFeedback({
        tone: "success",
        message: `Revoked session on ${revokeTarget.device}.`,
      })
    } catch (err) {
      setFeedback({
        tone: "error",
        message: formatSessionError(err),
      })
      void refetchSessions()
    } finally {
      setRevokeTarget(null)
    }
  }

  const handleRevokeAllConfirm = async () => {
    if (revokeAllOtherSessionsMutation.isPending) return
    setFeedback(null)
    try {
      await revokeAllOtherSessionsMutation.mutateAsync()
      setFeedback({
        tone: "success",
        message: "All other active sessions have been revoked.",
      })
    } catch (err) {
      setFeedback({
        tone: "error",
        message: formatSessionError(err),
      })
    } finally {
      setRevokeAllModalOpen(false)
    }
  }

  return (
    <div className="space-y-6">
      <div className="space-y-4 rounded-lg border border-border bg-card p-5 shadow-xs">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <Laptop className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Active Operator Sessions & Connected Devices
              </h2>
              <span className="font-mono text-xs text-muted-foreground">
                {sessions.length} Active
              </span>
            </div>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Review and terminate authenticated operator sessions across
              browsers, mobile devices, and CLI terminals.
            </p>
          </div>

          {otherSessions.length > 0 && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setRevokeAllModalOpen(true)}
              className="gap-1.5 text-xs text-destructive hover:bg-destructive/10"
            >
              <LogOut className="size-3" />
              <span>Revoke All Other Sessions</span>
            </Button>
          )}
        </div>

        {feedback && (
          <div
            role={feedback.tone === "error" ? "alert" : "status"}
            className={cn(
              "flex items-start gap-2 rounded-md border px-3 py-2.5 text-xs",
              feedback.tone === "error"
                ? "border-rose-500/40 bg-rose-500/10 text-rose-500"
                : "border-emerald-500/30 bg-emerald-500/10 text-emerald-500"
            )}
          >
            {feedback.tone === "error" ? (
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
            ) : (
              <CheckCircle2 className="mt-0.5 size-3.5 shrink-0" />
            )}
            <span>{feedback.message}</span>
          </div>
        )}

        {/* Current Active Session Card */}
        {currentSession && (
          <div className="space-y-2 rounded-lg border border-primary/30 bg-primary/5 p-4">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <div className="rounded-md border border-primary/30 bg-primary/10 p-2 text-primary">
                  {getDeviceIcon(currentSession.device, currentSession.browser)}
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-foreground">
                      {currentSession.device}
                    </span>
                    <span className="inline-flex items-center gap-1 rounded border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10px] font-medium text-emerald-500">
                      <span className="size-1.5 animate-pulse rounded-full bg-emerald-500" />
                      <span>Current Session</span>
                    </span>
                  </div>
                  <p className="mt-0.5 font-mono text-[11px] text-muted-foreground">
                    {currentSession.browser}
                  </p>
                </div>
              </div>

              <div className="text-right font-mono text-[11px] text-muted-foreground">
                <p className="flex items-center justify-end gap-1 font-medium text-foreground">
                  <Radio className="size-3 text-emerald-500" />
                  <span>{currentSession.lastActive}</span>
                </p>
                <p>
                  {currentSession.ipAddress} • {currentSession.location}
                </p>
              </div>
            </div>
          </div>
        )}

        {/* Other Active Sessions List */}
        <div className="space-y-2 pt-2">
          <span className="block text-xs font-semibold text-muted-foreground">
            Other Authenticated Devices ({otherSessions.length})
          </span>

          {otherSessions.length === 0 ? (
            <div className="rounded-md border border-dashed border-border p-4 text-center text-xs text-muted-foreground">
              No other active operator sessions found. You are only signed in on
              this workstation.
            </div>
          ) : (
            <div className="divide-y divide-border rounded-md border border-border">
              {otherSessions.map((session) => (
                <div
                  key={session.id}
                  className="flex items-center justify-between p-3.5 transition-colors hover:bg-muted/20"
                >
                  <div className="flex items-center gap-3">
                    <div className="rounded-md border border-border bg-muted/40 p-2 text-muted-foreground">
                      {getDeviceIcon(session.device, session.browser)}
                    </div>
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="text-xs font-medium text-foreground">
                          {session.device}
                        </span>
                        <span className="font-mono text-[11px] text-muted-foreground">
                          {session.browser}
                        </span>
                      </div>
                      <div className="mt-0.5 flex items-center gap-3 font-mono text-[11px] text-muted-foreground">
                        <span className="flex items-center gap-1">
                          <Globe className="size-3" />
                          <span>{session.location}</span>
                        </span>
                        <span>IP: {session.ipAddress}</span>
                        <span>Last active: {session.lastActive}</span>
                      </div>
                    </div>
                  </div>

                  <Button
                    type="button"
                    variant="ghost"
                    size="xs"
                    onClick={() => setRevokeTarget(session)}
                    className="gap-1 text-xs text-muted-foreground hover:text-destructive"
                  >
                    <LogOut className="size-3" />
                    <span>Revoke</span>
                  </Button>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* Revoke Individual Session Dialog */}
      <Dialog
        open={!!revokeTarget}
        onOpenChange={(open) => !open && setRevokeTarget(null)}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <LogOut className="size-4 shrink-0" />
              <span>Revoke Device Session</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Terminating this session will immediately log out the user from
              that device.
            </DialogDescription>
          </DialogHeader>

          <div className="py-2 text-xs text-muted-foreground">
            Are you sure you want to terminate the session on{" "}
            <strong className="text-foreground">{revokeTarget?.device}</strong>{" "}
            ({revokeTarget?.browser})?
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={revokeSessionMutation.isPending}
              onClick={() => setRevokeTarget(null)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={revokeSessionMutation.isPending}
              onClick={() => void handleRevokeConfirm()}
              className="gap-1.5"
            >
              {revokeSessionMutation.isPending && (
                <Loader2 className="size-3.5 animate-spin" />
              )}
              <span>Revoke Session</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Revoke All Other Sessions Dialog */}
      <Dialog open={revokeAllModalOpen} onOpenChange={setRevokeAllModalOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <ShieldAlert className="size-4 shrink-0" />
              <span>Revoke All Other Sessions?</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              This will immediately invalidate login tokens on all other
              browsers, mobile devices, and CLI instances.
            </DialogDescription>
          </DialogHeader>

          <div className="py-2 text-xs text-muted-foreground">
            You will remain authenticated on this workstation only. All{" "}
            {otherSessions.length} other devices will be disconnected
            immediately.
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={revokeAllOtherSessionsMutation.isPending}
              onClick={() => setRevokeAllModalOpen(false)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={revokeAllOtherSessionsMutation.isPending}
              onClick={() => void handleRevokeAllConfirm()}
              className="gap-1.5"
            >
              {revokeAllOtherSessionsMutation.isPending && (
                <Loader2 className="size-3.5 animate-spin" />
              )}
              <span>Revoke All Other Sessions</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
