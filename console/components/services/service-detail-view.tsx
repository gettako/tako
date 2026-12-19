"use client"

import * as React from "react"
import { useScrollActiveTab } from "@/hooks/use-scroll-active-tab"
import Link from "next/link"
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  ChevronDown,
  Copy,
  Layers,
  Loader2,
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
import { statusDotClass } from "@/lib/status"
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

  const tabs: { id: ServiceDetailTab; label: string }[] = [
    { id: SERVICE_DETAIL_TAB.OVERVIEW, label: "Overview" },
    { id: SERVICE_DETAIL_TAB.DEPLOYMENTS, label: "Deployments" },
    { id: SERVICE_DETAIL_TAB.TERMINAL, label: "Terminal" },
    { id: SERVICE_DETAIL_TAB.LOGS, label: "Logs" },
    { id: SERVICE_DETAIL_TAB.CRONS, label: "Cron Jobs" },
    { id: SERVICE_DETAIL_TAB.VOLUME_BACKUPS, label: "Volume Backups" },
    ...(service.type === SERVICE_TYPE.COMPOSE
      ? [{ id: SERVICE_DETAIL_TAB.CONFIG, label: "Docker Compose" }]
      : []),
    { id: SERVICE_DETAIL_TAB.SETTINGS, label: "Service Settings" },
  ]

  const typeLabel =
    service.type === SERVICE_TYPE.DOCKERFILE
      ? "Dockerfile"
      : service.type === SERVICE_TYPE.IMAGE
        ? "Container image"
        : "Docker Compose"
  const statusReason = serviceStatusReason(service, nodes)
  const nodeIp = targetNode?.publicIp || targetNode?.ipAddress

  return (
    <div className="tk-page space-y-6 pb-12">
      <header className="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h1 className="text-xl font-semibold tracking-tight break-all text-foreground">
              {service.name}
            </h1>
            <span className="inline-flex items-center gap-2 text-sm text-foreground">
              {isDeploying ? (
                <Loader2 className="size-3.5 animate-spin text-muted-foreground" />
              ) : (
                <span
                  className={cn(
                    "size-2 rounded-full",
                    statusDotClass(service.status)
                  )}
                />
              )}
              <span className="capitalize">
                {isDeploying ? "Deploying" : service.status}
              </span>
            </span>
          </div>

          <p className="mt-1 font-mono text-xs text-muted-foreground">
            {typeLabel}, {specs.replicas}{" "}
            {specs.replicas > 1 ? "replicas" : "replica"}
          </p>

          {statusReason && (
            <p className="mt-2 text-sm text-destructive">{statusReason}</p>
          )}

          {targetNode && (
            <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground">
              <span className="inline-flex items-center gap-1.5">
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
                  className="font-medium text-foreground hover:underline"
                >
                  {targetNode.name}
                </Link>
              </span>
              {nodeIp && (
                <button
                  type="button"
                  onClick={handleCopyNodeIp}
                  className="inline-flex items-center gap-1.5 rounded-sm py-1 font-mono text-xs hover:text-foreground"
                  title={copiedNodeIp ? "Copied node IP" : "Copy node IP"}
                  aria-label={copiedNodeIp ? "Copied node IP" : "Copy node IP"}
                >
                  <span>{nodeIp}</span>
                  {copiedNodeIp ? (
                    <Check className="size-3 text-emerald-500" />
                  ) : (
                    <Copy className="size-3" />
                  )}
                </button>
              )}
              <span className="font-mono text-xs">
                Heartbeat {targetNode.lastHeartbeat || "unknown"}
              </span>
              {targetNode.uptime && (
                <span className="font-mono text-xs">
                  Node up {targetNode.uptime}
                </span>
              )}
            </div>
          )}
        </div>

        <div className="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
          <Button
            type="button"
            variant="outline"
            disabled={isRestarting || !isRunning}
            onClick={handleRestartService}
            className="h-11 gap-1.5 text-sm sm:h-9"
          >
            <span>
              {isRestarting
                ? "Restarting..."
                : restartSuccess
                  ? "Restarted"
                  : "Restart"}
            </span>
          </Button>

          <Button
            type="button"
            variant="outline"
            onClick={handleToggleState}
            className={cn(
              "h-11 gap-1.5 text-sm sm:h-9",
              isRunning && "text-destructive hover:text-destructive"
            )}
          >
            <span>{isRunning ? "Stop Service" : "Start Service"}</span>
          </Button>

          {isDeploying ? (
            <Button
              type="button"
              variant="destructive"
              onClick={() => cancelDeploy(service.id)}
              className="order-first col-span-2 h-11 gap-1.5 text-sm sm:order-none sm:h-9"
            >
              <span>Cancel Deployment</span>
            </Button>
          ) : (
            <div
              className="relative order-first col-span-2 flex gap-px sm:order-none sm:inline-flex"
              ref={deployMenuRef}
            >
              <Button
                type="button"
                disabled={isStartingDeploy}
                onClick={() => void handleTriggerDeploy()}
                className="h-11 flex-1 gap-1.5 rounded-r-none text-sm sm:h-9 sm:flex-none"
              >
                <span>{isStartingDeploy ? "Starting..." : "Deploy Now"}</span>
              </Button>
              <Button
                type="button"
                disabled={isStartingDeploy}
                onClick={() => setIsDeployMenuOpen((prev) => !prev)}
                className="h-11 rounded-l-none px-3 sm:h-9 sm:px-2"
                aria-label="Deployment options"
                aria-expanded={isDeployMenuOpen}
              >
                <ChevronDown className="size-4" />
              </Button>

              {isDeployMenuOpen && (
                <div className="absolute top-full right-0 z-50 mt-1 w-56 rounded-md border border-border bg-popover p-1 text-popover-foreground">
                  <button
                    type="button"
                    disabled={isStartingDeploy}
                    title="Purge layers and re-download"
                    onClick={() => {
                      setIsDeployMenuOpen(false)
                      void handleTriggerDeploy({ clearCache: true })
                    }}
                    className="flex min-h-10 w-full items-center rounded-sm px-2.5 py-2 text-left text-sm text-foreground hover:bg-muted"
                  >
                    Rebuild (--no-cache)
                  </button>
                  <button
                    type="button"
                    disabled={isStartingDeploy}
                    title="Test error detection and jump"
                    onClick={() => {
                      setIsDeployMenuOpen(false)
                      void handleTriggerDeploy({ simulateError: true })
                    }}
                    className="flex min-h-10 w-full items-center rounded-sm px-2.5 py-2 text-left text-sm text-destructive hover:bg-muted"
                  >
                    Simulate Build Error
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
      </header>

      <div
        ref={tabBarRef}
        aria-label="Service sections"
        className="-mx-4 flex [scrollbar-width:none] overflow-x-auto border-b border-border px-4 sm:mx-0 sm:px-0 [&::-webkit-scrollbar]:hidden"
      >
        {tabs.map((tab) => {
          const active = currentTab === tab.id
          return (
            <button
              key={tab.id}
              type="button"
              aria-current={active ? "true" : undefined}
              onClick={() => setActiveTab(tab.id)}
              className={cn(
                "-mb-px flex min-h-11 items-center gap-2 border-b-2 px-3.5 text-sm whitespace-nowrap transition-colors first:pl-0 sm:min-h-10",
                active
                  ? "border-foreground font-semibold text-foreground"
                  : "border-transparent text-muted-foreground hover:text-foreground"
              )}
            >
              <span>{tab.label}</span>
              {tab.id === SERVICE_DETAIL_TAB.DEPLOYMENTS && isDeploying && (
                <span className="size-1.5 rounded-full bg-amber-500" />
              )}
            </button>
          )
        })}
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
