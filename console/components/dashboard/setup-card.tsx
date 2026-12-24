"use client"

import * as React from "react"
import type { Route } from "next"
import Link from "next/link"
import {
  ArchiveIcon,
  CheckIcon,
  CubeIcon,
  CursorIcon,
  DatabaseIcon,
  DeviceMobileIcon,
  FileLockIcon,
  GitBranchIcon,
  GlobeIcon,
  HardDriveIcon,
  HardDrivesIcon,
  KeyIcon,
  NetworkIcon,
  PlayIcon,
  ShippingContainerIcon,
  type Icon,
} from "@phosphor-icons/react"

import { Button, buttonVariants } from "@/components/ui/button"

import { usePlatformData } from "@/context/platform-data-context"
import { useDomainConfig } from "@/hooks/use-domain"
import { useBackupStatus } from "@/hooks/use-settings"
import { STORAGE_KEYS } from "@/lib/api"
import { setupSteps, type SetupStepId } from "@/lib/setup-steps"
import { cn } from "@/lib/utils"

interface Sketch {
  title: string
  rows: [icon: Icon, label: string, on: boolean][]
}

/** Why a step matters, and the drawing that goes with it. The last row is what the step turns on. */
const STEPS: Record<
  SetupStepId,
  { action: string; reason: string; sketch: Sketch }
> = {
  node: {
    action: "Connect node",
    reason: "Services run on nodes. One server is enough to start.",
    sketch: {
      title: "Node",
      rows: [
        [ShippingContainerIcon, "Docker", false],
        [NetworkIcon, "Traefik", false],
        [HardDrivesIcon, "Tako agent", false],
      ],
    },
  },
  project: {
    action: "New project",
    reason: "A project groups the services that belong together.",
    sketch: {
      title: "Project",
      rows: [
        [CubeIcon, "Application", false],
        [DatabaseIcon, "Database", false],
        [CubeIcon, "One project", false],
      ],
    },
  },
  service: {
    action: "Open project",
    reason: "A repository, an image, a Compose file or a database.",
    sketch: {
      title: "Service source",
      rows: [
        [ShippingContainerIcon, "Container image", false],
        [DatabaseIcon, "Database", false],
        [GitBranchIcon, "Git repository", false],
      ],
    },
  },
  deploy: {
    action: "Open service",
    reason: "A new service has no container until its first deploy.",
    sketch: {
      title: "First deploy",
      rows: [
        [CubeIcon, "Build", false],
        [ShippingContainerIcon, "Container", false],
        [PlayIcon, "Route", false],
      ],
    },
  },
  domain: {
    action: "Open domains",
    reason: "Tako requests the certificate once the DNS record points here.",
    sketch: {
      title: "Service domain",
      rows: [
        [ShippingContainerIcon, "Container", true],
        [FileLockIcon, "Certificate", false],
        [GlobeIcon, "Domain", false],
      ],
    },
  },
  console: {
    action: "Set domain",
    reason: "Open this console over HTTPS instead of an IP address.",
    sketch: {
      title: "Console",
      rows: [
        [HardDrivesIcon, "IP address", true],
        [FileLockIcon, "Certificate", false],
        [GlobeIcon, "Console domain", false],
      ],
    },
  },
  backups: {
    action: "Set schedule",
    reason: "Snapshots hold the settings, projects and secrets of the cluster.",
    sketch: {
      title: "Backups",
      rows: [
        [HardDriveIcon, "Settings", true],
        [CubeIcon, "Projects", true],
        [ArchiveIcon, "Schedule", false],
      ],
    },
  },
  "two-factor": {
    action: "Turn on",
    reason: "A stolen password alone no longer opens the console.",
    sketch: {
      title: "Sign-in",
      rows: [
        [KeyIcon, "Password", true],
        [DeviceMobileIcon, "Authenticator app", false],
      ],
    },
  },
}

const TILES = [
  "bg-[var(--tk-sketch-1)]",
  "bg-[var(--tk-sketch-2)]",
  "bg-[var(--tk-sketch-3)]",
]

function StepSketch({ title, rows }: Sketch) {
  return (
    <div
      aria-hidden="true"
      className="tk-sketch hidden w-[36%] shrink-0 flex-col justify-center border-l border-border px-7 py-6 lg:flex"
    >
      <div className="tk-float">
        <span className="relative mb-2.5 ml-1.5 block w-fit rounded-sm bg-[var(--tk-sketch-ink)] px-2 py-1 text-xs font-medium text-[var(--tk-sketch-paper)] after:absolute after:top-full after:left-3 after:border-4 after:border-transparent after:border-t-[var(--tk-sketch-ink)]">
          {title}
        </span>
        <div className="space-y-2.5">
          {rows.map(([Icon, label, on], index) => (
            <div
              key={label}
              className="flex items-center gap-3 rounded-none border border-[var(--tk-sketch-ink)] bg-[var(--tk-sketch-paper)] p-2.5 text-[var(--tk-sketch-ink)]"
            >
              <span
                className={cn(
                  "flex size-8 shrink-0 items-center justify-center rounded-none border border-[var(--tk-sketch-ink)] text-[#1d293d]",
                  TILES[index]
                )}
              >
                <Icon className="size-4" />
              </span>
              <span className="min-w-0 flex-1 truncate text-xs font-medium">
                {label}
              </span>
              <span
                className={cn(
                  "relative flex h-3.5 w-6 shrink-0 items-center rounded-full border border-[var(--tk-sketch-ink)] px-0.5",
                  on && "justify-end bg-[var(--tk-sketch-ink)]"
                )}
              >
                <span
                  className={cn(
                    "size-2 rounded-full border border-[var(--tk-sketch-ink)]",
                    on && "bg-[var(--tk-sketch-paper)]"
                  )}
                />
                {index === rows.length - 1 && (
                  <CursorIcon
                    weight="fill"
                    className="absolute top-2 left-4 size-3.5"
                  />
                )}
              </span>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

/** The way from an empty cluster to a finished one. It leaves the dashboard with the last step. */
export function SetupCard({
  onAddNode,
  onCreateProject,
}: {
  onAddNode: () => void
  onCreateProject: () => void
}) {
  const { currentUser, nodes, projects, services } = usePlatformData()
  const { data: backups } = useBackupStatus()
  const { data: consoleDomain } = useDomainConfig()
  const [hidden, setHidden] = React.useState(
    () =>
      typeof window !== "undefined" &&
      window.localStorage.getItem(STORAGE_KEYS.SETUP_CARD) === "hidden"
  )

  // Until both answers are here a finished step would look open.
  if (hidden || !backups || !consoleDomain) return null

  const steps = setupSteps({
    nodes,
    projects,
    services,
    consoleDomain,
    backups,
    user: currentUser,
  })
  const left = steps.filter((step) => !step.done).length
  const next = steps.find((step) => !step.done)
  if (!next) return null

  const project = projects[0]
  const projectHref = (
    project ? `/projects/${project.id}` : "/projects"
  ) as Route
  const service = services[0]
  const serviceHref = (query = "") =>
    (service
      ? `/projects/${service.projectId}/services/${service.id}${query}`
      : projectHref) as Route

  const targets: Record<SetupStepId, Route | (() => void)> = {
    node: onAddNode,
    project: onCreateProject,
    service: projectHref,
    deploy: serviceHref(),
    domain: serviceHref("?tab=settings&section=domains"),
    console: "/settings#domain" as Route,
    backups: "/settings#backups" as Route,
    "two-factor": "/profile?tab=security" as Route,
  }

  const link = (
    id: SetupStepId,
    className: string,
    children: React.ReactNode
  ) => {
    const target = targets[id]
    return typeof target === "string" ? (
      <Link href={target} className={className}>
        {children}
      </Link>
    ) : (
      <button type="button" onClick={target} className={className}>
        {children}
      </button>
    )
  }

  const hide = () => {
    window.localStorage.setItem(STORAGE_KEYS.SETUP_CARD, "hidden")
    setHidden(true)
  }

  const { action, reason, sketch } = STEPS[next.id]

  return (
    <section
      aria-labelledby="setup-heading"
      className="tk-enter flex border border-border bg-card"
    >
      <div className="min-w-0 flex-1 p-5 sm:p-6">
        <div className="flex items-center gap-3">
          <div
            aria-hidden="true"
            className="h-1.5 w-28 overflow-hidden rounded-full bg-border"
          >
            <div
              className="h-full rounded-full bg-primary"
              style={{
                width: `${((steps.length - left) / steps.length) * 100}%`,
              }}
            />
          </div>
          <span className="text-xs text-muted-foreground tabular-nums">
            {steps.length - left} of {steps.length} done
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={hide}
            className="ml-auto text-xs font-normal text-muted-foreground max-sm:h-11"
          >
            Hide
          </Button>
        </div>

        <h2
          id="setup-heading"
          className="mt-3 text-lg leading-7 font-medium text-foreground"
        >
          {left} more {left === 1 ? "step" : "steps"} to finish setup
        </h2>

        <ol className="mt-4 grid gap-x-4 sm:grid-flow-col sm:grid-cols-2 sm:grid-rows-4">
          {steps.map((step) => (
            <li key={step.id} className="-mx-2">
              {step.done ? (
                <span className="flex min-h-9 items-center gap-2.5 px-2 text-sm text-muted-foreground">
                  <span className="flex size-[18px] shrink-0 items-center justify-center rounded-full bg-primary text-primary-foreground">
                    <CheckIcon
                      weight="bold"
                      className="size-3"
                      aria-hidden="true"
                    />
                  </span>
                  <s>{step.label}</s>
                  <span className="sr-only">, done</span>
                </span>
              ) : (
                link(
                  step.id,
                  cn(
                    "flex min-h-11 w-full items-center gap-2.5 rounded-lg px-2 text-left text-sm text-foreground transition-colors hover:bg-muted sm:min-h-9",
                    step === next && "bg-[var(--tk-primary-tint)] font-medium"
                  ),
                  <>
                    <span
                      className={cn(
                        "size-[18px] shrink-0 rounded-full border-2",
                        step === next ? "border-primary" : "border-input"
                      )}
                    />
                    {step.label}
                    {step === next && (
                      <span className="ml-auto text-xs text-primary">Next</span>
                    )}
                  </>
                )
              )}
            </li>
          ))}
        </ol>

        <div className="mt-5 flex flex-col gap-3">
          {link(
            next.id,
            cn(buttonVariants(), "h-11 w-full px-3.5 sm:h-9 sm:w-fit"),
            action
          )}
          <p className="text-xs text-muted-foreground">{reason}</p>
        </div>
      </div>

      <StepSketch {...sketch} />
    </section>
  )
}
