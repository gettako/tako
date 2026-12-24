"use client"

import * as React from "react"
import {
  BroadcastIcon,
  CheckCircleIcon,
  CircleNotchIcon,
  DeviceMobileIcon,
  GlobeIcon,
  LaptopIcon,
  ShieldWarningIcon,
  SignOutIcon,
  TerminalIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { LoadError } from "@/components/ui/load-error"
import {
  useSessions,
  useRevokeSession,
  useRevokeAllOtherSessions,
} from "@/hooks/use-auth"
import { formatSessionError } from "@/services/auth.service"
import { cn } from "@/lib/utils"
import type { UserSession } from "@/types/platform"

export function ProfileSessionsTab() {
  const sessionsQuery = useSessions()
  const {
    data: sessions = [],
    isPending: isSessionsPending,
    refetch: refetchSessions,
  } = sessionsQuery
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
      return <DeviceMobileIcon className="size-4" />
    }
    if (
      browser.toLowerCase().includes("cli") ||
      device.toLowerCase().includes("terminal")
    ) {
      return <TerminalIcon className="size-4" />
    }
    return <LaptopIcon className="size-4" />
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
      <div className="tk-enter space-y-4 border border-border bg-card p-5">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <LaptopIcon className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Active sessions
              </h2>
              {sessionsQuery.data && (
                <span className="font-mono text-xs text-muted-foreground">
                  {sessions.length} Active
                </span>
              )}
            </div>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Where you are signed in. End any session you do not recognize.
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
              <SignOutIcon className="size-3" />
              <span>Revoke All Other Sessions</span>
            </Button>
          )}
        </div>

        <LoadError what="sessions" query={sessionsQuery} />

        {feedback && (
          <div
            role={feedback.tone === "error" ? "alert" : "status"}
            className={cn(
              "flex items-start gap-2 border px-3 py-2.5 text-xs",
              feedback.tone === "error"
                ? "border-rose-500/40 bg-rose-500/10 text-rose-500"
                : "border-emerald-500/30 bg-emerald-500/10 text-emerald-500"
            )}
          >
            {feedback.tone === "error" ? (
              <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
            ) : (
              <CheckCircleIcon className="mt-0.5 size-3.5 shrink-0" />
            )}
            <span>{feedback.message}</span>
          </div>
        )}

        {/* Current Active Session Card */}
        {currentSession && (
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <div className="text-primary">
                  {getDeviceIcon(currentSession.device, currentSession.browser)}
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-foreground">
                      {currentSession.device}
                    </span>
                    <span className="inline-flex items-center gap-1 border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-xs font-medium text-emerald-500">
                      <span className="size-1.5 animate-pulse bg-emerald-500" />
                      <span>Current Session</span>
                    </span>
                  </div>
                  <p className="mt-0.5 font-mono text-xs text-muted-foreground">
                    {currentSession.browser}
                  </p>
                </div>
              </div>

              <div className="text-right font-mono text-xs text-muted-foreground">
                <p className="flex items-center justify-end gap-1 font-medium text-foreground">
                  <BroadcastIcon className="size-3 text-emerald-500" />
                  <span>{currentSession.lastActive}</span>
                </p>
                <p>
                  {currentSession.ipAddress}
                  {currentSession.location !== currentSession.ipAddress &&
                    ` • ${currentSession.location}`}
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

          {!sessionsQuery.data ? null : otherSessions.length === 0 ? (
            <div className="p-4 text-center text-xs text-muted-foreground">
              You are not signed in anywhere else.
            </div>
          ) : (
            <div className="divide-y divide-border border border-border">
              {otherSessions.map((session) => (
                <div
                  key={session.id}
                  className="flex items-center justify-between p-3.5 transition-colors hover:bg-muted/20"
                >
                  <div className="flex items-center gap-3">
                    <div className="text-muted-foreground">
                      {getDeviceIcon(session.device, session.browser)}
                    </div>
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="text-xs font-medium text-foreground">
                          {session.device}
                        </span>
                        <span className="font-mono text-xs text-muted-foreground">
                          {session.browser}
                        </span>
                      </div>
                      <div className="mt-0.5 flex items-center gap-3 font-mono text-xs text-muted-foreground">
                        <span className="flex items-center gap-1">
                          <GlobeIcon className="size-3" />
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
                    <SignOutIcon className="size-3" />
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
              <SignOutIcon className="size-4 shrink-0" />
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
                <CircleNotchIcon className="size-3.5 animate-spin" />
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
              <ShieldWarningIcon className="size-4 shrink-0" />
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
                <CircleNotchIcon className="size-3.5 animate-spin" />
              )}
              <span>Revoke All Other Sessions</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
