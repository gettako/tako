"use client"

import * as React from "react"
import { TabBar } from "@/components/ui/tab-bar"
import { useUrlParam } from "@/hooks/use-url-param"
import Link from "next/link"
import {
  ArrowLeftIcon,
  CheckIcon,
  CircleNotchIcon,
  CopyIcon,
  StackIcon,
  ArrowClockwiseIcon,
  PlayIcon,
  RocketLaunchIcon,
  LinkSimpleIcon,
  WrenchIcon,
  StopIcon,
} from "@phosphor-icons/react"

import { ActionsMenu, type Action } from "@/components/ui/actions-menu"
import { ServiceIcon } from "@/components/ui/service-icon"
import { Button } from "@/components/ui/button"
import { CodeEditor } from "@/components/ui/code-editor"
import { motion } from "motion/react"
import { EmptyState } from "@/components/ui/empty-state"
import { Flag } from "@/components/ui/flag"
import { ProxyAddressWarning } from "@/components/services/proxy-address-warning"
import { ServiceCronsTab } from "@/components/services/service-crons-tab"
import { ServiceDeploymentsTab } from "@/components/services/service-deployments-tab"
import { ServiceDomains } from "@/components/services/service-domains"
import { ServiceFuguTab } from "@/components/services/service-fugu-tab"
import { ServiceLogsTab } from "@/components/services/service-logs-tab"
import { MaintenanceLinksDialog } from "@/components/services/maintenance-links-dialog"
import { ServiceOverviewTab } from "@/components/services/service-overview-tab"
import { ServiceSettingsView } from "@/components/services/service-settings-view"
import { ServiceTerminalTab } from "@/components/services/service-terminal-tab"
import { ServiceVolumeBackupsTab } from "@/components/services/service-volume-backups-tab"
import { serviceStatusReason } from "@/lib/service-status"
import { usePlatformData } from "@/context/platform-data-context"
import { useServiceFugu } from "@/hooks/use-fugu"
import { statusDotClass } from "@/lib/status"
import { copyToClipboard } from "@/lib/clipboard"
import { confirmAction, confirmRestart } from "@/lib/confirm"
import { failureMessage } from "@/lib/failure"
import { domainsNotRouted, nodeRouting } from "@/lib/ingress"
import { isAdminRole } from "@/lib/roles"
import { describeProtection, FUGU_PROFILES } from "@/lib/fugu"
import { checkYaml } from "@/services/yaml.service"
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
  FUGU: "fugu",
  SETTINGS: "settings",
} as const

type ServiceDetailTab =
  (typeof SERVICE_DETAIL_TAB)[keyof typeof SERVICE_DETAIL_TAB]

const TAB_IDS = Object.values(SERVICE_DETAIL_TAB)

const EXTERNAL_TABS: ServiceDetailTab[] = [
  SERVICE_DETAIL_TAB.OVERVIEW,
  SERVICE_DETAIL_TAB.FUGU,
  SERVICE_DETAIL_TAB.SETTINGS,
]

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
    triggerDeploy,
    activeDeployingId,
    updateService,
    currentUser,
  } = usePlatformData()

  const service = services.find((s) => s.id === serviceId)
  const project = projects.find((p) => p.id === projectId)
  const targetNode = nodes.find((n) => n.id === service?.targetNodeId)

  const [activeTab, setActiveTab] = useUrlParam("tab", TAB_IDS, "section")

  // Code editor state
  const remoteConfigContent =
    (service?.type === SERVICE_TYPE.DOCKERFILE
      ? service.dockerfileContent
      : service?.composeContent) || ""
  const [configContent, setConfigContent] = React.useState(remoteConfigContent)
  const configSource = `${service?.id}:${remoteConfigContent}`
  const [shownSource, setShownSource] = React.useState(configSource)
  if (configSource !== shownSource) {
    setShownSource(configSource)
    setConfigContent(remoteConfigContent)
  }
  const [configSaved, setConfigSaved] = React.useState(false)
  const [configError, setConfigError] = React.useState<string | null>(null)
  const [isSavingConfig, setIsSavingConfig] = React.useState(false)
  const [isRestarting, setIsRestarting] = React.useState(false)
  const [restartSuccess, setRestartSuccess] = React.useState(false)
  const [isSwitchingMaintenance, setIsSwitchingMaintenance] =
    React.useState(false)
  const [showMaintenanceLinks, setShowMaintenanceLinks] = React.useState(false)
  const [actionError, setActionError] = React.useState<string | null>(null)
  const [isStartingDeploy, setIsStartingDeploy] = React.useState(false)
  const [copiedNodeIp, setCopiedNodeIp] = React.useState(false)

  const handleCopyNodeIp = async (e: React.MouseEvent) => {
    e.stopPropagation()
    e.preventDefault()
    const ip = targetNode?.publicIp || targetNode?.ipAddress
    if (ip && (await copyToClipboard(ip))) {
      setCopiedNodeIp(true)
      setTimeout(() => setCopiedNodeIp(false), 2000)
    }
  }

  // A database has no web requests to check.
  const canUseFugu = Boolean(service && !service.databaseType)
  const { data: fugu, dataUpdatedAt } = useServiceFugu(serviceId, canUseFugu)
  const fuguInUse = fugu && fugu.mode !== "off"
  const noIngress = nodeRouting(targetNode) === "none"
  const fuguTrouble =
    fuguInUse &&
    (noIngress
      ? "Fugu is not active, because this node has no Traefik."
      : !fugu.node.applying &&
        describeProtection(fugu, new Date(dataUpdatedAt)))
  // Fugu is optional: without it on the node, only a service that was set up for it shows the tab.
  const showFugu =
    canUseFugu &&
    (fugu
      ? (fugu.node.installed && !noIngress) || fuguInUse
      : activeTab === SERVICE_DETAIL_TAB.FUGU)

  // Derive active tab to prevent invalid config tab state on Dockerfile services
  const currentTab =
    (service?.type !== SERVICE_TYPE.COMPOSE &&
      activeTab === SERVICE_DETAIL_TAB.CONFIG) ||
    (!showFugu && activeTab === SERVICE_DETAIL_TAB.FUGU) ||
    (service?.type === SERVICE_TYPE.EXTERNAL &&
      !EXTERNAL_TABS.includes(activeTab))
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
            <ArrowLeftIcon className="size-3.5" />
            <span>Back to Project Services</span>
          </Link>
        </div>
        <EmptyState
          icon={StackIcon}
          title="Service not found"
          description="The requested service could not be located or may have been removed."
          actionLabel="Return to Projects"
          onAction={() => window.location.assign(`/projects/${projectId}`)}
        />
      </div>
    )
  }

  // Tako does not run it, so there is nothing to deploy, restart or stop.
  const isExternal = service.type === SERVICE_TYPE.EXTERNAL
  const isDeploying =
    activeDeployingId === service.id ||
    service.status === SERVICE_STATUS.DEPLOYING
  const isRunning =
    service.status === SERVICE_STATUS.RUNNING ||
    service.status === SERVICE_STATUS.MAINTENANCE
  // Before the first deploy there is nothing to start, stop or restart.
  const hasContainers = service.status !== SERVICE_STATUS.NOT_DEPLOYED

  const handleTriggerDeploy = async () => {
    if (isDeploying || isStartingDeploy) return
    setActionError(null)
    setIsStartingDeploy(true)
    try {
      await triggerDeploy(service.id)
    } catch (err) {
      setActionError(failureMessage(`deploy ${service.name}`, err))
    } finally {
      setIsStartingDeploy(false)
    }
  }

  const runAction = async (action: "restart" | "stop" | "start") => {
    setActionError(null)
    try {
      await updateService(service.id, { action })
      return true
    } catch (err) {
      setActionError(failureMessage(`${action} ${service.name}`, err))
      return false
    }
  }

  const handleRestartService = async () => {
    if (!(await confirmRestart(service.name))) return
    setIsRestarting(true)
    try {
      if (!(await runAction("restart"))) return
      setRestartSuccess(true)
    } finally {
      setIsRestarting(false)
      setTimeout(() => setRestartSuccess(false), 3000)
    }
  }

  const handleToggleState = async () => {
    if (
      isRunning &&
      !(await confirmAction({
        title: `Stop ${service.name}?`,
        description:
          "It does not answer until you start it again. Its data stays.",
        label: "Stop Service",
        destructive: true,
      }))
    )
      return
    await runAction(isRunning ? "stop" : "start")
  }

  const handleToggleMaintenance = async () => {
    const enabled = !service.maintenanceMode
    if (
      enabled &&
      !(await confirmAction({
        title: `Put ${service.name} into maintenance?`,
        description: `Visitors get a 503 error until you end maintenance. ${isExternal ? "The service itself" : "The containers"} keep${isExternal ? "s" : ""} running.`,
        label: "Start Maintenance",
      }))
    )
      return
    setActionError(null)
    setIsSwitchingMaintenance(true)
    try {
      await updateService(service.id, { maintenanceMode: enabled })
      if (!enabled) setShowMaintenanceLinks(false)
    } catch (err) {
      setActionError(
        failureMessage(
          `${enabled ? "start" : "end"} maintenance of ${service.name}`,
          err
        )
      )
    } finally {
      setIsSwitchingMaintenance(false)
    }
  }

  const specs = service.resourceSpecs

  // A compose service keeps the path of its compose file in dockerfileContent.
  const composePath = service.dockerfileContent?.trim()
  const hasStoredCompose = Boolean(service.composeContent.trim())
  const composeSource = !service.gitRepo
    ? "Stored compose content"
    : hasStoredCompose
      ? "Deploys use this file, not the one in the repository"
      : `Compose file: ${composePath || "auto-detected in the repository"}`
  // With the file in the repository there is nothing to edit here. The settings link to the tab
  // for a repository that has none.
  const showCompose =
    service.type === SERVICE_TYPE.COMPOSE &&
    (!service.gitRepo ||
      hasStoredCompose ||
      currentTab === SERVICE_DETAIL_TAB.CONFIG)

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
    ...(isExternal
      ? []
      : [
          { id: SERVICE_DETAIL_TAB.DEPLOYMENTS, label: "Deployments" },
          { id: SERVICE_DETAIL_TAB.LOGS, label: "Logs" },
          { id: SERVICE_DETAIL_TAB.TERMINAL, label: "Terminal" },
          { id: SERVICE_DETAIL_TAB.CRONS, label: "Cron Jobs" },
          { id: SERVICE_DETAIL_TAB.VOLUME_BACKUPS, label: "Volume Backups" },
        ]),
    ...(showCompose
      ? [{ id: SERVICE_DETAIL_TAB.CONFIG, label: "Docker Compose" }]
      : []),
    ...(showFugu ? [{ id: SERVICE_DETAIL_TAB.FUGU, label: "Fugu" }] : []),
    { id: SERVICE_DETAIL_TAB.SETTINGS, label: "Service Settings" },
  ]

  const canManageMaintenanceLinks =
    isRunning &&
    service.maintenanceMode &&
    !service.databaseType &&
    isAdminRole(currentUser.role)
  const actions: Action[] = []
  if (hasContainers && canManageMaintenanceLinks) {
    actions.push({
      label: "Maintenance Links",
      icon: LinkSimpleIcon,
      onClick: () => setShowMaintenanceLinks(true),
    })
  }
  if (hasContainers && (!service.databaseType || service.maintenanceMode)) {
    actions.push({
      label: service.maintenanceMode ? "End Maintenance" : "Start Maintenance",
      icon: WrenchIcon,
      disabled: isSwitchingMaintenance,
      onClick: () => void handleToggleMaintenance(),
    })
  }
  if (hasContainers && isRunning && !isExternal) {
    actions.push({
      label: "Stop Service",
      icon: StopIcon,
      onClick: () => void handleToggleState(),
      destructive: true,
    })
  }

  const typeLabel =
    service.type === SERVICE_TYPE.DOCKERFILE
      ? "Dockerfile"
      : service.type === SERVICE_TYPE.IMAGE
        ? "Container image"
        : "Docker Compose"
  const statusReason = serviceStatusReason(service, nodes)
  const nodeIp = targetNode?.publicIp || targetNode?.ipAddress

  return (
    <div className="space-y-6 pb-12">
      <header className="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <ServiceIcon service={service} className="size-6" />
            <h1 className="text-xl leading-7 font-bold break-all text-foreground">
              {service.name}
            </h1>
            <span className="inline-flex items-center gap-2 text-sm text-foreground">
              {isDeploying ? (
                <CircleNotchIcon className="size-3.5 animate-spin text-muted-foreground" />
              ) : (
                <span
                  className={cn("size-2", statusDotClass(service.status))}
                />
              )}
              <span className="capitalize">
                {isDeploying ? "Deploying" : service.status}
              </span>
            </span>
          </div>

          <ServiceDomains
            domains={service.domains ?? []}
            routed={!domainsNotRouted(targetNode)}
          />

          <p className="mt-1 font-mono text-xs text-muted-foreground">
            {isExternal
              ? `Runs outside Tako, at ${service.upstream}`
              : `${typeLabel}, ${specs.replicas} ${specs.replicas > 1 ? "replicas" : "replica"}`}
          </p>

          {statusReason && (
            <p className="mt-2 text-sm text-destructive">{statusReason}</p>
          )}

          {fuguInUse &&
            !noIngress &&
            currentTab === SERVICE_DETAIL_TAB.OVERVIEW && (
              <p className="mt-2 text-xs text-muted-foreground">
                <Link
                  href="?tab=fugu&section=settings"
                  className="tk-hit underline underline-offset-4"
                >
                  Fugu {FUGU_PROFILES[fugu.profile].label}
                </Link>
                {" · "}
                {FUGU_PROFILES[fugu.profile].hint}
              </p>
            )}

          {fugu?.mode === "block" &&
            fugu.ban &&
            currentTab === SERVICE_DETAIL_TAB.OVERVIEW && (
              <div className="mt-2 empty:hidden">
                <ProxyAddressWarning service={service} kind="fugu" />
              </div>
            )}

          {targetNode && fuguTrouble && (
            <p className="mt-2 text-sm text-destructive">
              {fuguTrouble}{" "}
              <Link
                href={`/nodes/${targetNode.id}${noIngress ? "" : "?tab=fugu"}`}
                className="tk-hit underline underline-offset-4"
              >
                Open {noIngress ? "" : "Fugu on "}
                {targetNode.name}
              </Link>
            </p>
          )}

          {actionError && (
            <p role="alert" className="mt-2 text-sm text-destructive">
              {actionError}
            </p>
          )}

          {targetNode && (
            <div className="tk-dotted mt-3 gap-y-1 text-sm text-muted-foreground">
              <span className="inline-flex items-center gap-1.5">
                <Flag
                  src={targetNode.location.flag}
                  alt={targetNode.location.country || targetNode.name}
                  title={
                    targetNode.location.country || targetNode.location.name
                  }
                  width={16}
                  height={11}
                  className="h-3 shrink-0"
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
                  className="tk-hit inline-flex items-center gap-1.5 py-1 font-mono text-xs hover:text-foreground"
                  title={copiedNodeIp ? "Copied Node IP" : "Copy Node IP"}
                  aria-label={copiedNodeIp ? "Copied Node IP" : "Copy Node IP"}
                >
                  <span>{nodeIp}</span>
                  {copiedNodeIp ? (
                    <CheckIcon className="size-3 text-emerald-500" />
                  ) : (
                    <CopyIcon className="size-3" />
                  )}
                </button>
              )}
              <span className="font-mono text-xs max-sm:hidden">
                Heartbeat {targetNode.lastHeartbeat || "unknown"}
              </span>
              {targetNode.uptime && (
                <span className="font-mono text-xs max-sm:hidden">
                  Node up {targetNode.uptime}
                </span>
              )}
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2 sm:gap-4">
          {hasContainers && !isExternal && (
            <Button
              type="button"
              variant="outline"
              disabled={isRestarting}
              onClick={
                isRunning
                  ? () => void handleRestartService()
                  : () => void handleToggleState()
              }
            >
              {isRestarting ? (
                <CircleNotchIcon className="animate-spin" />
              ) : isRunning ? (
                <ArrowClockwiseIcon />
              ) : (
                <PlayIcon />
              )}
              {isRunning
                ? isRestarting
                  ? "Restarting..."
                  : restartSuccess
                    ? "Restarted"
                    : "Restart"
                : "Start Service"}
            </Button>
          )}

          {!isExternal && (
            <Button
              type="button"
              disabled={isDeploying || isStartingDeploy}
              onClick={() => void handleTriggerDeploy()}
              className="max-sm:flex-1"
            >
              {isDeploying || isStartingDeploy ? (
                <CircleNotchIcon className="animate-spin" />
              ) : (
                <RocketLaunchIcon />
              )}
              {isDeploying
                ? "Deploying..."
                : isStartingDeploy
                  ? "Starting..."
                  : "Deploy Now"}
            </Button>
          )}

          {actions.length > 0 && <ActionsMenu inHeader actions={actions} />}
        </div>
      </header>

      {canManageMaintenanceLinks && showMaintenanceLinks && (
        <MaintenanceLinksDialog
          key={service.id}
          service={service}
          onClose={() => setShowMaintenanceLinks(false)}
        />
      )}

      <TabBar
        label="Service sections"
        value={currentTab}
        onChange={setActiveTab}
        tabs={tabs.map((tab) => ({
          ...tab,
          extra: tab.id === SERVICE_DETAIL_TAB.DEPLOYMENTS && isDeploying && (
            <span className="size-1.5 bg-amber-500" />
          ),
        }))}
      />

      {/* Tab Content Rendering */}
      <motion.div
        key={currentTab}
        initial={{ opacity: 0, y: 4 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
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

        {currentTab === SERVICE_DETAIL_TAB.FUGU && (
          <ServiceFuguTab service={service} />
        )}

        {/* View 6: Docker Compose Manifest Editor (Only for compose services) */}
        {service.type === SERVICE_TYPE.COMPOSE &&
          currentTab === SERVICE_DETAIL_TAB.CONFIG && (
            <div className="space-y-4">
              <div className="flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
                <div className="text-xs text-muted-foreground">
                  {composeSource}
                </div>
                <span className="font-mono text-xs text-muted-foreground">
                  {configContent.split("\n").length} lines
                </span>
              </div>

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
                onValidate={() =>
                  checkYaml({ kind: "compose", content: configContent })
                }
                error={configError}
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
