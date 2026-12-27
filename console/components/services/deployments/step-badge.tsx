"use client"

import * as React from "react"
import { CheckIcon, CircleNotchIcon, WarningIcon } from "@phosphor-icons/react"

import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import {
  DEPLOYMENT_STEP_STATUS,
  DeploymentPipelineStep,
  DeploymentStepStatus,
} from "@/types/platform"
import { cn } from "@/lib/utils"

export interface StepBadgeProps {
  step: DeploymentPipelineStep
  isActive?: boolean
  onClick?: () => void
}

function formatTimestamp(isoOrStr?: string): string {
  if (!isoOrStr) return ""
  if (/^\d{2}:\d{2}:\d{2}/.test(isoOrStr)) {
    return isoOrStr
  }
  try {
    const d = new Date(isoOrStr)
    if (isNaN(d.getTime())) return isoOrStr
    const hours = String(d.getHours()).padStart(2, "0")
    const minutes = String(d.getMinutes()).padStart(2, "0")
    const seconds = String(d.getSeconds()).padStart(2, "0")
    const ms = String(d.getMilliseconds()).padStart(3, "0")
    return `${hours}:${minutes}:${seconds}.${ms}`
  } catch {
    return isoOrStr
  }
}

export function StepBadge({ step, isActive = false, onClick }: StepBadgeProps) {
  const durationText =
    step.duration ||
    (step.durationMs ? `${Math.round(step.durationMs / 1000)}s` : null)
  const timeFormatted = formatTimestamp(step.startedAt)

  const getStatusIcon = (status: DeploymentStepStatus) => {
    switch (status) {
      case DEPLOYMENT_STEP_STATUS.SUCCESS:
        return (
          <div className="flex size-3.5 shrink-0 items-center justify-center rounded-full bg-emerald-500 text-white dark:text-background">
            <CheckIcon weight="bold" className="tk-draw size-2.5" />
          </div>
        )
      case DEPLOYMENT_STEP_STATUS.RUNNING:
        return (
          <CircleNotchIcon className="size-3.5 shrink-0 animate-spin text-muted-foreground" />
        )
      case DEPLOYMENT_STEP_STATUS.FAILED:
        return (
          <div className="flex size-3.5 shrink-0 items-center justify-center rounded-full bg-rose-500 text-white dark:text-background">
            <WarningIcon weight="bold" className="size-2.5" />
          </div>
        )
      default:
        return null
    }
  }

  const label = `Inspect step ${step.name}: ${step.status}${durationText ? `, ${durationText}` : ""}`

  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      {/* 1. Top: Stage Name */}
      <span
        className="truncate text-xs font-normal text-muted-foreground select-none"
        title={step.name}
      >
        {step.name}
      </span>

      {/* 2. Middle: Progress Capsule Bar */}
      <TooltipProvider delay={150}>
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                type="button"
                onClick={onClick}
                aria-label={label}
                className={cn(
                  "relative flex h-9 w-full items-center justify-end gap-1.5 overflow-hidden rounded-lg bg-muted px-2 text-right transition-all outline-none select-none sm:h-8 dark:bg-border",
                  step.status === DEPLOYMENT_STEP_STATUS.PENDING ||
                    step.status === DEPLOYMENT_STEP_STATUS.SKIPPED
                    ? "cursor-default opacity-60"
                    : "cursor-pointer hover:bg-border dark:hover:bg-(--tk-chip)",
                  step.status === DEPLOYMENT_STEP_STATUS.RUNNING &&
                    "bg-border dark:bg-(--tk-chip)",
                  step.status === DEPLOYMENT_STEP_STATUS.FAILED &&
                    "bg-rose-500/10 dark:bg-rose-500/20",
                  isActive && "ring-1 ring-primary"
                )}
              />
            }
          >
            {/* Visual step progress fill if running */}
            {step.status === DEPLOYMENT_STEP_STATUS.RUNNING && (
              <div
                className="absolute inset-y-0 left-0 w-3/5 bg-foreground/10 transition-all"
                aria-hidden="true"
              />
            )}
            {step.status === DEPLOYMENT_STEP_STATUS.FAILED && (
              <div
                className="absolute inset-y-0 left-0 w-full bg-rose-500/5 transition-all"
                aria-hidden="true"
              />
            )}

            {/* Content within bar */}
            <div className="relative z-10 flex items-center gap-1.5 font-mono text-xs">
              {durationText && (
                <span
                  className={cn(
                    "select-none",
                    step.status === DEPLOYMENT_STEP_STATUS.RUNNING
                      ? "font-medium text-foreground"
                      : step.status === DEPLOYMENT_STEP_STATUS.FAILED
                        ? "font-medium text-rose-500"
                        : "text-muted-foreground"
                  )}
                >
                  {durationText}
                </span>
              )}
              {getStatusIcon(step.status)}
            </div>
          </TooltipTrigger>

          <TooltipContent
            side="top"
            className="space-y-0.5 px-2.5 py-1.5 text-xs"
          >
            <div className="flex items-center gap-1.5">
              <span className="font-semibold text-foreground">{step.name}</span>
              <span className="text-muted-foreground capitalize">
                : {step.status}
              </span>
              {durationText && (
                <span className="font-mono text-muted-foreground">
                  ({durationText})
                </span>
              )}
            </div>
            {step.description && (
              <p className="text-xs text-muted-foreground">
                {step.description}
              </p>
            )}
            {timeFormatted && (
              <p className="font-mono text-xs text-muted-foreground/80">
                Started: {timeFormatted}
              </p>
            )}
          </TooltipContent>
        </Tooltip>
      </TooltipProvider>

      {/* 3. Bottom: Timestamp */}
      <span
        className="min-h-[16px] truncate font-mono text-xs text-muted-foreground/70 select-none"
        title={timeFormatted}
      >
        {timeFormatted || ""}
      </span>
    </div>
  )
}
