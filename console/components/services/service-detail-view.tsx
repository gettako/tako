"use client"

import * as React from "react"
import { useScrollActiveTab } from "@/hooks/use-scroll-active-tab"
import Link from "next/link"
import {
  AlertTriangle,
  ArrowLeft,
  Ban,
  Boxes,
  Check,
  ChevronDown,
  Clock,
  Copy,
  FileCode2,
  HardDrive,
  Layers,
  LayoutDashboard,
  Loader2,
  Package,
  Play,
  Radio,
  RefreshCw,
  Rocket,
  ScrollText,
  Settings,
  Terminal,
  Zap,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { CodeEditor } from "@/components/ui/code-editor"
import { motion } from "motion/react"
import { EmptyState } from "@/components/ui/empty-state"
import { Flag } from "@/components/ui/flag"
import { ServiceCronsTab } from "@/components/services/service-crons-tab"
import { ServiceDeploymentsTab } from "@/components/services/service-deployments-tab"
import { ServiceLogsTab } from "@/components/services/service-logs-tab"
import { ServiceOverviewTab } from "@/components/services/service-overview-tab"
import { ServiceSettingsView } from "@/components/services/service-settings-view"
import { ServiceTerminalTab } from "@/components/services/service-terminal-tab"
import { ServiceVolumeBackupsTab } from "@/components/services/service-volume-backups-tab"
import { serviceStatusReason } from "@/lib/service-status"
import { usePlatformData } from "@/context/platform-data-context"
import { activeStatusDotClass } from "@/lib/status"
import { copyToClipboard } from "@/lib/clipboard"
import { cn } from "@/lib/utils"
import { SERVICE_STATUS, SERVICE_TYPE } from "@/types/platform"

export const SERVICE_DETAIL_TAB = {
  OVERVIEW: "overview",
  DEPLOYMENTS: "deployments",
  TERMINAL: "terminal",
  LOGS: "logs",
  CRONS: "crons",
  VOLUME_BACKUPS: "volume-backups",
  CONFIG: "config",
  SETTINGS: "settings",
} as const

type ServiceDetailTab =
  (typeof SERVICE_DETAIL_TAB)[keyof typeof SERVICE_DETAIL_TAB]

export function ServiceDetailView({
  projectId,
  serviceId,
}: {
  projectId: string
  serviceId: string
}) {
  const {
    services,
    projects,
    nodes,
    currentUser,
    triggerDeploy,
    cancelDeploy,
    activeDeployingId,
    updateService,
    addAuditLog,
  } = usePlatformData()

  const service = services.find((s) => s.id === serviceId)
  const project = projects.find((p) => p.id === projectId)
  const targetNode = nodes.find((n) => n.id === service?.targetNodeId)

  const [activeTab, setActiveTab] = React.useState<ServiceDetailTab>(
    SERVICE_DETAIL_TAB.OVERVIEW
  )

  // Code editor state
  const remoteConfigContent =
    (service?.type === SERVICE_TYPE.DOCKERFILE
      ? service.dockerfileContent
      : service?.composeContent) || ""
  const [configContent, setConfigContent] = React.useState(remoteConfigContent)
  React.useEffect(() => {
    setConfigContent(remoteConfigContent)
  }, [service?.id, remoteConfigContent])
  const [configSaved, setConfigSaved] = React.useState(false)
  const [configError, setConfigError] = React.useState<string | null>(null)
  const [isSavingConfig, setIsSavingConfig] = React.useState(false)
  const [isRestarting, setIsRestarting] = React.useState(false)
  const [restartSuccess, setRestartSuccess] = React.useState(false)
  const [isStartingDeploy, setIsStartingDeploy] = React.useState(false)
  const [isDeployMenuOpen, setIsDeployMenuOpen] = React.useState(false)
  const [copiedNodeIp, setCopiedNodeIp] = React.useState(false)
  const deployMenuRef = React.useRef<HTMLDivElement>(null)

  const handleCopyNodeIp = async (e: React.MouseEvent) => {
    e.stopPropagation()
    e.preventDefault()
    const ip = targetNode?.publicIp || targetNode?.ipAddress
    if (ip && (await copyToClipboard(ip))) {
      setCopiedNodeIp(true)
      setTimeout(() => setCopiedNodeIp(false), 2000)
    }
  }

  React.useEffect(() => {
    function handleClickOutside(event: MouseEvent) {
      if (
        deployMenuRef.current &&
        !deployMenuRef.current.contains(event.target as Node)
      ) {
        setIsDeployMenuOpen(false)
      }
    }
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") {
        setIsDeployMenuOpen(false)
      }
    }

    if (isDeployMenuOpen) {
      document.addEventListener("mousedown", handleClickOutside)
      document.addEventListener("keydown", handleKeyDown)
    }
    return () => {
      document.removeEventListener("mousedown", handleClickOutside)
      document.removeEventListener("keydown", handleKeyDown)
    }
  }, [isDeployMenuOpen])

  const tabBarRef = useScrollActiveTab<HTMLDivElement>(activeTab)

  // Derive active tab to prevent invalid config tab state on Dockerfile services
  const currentTab =
    service?.type !== SERVICE_TYPE.COMPOSE &&
    activeTab === SERVICE_DETAIL_TAB.CONFIG
      ? SERVICE_DETAIL_TAB.OVERVIEW
      : activeTab

  if (!service) {
    return (
      <div className="space-y-6">
        <div className="flex items-center gap-2">
          <Link
            href={`/projects/${projectId}`}
            className="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-3.5" />
            <span>Back to Project Services</span>
          </Link>
        </div>
        <EmptyState
          icon={Layers}
          title="Service Not Found"
          description="The requested service could not be located or may have been removed."
          actionLabel="Return to Projects"
          onAction={() => window.location.assign(`/projects/${projectId}`)}
        />
      </div>
    )
  }

  const isDeploying =
    activeDeployingId === service.id ||
    service.status === SERVICE_STATUS.DEPLOYING
  const isRunning = service.status === SERVICE_STATUS.RUNNING

  const actorName = currentUser.email || currentUser.name || "admin@gettako.dev"

  const handleTriggerDeploy = async (options?: {
    clearCache?: boolean
    simulateError?: boolean
  }) => {
    if (isDeploying || isStartingDeploy) return
    setIsStartingDeploy(true)
    try {
      await triggerDeploy(service.id, options)
    } finally {
      setIsStartingDeploy(false)
    }
  }

  const handleRestartService = async () => {
    setIsRestarting(true)
    try {
      await updateService(service.id, { action: "restart" })
      setRestartSuccess(true)
      addAuditLog({
        action: "Container Restarted",
        category: "node",
        actor: { name: actorName, type: "user" },
        target: `${service.name} (${service.id})`,
        details: `Graceful container restart on node ${service.targetNodeId}`,
        status: "success",
      })
    } finally {
      setIsRestarting(false)
      setTimeout(() => setRestartSuccess(false), 3000)
    }
  }

  const handleToggleState = async () => {
    const nextAction = isRunning ? "stop" : "start"
    await updateService(service.id, { action: nextAction })
    addAuditLog({
      action: isRunning ? "Service Stopped" : "Service Started",
      category: "node",
      actor: { name: actorName, type: "user" },
      target: `${service.name} (${service.id})`,
      details: `Service container status updated via action ${nextAction}`,
      status: "success",
    })
  }

  const specs = service.resourceSpecs || {
    cpuReservation: 0.25,
    cpuLimit: 1.0,
    memoryReservationMb: 256,
    memoryLimitMb: service.metrics.memoryLimitMb || 1024,
    replicas: 1,
  }

  const handleSaveConfig = async () => {
    if (isSavingConfig) return
    setConfigError(null)
    setConfigSaved(false)
    setIsSavingConfig(true)
    try {
      if (service.type === SERVICE_TYPE.DOCKERFILE) {
        await updateService(service.id, { dockerfile: configContent })
      } else {
        await updateService(service.id, { composeFile: configContent })
      }
      setConfigSaved(true)
      setTimeout(() => setConfigSaved(false), 2000)
    } catch (err) {
      setConfigError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save compose configuration."
      )
    } finally {
      setIsSavingConfig(false)
    }
  }

  return (
    <div className="space-y-6 pb-12">
      {/* Operational Status & Global Controls Header */}
      <div className="flex flex-col gap-4 rounded-lg border border-border bg-card p-5 shadow-xs lg:flex-row lg:items-center lg:justify-between">
        <div className="flex items-start gap-4">
          <div className="flex size-11 shrink-0 items-center justify-center rounded-md border border-border bg-muted/40">
            {service.type === SERVICE_TYPE.DOCKERFILE ? (
              <FileCode2 className="size-6 text-primary" />
            ) : service.type === SERVICE_TYPE.IMAGE ? (
              <Package className="size-6 text-sky-500" />
            ) : (
              <Boxes className="size-6 text-emerald-500" />
            )}
          </div>

          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-lg font-bold text-foreground">
                {service.name}
              </h1>
              <span className="rounded border border-border/70 bg-muted/50 px-2 py-0.5 font-mono text-[11px] tracking-wider text-muted-foreground uppercase">
                {service.type === SERVICE_TYPE.DOCKERFILE
                  ? "Dockerfile"
                  : service.type === SERVICE_TYPE.IMAGE
                    ? "Container Image"
                    : "Docker Compose"}
              </span>
              <div className="flex items-center gap-1.5 rounded-full border border-border bg-muted/40 px-2.5 py-0.5 font-mono text-xs">
                {isDeploying ? (
                  <Loader2 className="size-3 animate-spin text-primary" />
                ) : (
                  <span
                    className={cn(
                      "size-2 rounded-full",
                      activeStatusDotClass(isRunning)
                    )}
                  />
                )}
                <span className="font-medium text-foreground capitalize">
                  {isDeploying ? "Deploying via gRPC" : service.status}
                </span>
              </div>
              <span className="rounded border border-border/80 bg-muted/50 px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
                {specs.replicas} {specs.replicas > 1 ? "replicas" : "replica"}{" "}
                active
              </span>
            </div>

            {service && serviceStatusReason(service, nodes) && (
              <p className="mt-1.5 text-xs text-destructive">
                {serviceStatusReason(service, nodes)}
              </p>
            )}

            <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1.5 font-mono text-xs text-muted-foreground">
              {targetNode && (
                <div className="flex items-center gap-1.5 font-medium text-foreground">
                  <Flag
                    src={targetNode.location.flag}
                    alt={targetNode.location.country || targetNode.name}
                    title={
                      targetNode.location.country || targetNode.location.name
                    }
                    width={16}
                    height={11}
                    className="h-3 shrink-0 rounded-[1px]"
                  />
                  <Link
                    href={`/nodes/${targetNode.id}`}
                    className="transition-colors hover:text-primary hover:underline"
                  >
                    {targetNode.name}
                  </Link>
                  {(targetNode.publicIp || targetNode.ipAddress) && (
                    <span className="inline-flex items-center gap-1 rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                      <code className="text-foreground">
                        {targetNode.publicIp || targetNode.ipAddress}
                      </code>
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        onClick={handleCopyNodeIp}
                        className="size-4 shrink-0 p-0 text-muted-foreground hover:text-foreground"
                        title={copiedNodeIp ? "Copied Node IP" : "Copy Node IP"}
                        aria-label={
                          copiedNodeIp ? "Copied Node IP" : "Copy Node IP"
                        }
                      >
                        {copiedNodeIp ? (
                          <Check className="size-3 text-emerald-500" />
                        ) : (
                          <Copy className="size-3" />
                        )}
                      </Button>
                    </span>
                  )}
                </div>
              )}
              <span className="hidden sm:inline">•</span>
              <span className="flex items-center gap-1 text-emerald-500">
                <Radio className="size-3" />
                <span>Heartbeat: {targetNode?.lastHeartbeat || "unknown"}</span>
              </span>
              <span className="hidden sm:inline">•</span>
              <span className="flex items-center gap-1">
                <Clock className="size-3" />
                <span>Uptime: {targetNode?.uptime || "14d 06h"}</span>
              </span>
            </div>
          </div>
        </div>

        {/* Global Operational Action Buttons (Always Present, Terminal Button Removed) */}
        <div className="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
          <Button
            type="button"
            variant="outline"
            size="md"
            disabled={isRestarting || !isRunning}
            onClick={handleRestartService}
            className="gap-1.5 text-xs"
          >
            <RefreshCw
              className={cn("size-3.5", isRestarting && "animate-spin")}
            />
            <span>{restartSuccess ? "Restarted" : "Restart"}</span>
          </Button>

          <Button
            type="button"
            variant="outline"
            size="md"
            onClick={handleToggleState}
            className={cn(
              "gap-1.5 text-xs",
              isRunning
                ? "text-destructive hover:bg-destructive/10"
                : "text-emerald-500 hover:bg-emerald-500/10"
            )}
          >
            <span>{isRunning ? "Stop Service" : "Start Service"}</span>
          </Button>

          {isDeploying ? (
            <Button
              type="button"
              variant="destructive"
              size="md"
              onClick={() => cancelDeploy(service.id)}
              className="order-first col-span-2 gap-1.5 text-xs shadow-xs sm:order-none"
            >
              <Ban className="size-3.5" />
              <span>Cancel Deployment</span>
            </Button>
          ) : (
            <div
              className="relative order-first col-span-2 flex sm:order-none sm:inline-flex"
              ref={deployMenuRef}
            >
              <Button
                type="button"
                size="md"
                disabled={isDeploying || isStartingDeploy}
                onClick={() => void handleTriggerDeploy()}
                className="flex-1 gap-1.5 rounded-r-none text-xs sm:flex-none"
              >
                {isStartingDeploy ? (
                  <Loader2 className="size-3 animate-spin" />
                ) : (
                  <Play className="size-3 fill-current" />
                )}
                <span>{isStartingDeploy ? "Starting..." : "Deploy Now"}</span>
              </Button>
              <Button
                type="button"
                size="md"
                disabled={isDeploying || isStartingDeploy}
                onClick={() => setIsDeployMenuOpen((prev) => !prev)}
                className="rounded-l-none border-l border-primary-foreground/20 px-2 text-xs"
                aria-label="Deployment options"
                aria-expanded={isDeployMenuOpen}
              >
                <ChevronDown className="size-3.5" />
              </Button>

              {isDeployMenuOpen && (
                <div className="absolute top-full right-0 z-50 mt-1 w-56 animate-in rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-md fade-in-50 zoom-in-95">
                  <button
                    type="button"
                    disabled={isDeploying || isStartingDeploy}
                    onClick={() => {
                      setIsDeployMenuOpen(false)
                      void handleTriggerDeploy({ clearCache: true })
                    }}
                    className="flex w-full items-center gap-2 rounded px-2.5 py-1.5 text-left text-xs text-foreground transition-colors hover:bg-muted"
                  >
                    <Zap className="size-3.5 text-primary" />
                    <div className="flex flex-col">
                      <span className="font-medium">Rebuild (--no-cache)</span>
                      <span className="text-[10px] text-muted-foreground">
                        Purge layers and re-download
                      </span>
                    </div>
                  </button>

                  <button
                    type="button"
                    disabled={isDeploying || isStartingDeploy}
                    onClick={() => {
                      setIsDeployMenuOpen(false)
                      void handleTriggerDeploy({ simulateError: true })
                    }}
                    className="flex w-full items-center gap-2 rounded px-2.5 py-1.5 text-left text-xs text-rose-500 transition-colors hover:bg-rose-500/10"
                  >
                    <AlertTriangle className="size-3.5" />
                    <div className="flex flex-col">
                      <span className="font-medium">Simulate Build Error</span>
                      <span className="text-[10px] text-muted-foreground">
                        Test error detection & jump
                      </span>
                    </div>
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      </div>

      {/* Main Tabs Navigation Bar */}
      <div
        ref={tabBarRef}
        className="flex [scrollbar-width:none] overflow-x-auto border-b border-border text-xs [&::-webkit-scrollbar]:hidden"
      >
        {/* Tab 1: Overview */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.OVERVIEW)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.OVERVIEW
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.OVERVIEW && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <LayoutDashboard className="size-3.5" />
          <span>Overview</span>
        </button>

        {/* Tab 2: Deployments */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.DEPLOYMENTS)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.DEPLOYMENTS
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.DEPLOYMENTS && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <Rocket className="size-3.5" />
          <span>Deployments</span>
          {isDeploying && (
            <span className="size-2 animate-pulse rounded-full bg-primary" />
          )}
        </button>

        {/* Tab 3: Terminal */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.TERMINAL)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.TERMINAL
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.TERMINAL && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <Terminal className="size-3.5" />
          <span>Terminal</span>
          <span className="size-1.5 rounded-full bg-emerald-500" />
        </button>

        {/* Tab 4: Runtime Logs */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.LOGS)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.LOGS
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.LOGS && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <ScrollText className="size-3.5" />
          <span>Logs</span>
          {service.status === SERVICE_STATUS.RUNNING && (
            <span className="size-1.5 animate-pulse rounded-full bg-emerald-500" />
          )}
        </button>

        {/* Tab 5: Cron Jobs */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.CRONS)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.CRONS
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.CRONS && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <Clock className="size-3.5" />
          <span>Cron Jobs</span>
        </button>

        {/* Tab 5b: Volume Backups */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.VOLUME_BACKUPS)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.VOLUME_BACKUPS
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.VOLUME_BACKUPS && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <HardDrive className="size-3.5" />
          <span>Volume Backups</span>
        </button>

        {/* Tab 6: Compose Manifest (Only for Docker Compose services; Dockerfile tab removed) */}
        {service.type === SERVICE_TYPE.COMPOSE && (
          <button
            type="button"
            onClick={() => setActiveTab(SERVICE_DETAIL_TAB.CONFIG)}
            className={cn(
              "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
              currentTab === SERVICE_DETAIL_TAB.CONFIG
                ? "font-semibold text-primary"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            {currentTab === SERVICE_DETAIL_TAB.CONFIG && (
              <motion.div
                layoutId="service-detail-tab-indicator"
                className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
                transition={{ type: "spring", stiffness: 450, damping: 35 }}
              />
            )}
            <Boxes className="size-3.5" />
            <span>Docker Compose</span>
          </button>
        )}

        {/* Tab 7: Settings */}
        <button
          type="button"
          onClick={() => setActiveTab(SERVICE_DETAIL_TAB.SETTINGS)}
          className={cn(
            "relative flex items-center gap-2 px-4 py-2.5 font-medium whitespace-nowrap transition-colors",
            currentTab === SERVICE_DETAIL_TAB.SETTINGS
              ? "font-semibold text-primary"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {currentTab === SERVICE_DETAIL_TAB.SETTINGS && (
            <motion.div
              layoutId="service-detail-tab-indicator"
              className="absolute right-0 bottom-0 left-0 h-0.5 bg-primary"
              transition={{ type: "spring", stiffness: 450, damping: 35 }}
            />
          )}
          <Settings className="size-3.5" />
          <span>Service Settings</span>
        </button>
      </div>

      {/* Tab Content Rendering */}
      <motion.div
        key={currentTab}
        initial={{ opacity: 0, y: 6 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: "easeOut" }}
      >
        {/* View 1: Overview */}
        {currentTab === SERVICE_DETAIL_TAB.OVERVIEW && (
          <ServiceOverviewTab
            service={service}
            project={project}
            targetNode={targetNode}
            onNavigateTab={setActiveTab}
          />
        )}

        {/* View 2: Deployments */}
        {currentTab === SERVICE_DETAIL_TAB.DEPLOYMENTS && (
          <ServiceDeploymentsTab service={service} />
        )}

        {/* View 3: Container Terminal */}
        {currentTab === SERVICE_DETAIL_TAB.TERMINAL && (
          <ServiceTerminalTab service={service} />
        )}

        {/* View 4: Runtime Logs */}
        {currentTab === SERVICE_DETAIL_TAB.LOGS && (
          <ServiceLogsTab service={service} />
        )}

        {/* View 5: Scheduled Cron Jobs */}
        {currentTab === SERVICE_DETAIL_TAB.CRONS && (
          <ServiceCronsTab service={service} />
        )}

        {/* View 5b: Per-service Volume Backups */}
        {currentTab === SERVICE_DETAIL_TAB.VOLUME_BACKUPS && (
          <ServiceVolumeBackupsTab
            service={service}
            onNavigateSettings={() => setActiveTab(SERVICE_DETAIL_TAB.SETTINGS)}
          />
        )}

        {/* View 6: Docker Compose Manifest Editor (Only for compose services) */}
        {service.type === SERVICE_TYPE.COMPOSE &&
          currentTab === SERVICE_DETAIL_TAB.CONFIG && (
            <div className="space-y-4">
              <div className="flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
                <div className="text-xs text-muted-foreground">
                  <span>Target: </span>
                  <code className="font-mono text-foreground">
                    docker-compose.yml
                  </code>{" "}
                  (streamed via gRPC to remote agent)
                </div>
                <span className="font-mono text-xs text-muted-foreground">
                  {configContent.split("\n").length} lines
                </span>
              </div>

              {configError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-500"
                >
                  <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                  <span>{configError}</span>
                </div>
              )}

              <CodeEditor
                language="yaml"
                value={configContent}
                onChange={(val) => {
                  setConfigContent(val)
                  setConfigError(null)
                }}
                minHeight="min-h-[420px]"
                maxHeight="max-h-[600px]"
                showLineNumbers={true}
                showCopy={true}
                showSave={true}
                onSave={() => void handleSaveConfig()}
                isSaved={configSaved}
                title="docker-compose.yml"
                statusInfo="Live syntax highlighted"
              />
            </div>
          )}

        {/* View 7: Settings with Vertical Sub-Menu */}
        {currentTab === SERVICE_DETAIL_TAB.SETTINGS && (
          <ServiceSettingsView service={service} nodes={nodes} />
        )}
      </motion.div>
    </div>
  )
}
