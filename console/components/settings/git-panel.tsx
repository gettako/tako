"use client"

import * as React from "react"
import {
  CheckCircle2,
  ExternalLink,
  FolderGit2,
  Plus,
  RefreshCw,
  ShieldAlert,
  Trash2,
} from "lucide-react"

import {
  GitConnectModal,
  GitHubIcon,
} from "@/components/settings/git-connect-modal"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { SyncedReposTable } from "@/components/settings/synced-repos-table"
import { Button, buttonVariants } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { usePlatformData } from "@/context/platform-data-context"
import { STORAGE_KEYS } from "@/lib/api"
import { cn } from "@/lib/utils"
import { type GitProviderConfig } from "@/types/platform"

const messageOf = (err: unknown, fallback: string) =>
  err instanceof Error && err.message ? err.message : fallback

function dropUrlParams(...names: string[]) {
  const url = new URL(window.location.href)
  for (const name of names) url.searchParams.delete(name)
  window.history.replaceState({}, "", url.toString())
}

export function GitPanel() {
  const {
    gitProviders,
    syncedRepos,
    syncGitRepos,
    disconnectGitProvider,
    completeGitHubAppSetup,
  } = usePlatformData()

  const [connectModalOpen, setConnectModalOpen] = React.useState(false)
  const [isSyncing, setIsSyncing] = React.useState(false)
  const [syncedSuccess, setSyncedSuccess] = React.useState(false)
  const [syncError, setSyncError] = React.useState<string | null>(null)

  // Notification banners
  const [setupSuccessMessage, setSetupSuccessMessage] = React.useState<
    string | null
  >(null)
  const [setupErrorMessage, setSetupErrorMessage] = React.useState<
    string | null
  >(null)
  const [isProcessingCode, setIsProcessingCode] = React.useState(false)

  const [providerToDisconnect, setProviderToDisconnect] =
    React.useState<GitProviderConfig | null>(null)
  const [isDisconnecting, setIsDisconnecting] = React.useState(false)
  const [disconnectError, setDisconnectError] = React.useState<string | null>(
    null
  )

  const runSync = React.useCallback(async (): Promise<boolean> => {
    try {
      await syncGitRepos()
      setSyncError(null)
      return true
    } catch (err: unknown) {
      setSyncError(messageOf(err, "GitHub sync failed."))
      return false
    }
  }, [syncGitRepos])

  const hasConnectedProviders = gitProviders.some((prov) => prov.connected)
  const primaryAppProvider = gitProviders.find(
    (prov) =>
      prov.connected &&
      (prov.connectionType === "app" || prov.id.startsWith("git-gh-"))
  )

  const [returnNoteHidden, setReturnNoteHidden] = React.useState(
    () =>
      typeof window !== "undefined" &&
      window.localStorage.getItem(STORAGE_KEYS.GITHUB_RETURN_NOTE) === "hidden"
  )
  const hideReturnNote = React.useCallback(() => {
    window.localStorage.setItem(STORAGE_KEYS.GITHUB_RETURN_NOTE, "hidden")
    setReturnNoteHidden(true)
  }, [])

  // Handle GitHub App redirect with code parameter or setup_action/installation_id
  React.useEffect(() => {
    if (typeof window === "undefined") return
    const params = new URLSearchParams(window.location.search)
    const code = params.get("code")
    const setup = params.get("setup")
    const setupAction = params.get("setup_action")
    const installationId = params.get("installation_id")

    if (setupAction === "installed" || installationId) {
      // Only an app with Redirect on update returns here after a change.
      if (params.getAll("setup_action").includes("update")) hideReturnNote()
      void runSync().then((synced) => {
        if (!synced) return
        setSetupSuccessMessage("GitHub App installed. Repositories are synced.")
        dropUrlParams("setup_action", "installation_id")
      })
      return
    }

    if (
      code &&
      (setup === "github" || window.location.search.includes("setup="))
    ) {
      const timer = setTimeout(() => {
        setIsProcessingCode(true)
        // The code and state work once, so a reload must not send them again.
        dropUrlParams("code", "setup", "state")
        completeGitHubAppSetup(code, params.get("state"))
          .then((app: any) => {
            setSetupSuccessMessage(
              "GitHub App created. Next, install it on your account or organization."
            )
            // Browsers block a new tab that no click asked for, so go there in this one.
            if (app?.installUrl) window.location.assign(app.installUrl)
          })
          .catch((err: unknown) => {
            setSetupErrorMessage(
              messageOf(
                err,
                "Failed to exchange GitHub App authorization code."
              )
            )
          })
          .finally(() => {
            setIsProcessingCode(false)
          })
      }, 0)
      return () => clearTimeout(timer)
    }
  }, [completeGitHubAppSetup, runSync, hideReturnNote])

  // Accounts stored by an older server have no settings link until the next sync.
  const lacksSettingsLink = Boolean(
    primaryAppProvider && !primaryAppProvider.appSettingsUrl
  )
  React.useEffect(() => {
    if (!lacksSettingsLink) return
    const timer = setTimeout(() => void runSync(), 0)
    return () => clearTimeout(timer)
  }, [lacksSettingsLink, runSync])

  // Auto-sync when window regains focus (e.g., returning from GitHub App installation in another tab)
  React.useEffect(() => {
    if (typeof window === "undefined") return
    const onFocus = () => {
      if (hasConnectedProviders) {
        void runSync()
      }
    }
    window.addEventListener("focus", onFocus)
    return () => window.removeEventListener("focus", onFocus)
  }, [hasConnectedProviders, runSync])

  const handleTriggerSync = async () => {
    if (!hasConnectedProviders) return
    setIsSyncing(true)
    const synced = await runSync()
    setIsSyncing(false)
    setSyncedSuccess(synced)
    if (synced) setTimeout(() => setSyncedSuccess(false), 2000)
  }

  const closeDisconnect = () => {
    if (isDisconnecting) return
    setProviderToDisconnect(null)
    setDisconnectError(null)
  }

  const handleDisconnect = async () => {
    if (!providerToDisconnect) return
    setIsDisconnecting(true)
    setDisconnectError(null)
    try {
      await disconnectGitProvider(providerToDisconnect.id)
      setSyncError(null)
      setProviderToDisconnect(null)
    } catch (err: unknown) {
      setDisconnectError(messageOf(err, "Failed to disconnect GitHub."))
    } finally {
      setIsDisconnecting(false)
    }
  }

  return (
    <div className="space-y-6">
      {/* GitHub App setup feedback alerts */}
      {isProcessingCode && (
        <div className="flex items-center gap-2 border-t border-border pt-3 text-xs text-primary">
          <RefreshCw className="size-4 shrink-0 animate-spin" />
          <span>Finishing the GitHub App setup...</span>
        </div>
      )}

      {setupSuccessMessage && (
        <div className="flex items-center justify-between border border-emerald-500/30 bg-emerald-500/10 p-3.5 text-xs text-emerald-600 dark:text-emerald-400">
          <div className="flex items-center gap-2">
            <CheckCircle2 className="size-4 shrink-0" />
            <span>{setupSuccessMessage}</span>
          </div>
          <button
            type="button"
            onClick={() => setSetupSuccessMessage(null)}
            className="text-xs font-medium hover:underline"
          >
            Dismiss
          </button>
        </div>
      )}

      {setupErrorMessage && (
        <div className="flex items-center justify-between border border-destructive/30 bg-destructive/10 p-3.5 text-xs text-destructive">
          <div className="flex items-center gap-2">
            <ShieldAlert className="size-4 shrink-0" />
            <span>{setupErrorMessage}</span>
          </div>
          <button
            type="button"
            onClick={() => setSetupErrorMessage(null)}
            className="text-xs font-medium hover:underline"
          >
            Dismiss
          </button>
        </div>
      )}

      {syncError && (
        <div
          role="alert"
          className="flex items-center gap-2 border border-destructive/30 bg-destructive/10 p-3.5 text-xs text-destructive"
        >
          <ShieldAlert className="size-4 shrink-0" />
          <span>{syncError}</span>
        </div>
      )}

      {/* 1. Connected Git Providers */}
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={FolderGit2}
          title="Git"
          description="Connect a GitHub App to deploy on push."
          action={
            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={handleTriggerSync}
                disabled={isSyncing || !hasConnectedProviders}
                title={
                  !hasConnectedProviders
                    ? "Connect a Git provider first to sync repositories"
                    : undefined
                }
                className={cn(
                  "gap-1.5 text-xs",
                  !hasConnectedProviders && "cursor-not-allowed opacity-50"
                )}
              >
                <RefreshCw
                  className={cn("size-3", isSyncing && "animate-spin")}
                />
                <span>
                  {isSyncing
                    ? "Syncing..."
                    : syncedSuccess
                      ? "Synced"
                      : "Sync Repos"}
                </span>
              </Button>
              {primaryAppProvider && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    window.open(
                      primaryAppProvider.installUrl ||
                        `https://github.com/apps/${primaryAppProvider.appSlug || "tako"}/installations/new`,
                      "_blank"
                    )
                  }
                  className="gap-1.5 text-xs"
                  title="Install this GitHub App to another account or organization"
                >
                  <Plus className="size-3.5" />
                  <span>Add Account / Org</span>
                </Button>
              )}
              <Button
                type="button"
                size="sm"
                onClick={() => setConnectModalOpen(true)}
                className="gap-1.5 text-xs"
              >
                <Plus className="size-3.5" />
                <span>Connect Provider</span>
              </Button>
            </div>
          }
        />

        {/* Providers Cards */}
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          {gitProviders.map((prov) => (
            <div
              key={prov.id}
              className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-3"
            >
              <div className="flex items-center gap-3">
                <div className="flex size-10 shrink-0 items-center justify-center bg-card">
                  <GitHubIcon className="size-5 text-foreground" />
                </div>
                <div>
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-foreground">
                      {prov.name}
                    </span>
                    {prov.connected ? (
                      <span className="py-0.2 inline-flex items-center gap-1 border border-emerald-500/20 bg-emerald-500/10 px-1.5 font-mono text-xs text-emerald-500">
                        <CheckCircle2 className="size-2.5" />
                        <span>Connected</span>
                      </span>
                    ) : (
                      <span className="py-0.2 bg-muted px-1.5 font-mono text-xs text-muted-foreground">
                        Disconnected
                      </span>
                    )}
                  </div>
                  <span className="block font-mono text-xs text-muted-foreground">
                    Account: @{prov.username} • via{" "}
                    {prov.connectionType.toUpperCase()}
                  </span>
                </div>
              </div>

              <div className="flex items-center gap-2">
                {prov.connected &&
                  (prov.connectionType === "app" ||
                    prov.id.startsWith("git-gh-")) && (
                    <Button
                      type="button"
                      variant="outline"
                      size="xs"
                      onClick={() => {
                        const linkedRepo = syncedRepos.find((r) =>
                          r.fullName
                            .toLowerCase()
                            .startsWith(prov.username.toLowerCase() + "/")
                        )
                        const installId =
                          prov.installationId || linkedRepo?.installationId
                        const accType =
                          prov.accountType ||
                          linkedRepo?.accountType ||
                          "Organization"

                        const configUrl =
                          installId && installId > 0
                            ? accType.toLowerCase() === "organization"
                              ? `https://github.com/organizations/${prov.username}/settings/installations/${installId}`
                              : `https://github.com/settings/installations/${installId}`
                            : prov.installUrl ||
                              `https://github.com/apps/${prov.appSlug || "tako"}/installations/new`
                        window.open(configUrl, "_blank")
                      }}
                      className="gap-1 text-xs"
                      title={`Configure repositories for ${prov.username} on GitHub`}
                    >
                      <ExternalLink className="size-3" />
                      <span>Configure on GitHub</span>
                    </Button>
                  )}
                {prov.connected && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="xs"
                    onClick={() => setProviderToDisconnect(prov)}
                    className="text-xs text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                  >
                    Disconnect
                  </Button>
                )}
              </div>
            </div>
          ))}
        </div>
      </div>

      {primaryAppProvider?.appSettingsUrl &&
        !primaryAppProvider.setupOnUpdate &&
        !returnNoteHidden && (
          <div className="flex flex-col items-start justify-between gap-3 border border-border p-3.5 text-xs text-muted-foreground sm:flex-row">
            <div className="min-w-0 space-y-1.5">
              <p className="font-medium text-foreground">
                GitHub shows an error page after you change an installation?
              </p>
              <p>
                This GitHub App may be missing the setting that brings you back
                to Tako. Open its settings on GitHub, go to Post installation,
                select Redirect on update, and save. The Setup URL there must
                be:
              </p>
              <code className="block break-all text-foreground">
                {`${window.location.origin}/settings?tab=git&setup_action=installed`}
              </code>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <a
                href={primaryAppProvider.appSettingsUrl}
                target="_blank"
                rel="noreferrer"
                className={cn(
                  buttonVariants({ variant: "outline", size: "xs" })
                )}
              >
                <ExternalLink className="size-3" />
                <span>Open app settings</span>
              </a>
              <Button
                type="button"
                variant="ghost"
                size="xs"
                className="text-xs"
                onClick={hideReturnNote}
              >
                Dismiss
              </Button>
            </div>
          </div>
        )}

      {/* Reminder banner if app is connected but 0 repos synced */}
      {hasConnectedProviders && syncedRepos.length === 0 && !syncError && (
        <div className="flex flex-col items-start justify-between gap-3 border border-amber-500/30 bg-amber-500/10 p-3.5 text-xs text-amber-600 sm:flex-row sm:items-center dark:text-amber-400">
          <div className="flex items-center gap-2">
            <ShieldAlert className="size-4 shrink-0" />
            <span>
              GitHub App is connected, but no repositories are accessible yet.
              Install the App on your GitHub organization or account to choose
              which repositories to sync.
            </span>
          </div>
          {primaryAppProvider && (
            <Button
              type="button"
              size="xs"
              onClick={() =>
                window.open(
                  primaryAppProvider.installUrl ||
                    `https://github.com/apps/${primaryAppProvider.appSlug || "tako"}/installations/new`,
                  "_blank"
                )
              }
              className="shrink-0 gap-1 text-xs"
            >
              <span>Install on GitHub</span>
              <ExternalLink className="size-3" />
            </Button>
          )}
        </div>
      )}

      {/* 2. Synced Repositories Section */}
      <SyncedReposTable repos={syncedRepos} />

      {/* Connect Git Provider Dialog */}
      <GitConnectModal
        open={connectModalOpen}
        onOpenChange={setConnectModalOpen}
        onError={setSetupErrorMessage}
      />

      {/* Disconnect Provider Confirmation Dialog */}
      <Dialog
        open={!!providerToDisconnect}
        onOpenChange={(open) => !open && closeDisconnect()}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <ShieldAlert className="size-4 shrink-0" />
              <span>Disconnect GitHub App?</span>
            </DialogTitle>
            <DialogDescription className="pt-1 text-xs leading-relaxed">
              This disconnects every account on the app:{" "}
              {gitProviders.map((prov) => `@${prov.username}`).join(", ")}.
              Pushes stop deploying. Running services keep running.
            </DialogDescription>
          </DialogHeader>

          {disconnectError && (
            <p role="alert" className="text-xs text-destructive">
              {disconnectError}
            </p>
          )}

          <DialogFooter className="gap-2 pt-2 sm:gap-2.5">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={closeDisconnect}
              disabled={isDisconnecting}
              className="text-xs"
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              onClick={handleDisconnect}
              disabled={isDisconnecting}
              className="gap-1.5 text-xs"
            >
              <Trash2 className="size-3.5" />
              <span>{isDisconnecting ? "Disconnecting..." : "Disconnect"}</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
