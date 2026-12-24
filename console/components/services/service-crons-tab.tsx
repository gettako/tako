"use client"

import * as React from "react"
import {
  ArrowClockwiseIcon,
  CheckCircleIcon,
  ClockIcon,
  PauseIcon,
  PlayIcon,
  PlusIcon,
  QuestionIcon,
  TerminalIcon,
  TrashIcon,
  XCircleIcon,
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
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { EmptyState } from "@/components/ui/empty-state"
import { LoadError } from "@/components/ui/load-error"
import {
  useCreateServiceCron,
  useDeleteServiceCron,
  useServiceCronRuns,
  useServiceCrons,
  useTriggerServiceCron,
  useUpdateServiceCron,
} from "@/hooks/use-services"
import { confirmAction } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import type { ApiCronJob, ApiCronRun } from "@/lib/api"
import type { ProjectService } from "@/types/platform"
import { cn } from "@/lib/utils"

interface ServiceCronsTabProps {
  service: ProjectService
}

const CRON_PRESETS = [
  { label: "Every 5 minutes", value: "*/5 * * * *" },
  { label: "Hourly", value: "0 * * * *" },
  { label: "Daily (Midnight)", value: "0 0 * * *" },
  { label: "Weekly (Sunday)", value: "0 0 * * 0" },
]

export function ServiceCronsTab({ service }: ServiceCronsTabProps) {
  const cronsQuery = useServiceCrons(service.id)
  const {
    data: crons = [],
    isLoading,
    isFetching: isRefreshing,
    refetch: refetchCrons,
  } = cronsQuery

  const createCronMutation = useCreateServiceCron(service.id)
  const updateCronMutation = useUpdateServiceCron(service.id)
  const deleteCronMutation = useDeleteServiceCron(service.id)
  const triggerCronMutation = useTriggerServiceCron(service.id)

  // Create Modal State
  const [isCreateOpen, setIsCreateOpen] = React.useState(false)
  const [createName, setCreateName] = React.useState("")
  const [createSchedule, setCreateSchedule] = React.useState("0 * * * *")
  const [createCommand, setCreateCommand] = React.useState("")
  const isSubmitting = createCronMutation.isPending
  const [createError, setCreateError] = React.useState("")
  const [actionError, setActionError] = React.useState("")

  // Run History Modal State
  const [selectedCron, setSelectedCron] = React.useState<ApiCronJob | null>(
    null
  )
  const runsQuery = useServiceCronRuns(
    service.id,
    selectedCron?.id || "",
    Boolean(selectedCron)
  )
  const { data: runs = [], isLoading: isLoadingRuns } = runsQuery
  const [runningJobId, setRunningJobId] = React.useState<string | null>(null)

  const handleRefresh = () => {
    void refetchCrons()
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!createName.trim() || !createSchedule.trim() || !createCommand.trim())
      return

    setCreateError("")
    try {
      await createCronMutation.mutateAsync({
        name: createName.trim(),
        schedule: createSchedule.trim(),
        command: createCommand.trim(),
      })
      setIsCreateOpen(false)
      setCreateName("")
      setCreateSchedule("0 * * * *")
      setCreateCommand("")
    } catch (err: unknown) {
      setCreateError(failureMessage("create the cron job", err))
    }
  }

  const handleToggleStatus = async (cron: ApiCronJob) => {
    const nextStatus = cron.status === "active" ? "paused" : "active"
    setActionError("")
    try {
      await updateCronMutation.mutateAsync({
        cronId: cron.id,
        updates: { status: nextStatus },
      })
    } catch (err: unknown) {
      setActionError(failureMessage("change the cron job", err))
    }
  }

  const handleDelete = async (cron: ApiCronJob) => {
    const confirmed = await confirmAction({
      title: `Delete ${cron.name}?`,
      description: "It stops running, and its run history is deleted.",
      label: "Delete cron job",
      destructive: true,
    })
    if (!confirmed) return
    setActionError("")
    try {
      await deleteCronMutation.mutateAsync(cron.id)
    } catch (err: unknown) {
      setActionError(failureMessage("delete the cron job", err))
    }
  }

  const handleRunNow = async (cron: ApiCronJob) => {
    setRunningJobId(cron.id)
    setActionError("")
    try {
      await triggerCronMutation.mutateAsync(cron.id)
    } catch (err: unknown) {
      setActionError(failureMessage("start the cron job", err))
    } finally {
      setRunningJobId(null)
    }
  }

  const viewHistory = (cron: ApiCronJob) => {
    setSelectedCron(cron)
  }

  return (
    <div className="space-y-6">
      {/* Header & Controls */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h2 className="text-sm font-semibold text-foreground">
            Scheduled Cron Jobs
          </h2>
          <p className="text-xs text-muted-foreground">
            Execute recurring tasks, maintenance scripts, and worker commands
            inside service containers.
          </p>
        </div>

        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={handleRefresh}
            disabled={isRefreshing || isLoading}
            className="h-8 gap-1.5 text-xs"
          >
            <ArrowClockwiseIcon
              className={cn("size-3.5", isRefreshing && "animate-spin")}
            />
            <span>Refresh</span>
          </Button>

          <Button
            size="sm"
            onClick={() => setIsCreateOpen(true)}
            className="h-8 gap-1.5 text-xs"
          >
            <PlusIcon className="size-3.5" />
            <span>New Cron Job</span>
          </Button>
        </div>
      </div>

      <LoadError what="cron jobs" query={cronsQuery} />

      {actionError && (
        <p role="alert" className="text-xs text-destructive">
          {actionError}
        </p>
      )}

      {/* Crons List */}
      {isLoading ? (
        <div className="tk-enter flex h-48 items-center justify-center border border-border bg-card">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <ArrowClockwiseIcon className="size-4 animate-spin text-primary" />
            <span>Loading scheduled tasks...</span>
          </div>
        </div>
      ) : !cronsQuery.data ? null : crons.length === 0 ? (
        <EmptyState
          icon={ClockIcon}
          title="No cron jobs configured"
          description="Run a command in this service on a schedule."
          actionLabel="Create First Cron Job"
          onAction={() => setIsCreateOpen(true)}
        />
      ) : (
        <div className="tk-enter overflow-hidden border border-border bg-card">
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border tk-label text-muted-foreground">
                <tr>
                  <th className="px-4 py-3">Task Name</th>
                  <th className="px-4 py-3">Schedule</th>
                  <th className="px-4 py-3">Command</th>
                  <th className="px-4 py-3">Status</th>
                  <th className="px-4 py-3">Last Run</th>
                  <th className="px-4 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {crons.map((cron) => {
                  const isActive = cron.status === "active"
                  const isRunning = runningJobId === cron.id

                  return (
                    <tr
                      key={cron.id}
                      className="transition-colors hover:bg-muted/20"
                    >
                      <td className="px-4 py-3.5 font-medium text-foreground">
                        <div className="flex items-center gap-2">
                          <ClockIcon className="size-3.5 shrink-0 text-primary" />
                          <span>{cron.name}</span>
                        </div>
                      </td>

                      <td className="px-4 py-3.5">
                        <span className="bg-muted/60 px-2 py-0.5 font-mono text-xs text-foreground">
                          {cron.schedule}
                        </span>
                      </td>

                      <td className="px-4 py-3.5">
                        <span className="block max-w-xs truncate font-mono text-xs text-muted-foreground">
                          {cron.command}
                        </span>
                      </td>

                      <td className="px-4 py-3.5">
                        <span
                          className={cn(
                            "inline-flex items-center gap-1 px-2 py-0.5 text-xs font-medium capitalize",
                            isActive
                              ? "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                              : "bg-muted text-muted-foreground"
                          )}
                        >
                          <span
                            className={cn(
                              "size-1.5",
                              isActive
                                ? "bg-emerald-500"
                                : "bg-muted-foreground"
                            )}
                          />
                          {cron.status}
                        </span>
                      </td>

                      <td className="px-4 py-3.5 text-muted-foreground">
                        {cron.lastRunAt ? (
                          <div className="flex items-center gap-1.5">
                            {cron.lastStatus === "success" ? (
                              <CheckCircleIcon className="size-3 text-emerald-500" />
                            ) : cron.lastStatus === "failed" ? (
                              <XCircleIcon className="size-3 text-destructive" />
                            ) : (
                              <ClockIcon className="size-3 text-amber-500" />
                            )}
                            <span>
                              {new Date(cron.lastRunAt).toLocaleTimeString()}
                            </span>
                          </div>
                        ) : (
                          <span className="text-muted-foreground/60">
                            Never
                          </span>
                        )}
                      </td>

                      <td className="px-4 py-3.5 text-right">
                        <div className="flex items-center justify-end gap-1.5">
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => handleRunNow(cron)}
                            disabled={isRunning}
                            className="h-7 px-2 text-xs text-primary hover:text-primary"
                            title="Run Now"
                            aria-label="Run cron job now"
                          >
                            <PlayIcon
                              className={cn(
                                "size-3",
                                isRunning && "animate-spin"
                              )}
                            />
                            <span className="ml-1 hidden sm:inline">Run</span>
                          </Button>

                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => handleToggleStatus(cron)}
                            className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
                            title={
                              isActive ? "Pause schedule" : "Resume schedule"
                            }
                            aria-label={
                              isActive ? "Pause schedule" : "Resume schedule"
                            }
                          >
                            {isActive ? (
                              <PauseIcon className="size-3 text-amber-500" />
                            ) : (
                              <PlayIcon className="size-3 text-emerald-500" />
                            )}
                          </Button>

                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => viewHistory(cron)}
                            className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
                            title="Execution Logs"
                            aria-label="View execution history"
                          >
                            <TerminalIcon className="size-3" />
                          </Button>

                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => handleDelete(cron)}
                            className="h-7 px-2 text-xs text-muted-foreground hover:text-destructive"
                            title="Delete"
                            aria-label="Delete cron job"
                          >
                            <TrashIcon className="size-3" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Create Cron Modal */}
      <Dialog open={isCreateOpen} onOpenChange={setIsCreateOpen}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ClockIcon className="size-4 shrink-0 text-primary" />
              <span>New Scheduled Cron Job</span>
            </DialogTitle>
            <DialogDescription>
              Configure recurring execution inside container {service.slug}.
            </DialogDescription>
          </DialogHeader>

          <form onSubmit={handleCreate} className="space-y-4 py-2">
            <div className="space-y-1.5">
              <Label htmlFor="cron-name" className="text-xs">
                Job Name
              </Label>
              <Input
                id="cron-name"
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                placeholder="e.g. Daily Cache Purge"
                className="text-xs"
                required
              />
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <Label htmlFor="cron-schedule" className="text-xs">
                  Cron Expression
                </Label>
                <div className="flex gap-1">
                  {CRON_PRESETS.map((p) => (
                    <button
                      key={p.label}
                      type="button"
                      onClick={() => setCreateSchedule(p.value)}
                      className="border border-border/80 px-1.5 py-0.5 text-xs text-muted-foreground hover:text-foreground"
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </div>
              <Input
                id="cron-schedule"
                value={createSchedule}
                onChange={(e) => setCreateSchedule(e.target.value)}
                placeholder="*/15 * * * *"
                className="font-mono text-xs"
                required
              />
              <span className="flex items-center gap-1 text-xs text-muted-foreground">
                <QuestionIcon className="size-3" />
                Format: minute hour day month day-of-week (UTC)
              </span>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="cron-command" className="text-xs">
                Command / Script
              </Label>
              <Input
                id="cron-command"
                value={createCommand}
                onChange={(e) => setCreateCommand(e.target.value)}
                placeholder="e.g. /app/server --sync"
                className="font-mono text-xs"
                required
              />
            </div>

            {createError && (
              <p role="alert" className="text-xs text-destructive">
                {createError}
              </p>
            )}

            <DialogFooter className="pt-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setIsCreateOpen(false)}
                className="text-xs"
              >
                Cancel
              </Button>
              <Button
                type="submit"
                size="sm"
                disabled={isSubmitting}
                className="text-xs"
              >
                {isSubmitting ? "Creating..." : "Create Cron Job"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Run History & Logs Modal */}
      <Dialog
        open={!!selectedCron}
        onOpenChange={(open) => !open && setSelectedCron(null)}
      >
        <DialogContent className="flex max-h-[85vh] max-w-2xl flex-col">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <TerminalIcon className="size-4 text-primary" />
              <span>Execution History: {selectedCron?.name}</span>
            </DialogTitle>
            <DialogDescription>
              Schedule:{" "}
              <code className="font-mono text-xs">
                {selectedCron?.schedule}
              </code>{" "}
              • Command:{" "}
              <code className="font-mono text-xs">{selectedCron?.command}</code>
            </DialogDescription>
          </DialogHeader>

          <div className="flex-1 space-y-3 overflow-y-auto py-2 pr-1">
            <LoadError what="the runs" query={runsQuery} />
            {isLoadingRuns ? (
              <div className="flex h-36 items-center justify-center">
                <ArrowClockwiseIcon className="size-4 animate-spin text-primary" />
              </div>
            ) : runsQuery.isSuccess && runs.length === 0 ? (
              <div className="p-6 text-center text-xs text-muted-foreground">
                No runs recorded yet. Click &apos;Run Now&apos; to trigger
                execution.
              </div>
            ) : (
              runs.map((r) => (
                <div
                  key={r.id}
                  className="space-y-2 border border-border bg-muted/20 p-3 text-xs"
                >
                  <div className="flex items-center justify-between border-b border-border/60 pb-2">
                    <div className="flex items-center gap-2">
                      {r.status === "success" ? (
                        <CheckCircleIcon className="size-3.5 text-emerald-500" />
                      ) : (
                        <XCircleIcon className="size-3.5 text-destructive" />
                      )}
                      <span className="font-semibold text-foreground capitalize">
                        {r.status}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        (exit code: {r.exitCode})
                      </span>
                    </div>

                    <div className="flex items-center gap-3 text-xs text-muted-foreground">
                      <span>{new Date(r.startedAt).toLocaleString()}</span>
                      <span>{r.durationMs}ms</span>
                    </div>
                  </div>

                  {r.output && (
                    <pre className="overflow-x-auto bg-zinc-950 p-2 font-mono text-xs text-zinc-300">
                      {r.output}
                    </pre>
                  )}
                </div>
              ))
            )}
          </div>

          <DialogFooter className="pt-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setSelectedCron(null)}
              className="text-xs"
            >
              Close
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
