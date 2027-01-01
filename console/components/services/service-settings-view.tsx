"use client"

import * as React from "react"
import Link from "next/link"
import {
  ArchiveIcon,
  ArrowsClockwiseIcon,
  CheckIcon,
  CircleNotchIcon,
  CloudIcon,
  CpuIcon,
  DatabaseIcon,
  FloppyDiskIcon,
  GlobeIcon,
  HardDrivesIcon,
  KeyIcon,
  LightningIcon,
  PencilSimpleIcon,
  PlusIcon,
  ShieldCheckIcon,
  ShieldSlashIcon,
  TrashIcon,
  WarningIcon,
} from "@phosphor-icons/react"
import { DeployKey } from "@/components/services/deploy-key"
import { isSshRepository } from "@/lib/git"
import { z } from "zod"
import { motion } from "motion/react"

import {
  ServiceSettingsTabs,
  serviceSettingsTabs,
} from "@/components/services/service-settings-tabs"
import { Checkbox } from "@/components/ui/checkbox"
import { formatRelativeTime } from "@/lib/adapters"
import { Button } from "@/components/ui/button"
import { Segmented } from "@/components/ui/segmented"
import { CodeEditor } from "@/components/ui/code-editor"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldError,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { ServiceBackupHistory } from "@/components/services/service-backup-history"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { DomainAuthDialog } from "@/components/services/domain-auth-dialog"
import { RateLimitPanel } from "@/components/services/rate-limit-panel"
import { ExternalServiceSettings } from "@/components/services/external-service-settings"
import { MoveNodeDialog } from "@/components/services/move-node-dialog"
import { MoveServiceDialog } from "@/components/services/move-service-dialog"
import { PasteEnvDialog } from "@/components/services/paste-env-dialog"
import { ServiceIconSettings } from "@/components/services/service-icon-settings"
import { ServiceOperatorNotes } from "@/components/services/service-operator-notes"
import { useUpdateServiceEnvVars } from "@/hooks/use-env"
import {
  editEnvRow,
  formatRawEnv,
  normalizeEnvVarsPayload,
  parseDotenv,
  setEnvRowSecret,
  type EnvRow,
} from "@/services/env.service"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
import { Switch } from "@/components/ui/switch"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useServiceBackups,
  useSaveServiceBackups,
  useTriggerServiceBackup,
  useTestServiceHealthCheck,
} from "@/hooks/use-services"
import {
  formatWatchPathsInput,
  parseWatchPathsInput,
} from "@/services/services.service"
import { useUrlParam } from "@/hooks/use-url-param"
import { isAdminRole } from "@/lib/roles"
import { useZodForm } from "@/hooks/use-zod-form"
import { CERTIFICATE_TONE_CLASS, describeCertificate } from "@/lib/certificate"
import { getServiceContainers, resolveDomainContainer } from "@/lib/container"
import {
  checkDomainDns,
  type DomainDnsResult,
} from "@/services/services.service"
import {
  describeDomainDns,
  domainEntryPoint,
  domainInternalPath,
  domainUrl,
  normalizeHost,
  normalizePath,
} from "@/lib/domain"
import {
  blocksNewDomains,
  domainsNotRouted,
  NO_INGRESS_REASON,
} from "@/lib/ingress"
import { EDGE_ENTRYPOINTS, getEdgeEntryPoint } from "@/lib/edge"
import { isPrivateIp } from "@/lib/ip"
import { isValidHostname } from "@/lib/validation"
import { validatePortMapping } from "@/lib/ports"
import { normalizeServiceVolumes, validateServiceVolume } from "@/lib/volumes"
import {
  ClusterNode,
  ProjectService,
  SERVICE_STATUS,
  SERVICE_TYPE,
  ServiceBackupConfig,
  ServiceDomain,
  ServiceResourceSpecs,
  type ServiceVolume,
  DeployTrigger,
} from "@/types/platform"
import { failureMessage } from "@/lib/failure"
import { DeleteServiceDialog } from "@/components/services/delete-service-dialog"
import { confirmAction } from "@/lib/confirm"
import { cn } from "@/lib/utils"

interface ServiceSettingsViewProps {
  service: ProjectService
  nodes: ClusterNode[]
}

const PROTOCOL_OPTIONS: SelectOption[] = [
  { value: "tcp", label: "TCP" },
  { value: "udp", label: "UDP" },
]

const EDGE_ENTRYPOINT_OPTIONS: SelectOption[] = EDGE_ENTRYPOINTS.map(
  (entryPoint) => ({
    value: entryPoint.name,
    label: entryPoint.name,
    description: entryPoint.description,
    badge: entryPoint.tls ? "TLS" : "HTTP",
  })
)

const domainRouteSchema = z.object({
  domain: z
    .string()
    .trim()
    .min(1, "Domain name is required.")
    .refine((value) => {
      const host = normalizeHost(value)
      if (!host) return false
      return isValidHostname(host.split(":")[0])
    }, "Enter a valid domain name."),
  path: z
    .string()
    .trim()
    .min(1, "Public path is required.")
    .refine((value) => !/\s/.test(value), "Path cannot contain spaces.")
    .refine(
      (value) => !value.includes(".."),
      "Path cannot contain parent directory segments."
    ),
  internalPath: z
    .string()
    .trim()
    .min(1, "Internal path is required.")
    .refine((value) => !/\s/.test(value), "Path cannot contain spaces.")
    .refine(
      (value) => !value.includes(".."),
      "Path cannot contain parent directory segments."
    ),
  container: z.string().trim().min(1, "Select a target container."),
  port: z.string().trim().min(1, "Select a target port."),
  entryPoint: z.string().trim().min(1, "Select an entry point."),
})

const BACKUP_RUN_LABEL: Record<string, string> = {
  completed: "Done",
  local_only: "Done, local only",
  failed: "Failed",
}

function lastBackupRun(plan: ServiceBackupConfig): string {
  if (!plan.lastBackupStatus) return "Never run"
  const status =
    BACKUP_RUN_LABEL[plan.lastBackupStatus] ?? plan.lastBackupStatus
  return `${status}, ${formatRelativeTime(plan.lastBackupAt).toLowerCase()}`
}

export function ServiceSettingsView({
  service,
  nodes,
}: ServiceSettingsViewProps) {
  const {
    updateService,
    settings,
    registries = [],
    activeDeployingId,
    currentUser,
    refresh,
  } = usePlatformData()
  const updateEnvMutation = useUpdateServiceEnvVars(service.id)
  const isServiceDeploying =
    activeDeployingId === service.id ||
    service.status === SERVICE_STATUS.DEPLOYING

  const serviceContainers = getServiceContainers(service)
  const mainContainer =
    serviceContainers.find((container) => container.isMain) ??
    serviceContainers[0]
  const mainContainerPort = mainContainer?.ports[0]

  const [section, setActiveSection] = useUrlParam("section", [
    ...serviceSettingsTabs(service.type).map((tab) => tab.id),
    "networking",
    "volumes",
  ] as const)
  const activeSection =
    section === "networking"
      ? "domains"
      : section === "volumes"
        ? "env"
        : section
  const [saveSuccess, setSaveSuccess] = React.useState<string | null>(null)

  // General state. Slug, description, assigned node, and restart policy are not
  // editable here: the backend PATCH does not accept them.
  const [name, setName] = React.useState(service.name)
  const [gitBranch, setGitBranch] = React.useState(service.gitBranch)
  const isExternal = service.type === SERVICE_TYPE.EXTERNAL
  const isComposeService = service.type === SERVICE_TYPE.COMPOSE
  const [gitRepo, setGitRepo] = React.useState(service.gitRepo ?? "")
  // A compose service keeps the path of its compose file in the repository here.
  const [composePath, setComposePath] = React.useState(
    service.dockerfileContent ?? ""
  )
  const lastComposeFile = service.lastDeployment.rawLogs?.match(
    /Using (\S+) from the repository/
  )?.[1]
  const [registryId, setRegistryId] = React.useState(service.registryId || "")
  const [triggerType, setTriggerType] = React.useState<DeployTrigger>(
    service.triggerType ?? "push"
  )
  const [watchPathsText, setWatchPathsText] = React.useState(() =>
    formatWatchPathsInput(service.watchPaths)
  )
  const [tagPattern, setTagPattern] = React.useState(service.tagPattern || "")
  const notDeployed = service.status === SERVICE_STATUS.NOT_DEPLOYED
  const [targetNodeId, setTargetNodeId] = React.useState(service.targetNodeId)
  const [generalSaveError, setGeneralSaveError] = React.useState<string | null>(
    null
  )
  const [isSavingGeneral, setIsSavingGeneral] = React.useState(false)

  // Domains state
  const [domains, setDomains] = React.useState<ServiceDomain[]>(
    () => service.domains || []
  )
  const [newDomainInput, setNewDomainInput] = React.useState("")
  const [newDomainPath, setNewDomainPath] = React.useState("/")
  const [newDomainInternalPath, setNewDomainInternalPath] = React.useState("/")
  const [newDomainContainer, setNewDomainContainer] = React.useState(
    mainContainer?.name ?? ""
  )
  const [newDomainPort, setNewDomainPort] = React.useState(
    String(mainContainerPort?.port ?? 443)
  )
  const [newDomainEntryPoint, setNewDomainEntryPoint] = React.useState("")
  const {
    errors: domainErrors,
    validate: validateDomain,
    clearError: clearDomainError,
    setErrors: setDomainErrors,
  } = useZodForm(domainRouteSchema)
  const [addDomainDialogOpen, setAddDomainDialogOpen] = React.useState(false)
  const [domainDns, setDomainDns] = React.useState<{
    domain: string
    dns: DomainDnsResult
  } | null>(null)
  const [domainWarning, setDomainWarning] = React.useState<string | null>(null)
  const [authDomain, setAuthDomain] = React.useState<string | null>(null)
  // Read from the server's copy: the local list is only updated by edits made here.
  const savedDomain = (domain: string) =>
    service.domains?.find((d) => d.domain === domain)
  const domainAuthUsers = (domain: string) =>
    savedDomain(domain)?.authUsers ?? []
  const [domainDeleteError, setDomainDeleteError] = React.useState<
    string | null
  >(null)

  const selectedDomainContainer =
    serviceContainers.find(
      (container) => container.name === newDomainContainer
    ) ?? mainContainer
  const selectedDomainPorts = selectedDomainContainer?.ports ?? []
  // A container without declared ports (common for Compose services) takes a typed port.
  const manualPortNumber = Number(newDomainPort)
  const selectedDomainPort =
    selectedDomainPorts.length === 0
      ? Number.isInteger(manualPortNumber) &&
        manualPortNumber > 0 &&
        manualPortNumber <= 65535
        ? { port: manualPortNumber, protocol: "tcp" as const }
        : undefined
      : (selectedDomainPorts.find(
          (port) => String(port.port) === newDomainPort
        ) ?? selectedDomainPorts[0])
  const selectedEdgeEntryPoint = getEdgeEntryPoint(newDomainEntryPoint)
  const newDomainHttps = selectedEdgeEntryPoint?.tls ?? false

  const domainContainerOptions: SelectOption[] = serviceContainers.map(
    (container) => ({
      value: container.name,
      label: container.name,
      description: `${container.ports.length} exposed port${container.ports.length === 1 ? "" : "s"}`,
      badge: container.isMain ? "main" : undefined,
    })
  )

  const domainPortOptions: SelectOption[] = selectedDomainPorts.map((port) => ({
    value: String(port.port),
    label: `${port.port} / ${port.protocol}`,
    description: port.name ? `${port.name} listener` : undefined,
  }))

  // Specs state (CPU & RAM)
  const [specs, setSpecs] = React.useState<ServiceResourceSpecs>(
    service.resourceSpecs
  )
  const [specsSaveError, setSpecsSaveError] = React.useState<string | null>(
    null
  )

  // Env vars state
  const [envMode, setEnvMode] = React.useState<"kv" | "raw">("kv")
  const [envVars, setEnvVars] = React.useState<EnvRow[]>(service.envVars || [])
  const [envRawText, setEnvRawText] = React.useState(() =>
    formatRawEnv(service.envVars || [])
  )
  const [pasteOpen, setPasteOpen] = React.useState(false)
  const [envSaveError, setEnvSaveError] = React.useState<string | null>(null)
  const isSavingEnvRef = React.useRef(false)

  // Persistent volumes state
  const [volumes, setVolumes] = React.useState<ServiceVolume[]>(
    () => service.volumes || []
  )
  const [volumesError, setVolumesError] = React.useState<string | null>(null)
  const [isSavingVolumes, setIsSavingVolumes] = React.useState(false)

  // Networking state
  const [portMappings, setPortMappings] = React.useState(
    service.portMappings || []
  )
  const [containerPort, setContainerPort] = React.useState(
    String(service.containerPort ?? 80)
  )
  const [containerPortError, setContainerPortError] = React.useState<
    string | null
  >(null)
  const [newHostPort, setNewHostPort] = React.useState("")
  const [newContainerPort, setNewContainerPort] = React.useState("")
  const [newProtocol, setNewProtocol] = React.useState<"tcp" | "udp">("tcp")
  const [newHostIp, setNewHostIp] = React.useState("")
  const [portError, setPortError] = React.useState<string | null>(null)

  // Health checks state
  const [healthEnabled, setHealthEnabled] = React.useState(
    service.healthCheck?.enabled ?? true
  )
  const [healthPath, setHealthPath] = React.useState(
    service.healthCheck?.path || "/healthz"
  )
  const [healthPort, setHealthPort] = React.useState(
    service.healthCheck?.port?.toString() ||
      service.portMappings[0]?.container?.toString() ||
      "8443"
  )
  const [healthInterval, setHealthInterval] = React.useState(
    service.healthCheck?.intervalSec?.toString() || "10"
  )
  const [healthTimeout, setHealthTimeout] = React.useState(
    service.healthCheck?.timeoutSec?.toString() || "3"
  )
  const [healthRetries, setHealthRetries] = React.useState(
    service.healthCheck?.retries?.toString() || "3"
  )
  const [healthSaveError, setHealthSaveError] = React.useState<string | null>(
    null
  )
  const [testingHealth, setTestingHealth] = React.useState(false)
  const [healthTestResult, setHealthTestResult] = React.useState<{
    ok: boolean
    message: string
  } | null>(null)

  // Service Backup state (Multi-backup plans)
  const backupsQuery = useServiceBackups(service.id)
  const { data: initialBackupConfigs, isLoading: backupLoading } = backupsQuery
  const saveBackupsMutation = useSaveServiceBackups(service.id)
  const triggerBackupMutation = useTriggerServiceBackup(service.id)
  const testHealthMutation = useTestServiceHealthCheck(service.id)

  const backupConfigs = initialBackupConfigs ?? []
  const backupSaving = saveBackupsMutation.isPending
  const [triggeringBackupId, setTriggeringBackupId] = React.useState<
    string | null
  >(null)
  const [backupMessage, setBackupMessage] = React.useState<{
    tone: "success" | "neutral" | "error"
    text: string
  } | null>(null)
  const [backupPlanError, setBackupPlanError] = React.useState<string | null>(
    null
  )

  // Backup Modal state (Create / Edit)
  const [backupModalOpen, setBackupModalOpen] = React.useState(false)
  const [editingPlan, setEditingPlan] =
    React.useState<ServiceBackupConfig | null>(null)

  // Delete dialog state
  const [deleteDialogOpen, setDeleteDialogOpen] = React.useState(false)
  const [moveDialogOpen, setMoveDialogOpen] = React.useState(false)
  const [moveNodeDialogOpen, setMoveNodeDialogOpen] = React.useState(false)

  const triggerFeedback = (section: string) => {
    setSaveSuccess(section)
    setTimeout(() => setSaveSuccess(null), 2500)
  }

  const targetNode = nodes.find((n) => n.id === service.targetNodeId)

  // Handle saving General settings
  const handleSaveGeneral = async () => {
    if (isSavingGeneral) return
    setGeneralSaveError(null)
    setIsSavingGeneral(true)
    const parsedWatchPaths = parseWatchPathsInput(watchPathsText)
    const cleanedTagPattern = tagPattern.trim()
    try {
      await updateService(service.id, {
        name,
        gitBranch,
        ...(isComposeService
          ? { gitRepo, dockerfileContent: composePath.trim() }
          : {}),
        registryId,
        triggerType,
        watchPaths: parsedWatchPaths,
        tagPattern: cleanedTagPattern,
        ...(notDeployed ? { nodeId: targetNodeId } : {}),
      })
      triggerFeedback("general")
    } catch (err) {
      setGeneralSaveError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save service settings."
      )
    } finally {
      setIsSavingGeneral(false)
    }
  }

  const resetNewDomainForm = () => {
    setNewDomainInput("")
    setNewDomainPath("/")
    setNewDomainInternalPath("/")
    setNewDomainContainer(mainContainer?.name ?? "")
    setNewDomainPort(String(mainContainerPort?.port ?? 443))
    setNewDomainEntryPoint("")
    setDomainErrors({})
  }

  // Handle adding custom domain
  const handleAddDomain = async () => {
    const valid = validateDomain({
      domain: newDomainInput,
      path: newDomainPath,
      internalPath: newDomainInternalPath,
      container: newDomainContainer,
      port: newDomainPort,
      entryPoint: newDomainEntryPoint,
    })
    if (!valid) return

    const host = normalizeHost(newDomainInput)
    if (!selectedDomainPort) {
      setDomainErrors({ port: "Enter a port between 1 and 65535." })
      return
    }
    if (!host || !selectedDomainContainer || !selectedEdgeEntryPoint) {
      return
    }

    const path = normalizePath(newDomainPath)
    const internalPath = normalizePath(newDomainInternalPath)

    const newDom: ServiceDomain = {
      id: `dom-${Date.now().toString(36)}`,
      domain: host,
      path,
      internalPath,
      entryPoint: selectedEdgeEntryPoint.name,
      https: selectedEdgeEntryPoint.tls,
      sslStatus: selectedEdgeEntryPoint.tls ? "active" : "pending",
      targetContainer: selectedDomainContainer.name,
      targetService: service.containers?.length
        ? selectedDomainContainer.name
        : undefined,
      targetPort: selectedDomainPort.port,
      targetProtocol: selectedDomainPort.protocol,
      isPrimary: domains.length === 0,
      createdAt: new Date().toISOString().slice(0, 10),
    }
    const updated = [...domains, newDom]
    try {
      const warning = await updateService(service.id, { domains: updated })
      setDomainWarning(warning ?? null)
    } catch (error) {
      setDomainErrors({
        domain:
          error instanceof Error ? error.message : "Failed to add the domain.",
      })
      return
    }
    setDomains(updated)
    resetNewDomainForm()
    setAddDomainDialogOpen(false)
    // Reported only: the domain is already added whatever the lookup says.
    setDomainDns(null)
    checkDomainDns(service.id, host)
      .then((dns) => setDomainDns({ domain: host, dns }))
      .catch(() => setDomainDns(null))
    triggerFeedback("domains")
  }

  const handleDeleteDomain = async (domId: string) => {
    const domain = domains.find((d) => d.id === domId)
    const confirmed = await confirmAction({
      title: `Delete ${domain?.domain}?`,
      description: "The service stops answering on this domain.",
      label: "Delete Domain",
      destructive: true,
    })
    if (!confirmed) return
    const updated = domains.filter((d) => d.id !== domId)
    setDomainDeleteError(null)
    try {
      const warning = await updateService(service.id, { domains: updated })
      setDomainWarning(warning ?? null)
    } catch (err) {
      setDomainDeleteError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to delete the domain."
      )
      return
    }
    setDomains(updated)
    triggerFeedback("domains")
  }

  // Handle saving Specs
  const handleSaveSpecs = async () => {
    setSpecsSaveError(null)
    try {
      const warning = await updateService(service.id, {
        resourceSpecs: specs,
      })
      if (warning) {
        setSpecsSaveError(warning)
        return
      }
    } catch (err) {
      setSpecsSaveError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save the limits."
      )
      return
    }
    triggerFeedback("specs")
  }

  // Handle saving Env Vars
  const handleSaveEnv = async () => {
    if (
      isSavingEnvRef.current ||
      updateEnvMutation.isPending ||
      isServiceDeploying
    ) {
      return
    }
    isSavingEnvRef.current = true
    setEnvSaveError(null)
    try {
      let sourceItems = envVars
      if (envMode === "raw") {
        const { items, errors } = parseDotenv(envRawText, envVars)
        // Saving replaces the whole list, so a line that did not parse would be deleted.
        if (errors.length > 0) {
          throw new Error(
            errors.map((e) => `Line ${e.line}: ${e.message}`).join(". ")
          )
        }
        sourceItems = items
      } else {
        const empty = envVars.find((row) => row.retype && !row.value)
        if (empty) {
          throw new Error(
            `Enter the value of ${empty.key} again, or turn Secret back on to keep it.`
          )
        }
      }
      const normalized = normalizeEnvVarsPayload(sourceItems)
      const saved = await updateEnvMutation.mutateAsync(normalized)
      setEnvVars(saved.envVars)
      setEnvRawText(formatRawEnv(saved.envVars))
      await refresh()
      if (saved.redeployError) {
        setEnvSaveError(saved.redeployError)
        return
      }
      triggerFeedback("env")
    } catch (err) {
      setEnvSaveError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save environment variables."
      )
    } finally {
      isSavingEnvRef.current = false
    }
  }

  // Handle saving persistent volumes
  const handleSaveVolumes = async () => {
    if (isSavingVolumes) return
    const nonEmpty = volumes.filter(
      (v) => v.source.trim().length > 0 || v.target.trim().length > 0
    )
    for (const vol of nonEmpty) {
      const err = validateServiceVolume(vol)
      if (err) {
        setVolumesError(err)
        return
      }
    }
    setVolumesError(null)
    setIsSavingVolumes(true)
    try {
      const normalized = normalizeServiceVolumes(nonEmpty)
      await updateService(service.id, { volumes: normalized })
      setVolumes(normalized)
      triggerFeedback("volumes")
    } catch (err) {
      setVolumesError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save volume mounts."
      )
    } finally {
      setIsSavingVolumes(false)
    }
  }

  const handleSaveContainerPort = async () => {
    const port = Number(containerPort)
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      setContainerPortError("Container port must be between 1 and 65535.")
      return
    }
    setContainerPortError(null)
    try {
      await updateService(service.id, { ports: [port] })
    } catch (err) {
      setContainerPortError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save the container port."
      )
      return
    }
    triggerFeedback("container-port")
  }

  // Handle adding port mapping
  const handleAddPort = async () => {
    const host = Number.parseInt(newHostPort, 10)
    const container = Number.parseInt(newContainerPort, 10)
    const candidate = {
      host,
      container,
      protocol: newProtocol,
      ...(newHostIp.trim() ? { hostIp: newHostIp.trim() } : {}),
    }
    const err = validatePortMapping(candidate, portMappings)
    if (err) {
      setPortError(err)
      return
    }
    setPortError(null)
    const updated = [...portMappings, candidate]
    try {
      await updateService(service.id, { portMappings: updated })
    } catch (err) {
      setPortError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to add the port mapping."
      )
      return
    }
    setPortMappings(updated)
    setNewHostPort("")
    setNewContainerPort("")
    setNewHostIp("")
    triggerFeedback("networking")
  }

  const handleDeletePort = async (idx: number) => {
    const port = portMappings[idx]
    const confirmed = await confirmAction({
      title: `Delete port ${port.host}?`,
      description: "The node stops publishing it on the next deploy.",
      label: "Delete Port",
      destructive: true,
    })
    if (!confirmed) return
    const updated = portMappings.filter((_, i) => i !== idx)
    setPortError(null)
    try {
      await updateService(service.id, { portMappings: updated })
    } catch (err) {
      setPortError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to delete the port mapping."
      )
      return
    }
    setPortMappings(updated)
    triggerFeedback("networking")
  }

  // Handle testing health check
  const handleTestHealth = async () => {
    setTestingHealth(true)
    setHealthTestResult(null)
    try {
      const res = await testHealthMutation.mutateAsync({
        path: healthPath,
        port: Number.parseInt(healthPort, 10) || 80,
      })
      setHealthTestResult({
        ok: res.ok,
        message: res.message || "Health probe succeeded.",
      })
    } catch (err: unknown) {
      setHealthTestResult({
        ok: false,
        message:
          err instanceof Error
            ? err.message
            : "Health probe failed to contact container port.",
      })
    } finally {
      setTestingHealth(false)
    }
  }

  // Handle saving health check
  const handleSaveHealth = async () => {
    const check = {
      enabled: healthEnabled,
      path: healthPath,
      port: Number.parseInt(healthPort, 10) || 8443,
      intervalSec: Number.parseInt(healthInterval, 10) || 10,
      timeoutSec: Number.parseInt(healthTimeout, 10) || 3,
      retries: Number.parseInt(healthRetries, 10) || 3,
    }
    setHealthSaveError(null)
    try {
      await updateService(service.id, { healthCheck: check })
    } catch (err) {
      setHealthSaveError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to save health settings."
      )
      return
    }
    triggerFeedback("health")
  }

  // Handle manual trigger service backup for a specific plan
  const handleTriggerBackupNow = async (planId?: string) => {
    setTriggeringBackupId(planId || "all")
    setBackupMessage(null)
    try {
      const res = await triggerBackupMutation.mutateAsync(planId || "")
      setBackupMessage({
        // Kept on this server only: done, but not in a bucket.
        tone: res.s3Synced ? "success" : "neutral",
        text: res.message,
      })
    } catch (err: unknown) {
      setBackupMessage({
        tone: "error",
        text: failureMessage("back up the service", err),
      })
    } finally {
      setTriggeringBackupId(null)
    }
  }

  // Add a new backup plan (opens modal)
  const handleOpenAddBackupModal = () => {
    const nextIdx = backupConfigs.length + 1
    const newPlan: ServiceBackupConfig = {
      id: `backup-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`,
      name: `Backup plan ${nextIdx}`,
      enabled: true,
      cronSchedule: "0 2 * * *",
      targetContainer:
        serviceContainers[nextIdx - 1]?.name ||
        mainContainer?.name ||
        `tako-app-${service.slug || service.id}`,
      databaseType: "auto",
      databaseName: "",
      databaseUser: "",
      retentionDays: 14,
      destinationBucketId: "",
      prefix: `services/${service.slug || service.id}/backups/`,
    }
    setEditingPlan(newPlan)
    setBackupPlanError(null)
    setBackupModalOpen(true)
  }

  // Edit existing backup plan
  const handleOpenEditBackupModal = (plan: ServiceBackupConfig) => {
    setEditingPlan({ ...plan })
    setBackupPlanError(null)
    setBackupModalOpen(true)
  }

  // Save backup plan from modal
  const handleSaveModalPlan = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!editingPlan) return

    const exists = backupConfigs.some((c) => c.id === editingPlan.id)
    const nextList = exists
      ? backupConfigs.map((c) => (c.id === editingPlan.id ? editingPlan : c))
      : [...backupConfigs, editingPlan]

    setBackupPlanError(null)
    setBackupMessage(null)
    try {
      await saveBackupsMutation.mutateAsync(nextList)
      setBackupModalOpen(false)
      setBackupMessage({
        tone: "success",
        text: `Backup plan "${editingPlan.name}" saved successfully.`,
      })
    } catch (err: unknown) {
      setBackupPlanError(failureMessage("save the backup plan", err))
    }
  }

  // Remove a backup plan
  const handleRemoveBackupPlan = async (idToRemove: string) => {
    const confirmed = await confirmAction({
      title: "Delete this backup plan?",
      description: "No new backups are made. Existing backups stay.",
      label: "Delete Plan",
      destructive: true,
    })
    if (!confirmed) return
    const nextList = backupConfigs.filter((c) => c.id !== idToRemove)
    setBackupMessage(null)
    try {
      await saveBackupsMutation.mutateAsync(nextList)
      setBackupMessage({ tone: "success", text: "Backup plan removed." })
    } catch (err: unknown) {
      setBackupMessage({
        tone: "error",
        text: failureMessage("remove the backup plan", err),
      })
    }
  }

  const [isNavCollapsed, setIsNavCollapsed] = React.useState(false)

  return (
    <div className="flex flex-col gap-6 lg:flex-row lg:items-start lg:gap-6">
      {/* Left Column: Vertical Sub-Menu (matching main platform settings width & transition) */}
      <ServiceSettingsTabs
        serviceType={service.type}
        isDatabase={Boolean(service.databaseType)}
        activeSection={activeSection}
        onSelect={setActiveSection}
        isCollapsed={isNavCollapsed}
        onToggleCollapse={() => setIsNavCollapsed(!isNavCollapsed)}
      />

      {/* Right Column: Settings Content Panels */}
      <main className="min-w-0 flex-1">
        <motion.div
          key={activeSection}
          className={
            activeSection === "domains" || activeSection === "env"
              ? "space-y-6"
              : undefined
          }
          initial={{ opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
        >
          {/* Panel 1: General Settings */}
          {activeSection === "general" && isExternal && (
            <ExternalServiceSettings
              key={service.id}
              service={service}
              nodes={nodes}
            />
          )}
          {activeSection === "general" && !isExternal && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="General Service Settings"
                description="Service name, container registry, and deploy triggers."
              />

              <FieldGroup className="gap-4">
                <Field>
                  <FieldLabel className="text-xs">Service name</FieldLabel>
                  <Input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">
                    Private container registry
                  </FieldLabel>
                  <SearchableSelect
                    value={registryId}
                    onChange={(val) => setRegistryId(val)}
                    options={[
                      {
                        value: "",
                        label: "Auto-detect / public registry",
                        description:
                          "Match registry credentials by image domain prefix, or use public registry",
                      },
                      ...registries.map((reg) => ({
                        value: reg.id,
                        label: reg.name,
                        description: `${reg.serverUrl} (${reg.username})`,
                      })),
                    ]}
                    placeholder="Select container registry..."
                  />
                </Field>

                {isComposeService && (
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">Repository</FieldLabel>
                      <Input
                        value={gitRepo}
                        onChange={(e) => setGitRepo(e.target.value)}
                        placeholder="owner/repo"
                        className="font-mono"
                      />
                      {!gitRepo.trim() && (
                        <FieldDescription className="text-xs">
                          Without a repository, a redeploy reuses the images
                          already on the node and pulls no code.
                        </FieldDescription>
                      )}
                    </Field>
                    <Field>
                      <FieldLabel className="text-xs">
                        Compose file path
                      </FieldLabel>
                      <Input
                        value={composePath}
                        onChange={(e) => setComposePath(e.target.value)}
                        placeholder="compose.yaml"
                        disabled={!gitRepo.trim()}
                        className="font-mono"
                      />
                      {gitRepo.trim() && !composePath.trim() && (
                        <FieldDescription className="text-xs">
                          Uses the first of compose.yaml, compose.yml,
                          docker-compose.yaml and docker-compose.yml in the
                          repository root.
                          {lastComposeFile &&
                            ` The last deploy used ${lastComposeFile}.`}
                        </FieldDescription>
                      )}
                      {service.gitRepo && !service.composeContent.trim() && (
                        <Link
                          href="?tab=config"
                          className="tk-hit w-fit text-xs underline underline-offset-4"
                        >
                          Write the file here instead
                        </Link>
                      )}
                    </Field>
                  </div>
                )}

                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel className="text-xs">
                      Git tracking branch
                    </FieldLabel>
                    <Input
                      value={gitBranch}
                      onChange={(e) => setGitBranch(e.target.value)}
                      className="font-mono"
                    />
                  </Field>
                </div>

                {isSshRepository(service.gitRepo) && (
                  <div className="border-t border-border pt-4">
                    <DeployKey serviceId={service.id} />
                  </div>
                )}

                {/* Deploy Triggers (monorepo watch paths and tag releases) */}
                <div className="space-y-4 border-t border-border pt-4">
                  <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                      <span className="text-xs font-semibold text-foreground">
                        Deploy Triggers
                      </span>
                    </div>
                    <Segmented
                      size="sm"
                      label="Deploy trigger type"
                      options={[
                        { id: "push", label: "On push" },
                        { id: "tag", label: "On tag" },
                        { id: "none", label: "None" },
                      ]}
                      value={triggerType}
                      onChange={setTriggerType}
                    />
                  </div>

                  {triggerType === "push" && (
                    <Field>
                      <FieldLabel
                        htmlFor="service-watch-paths"
                        className="text-xs"
                      >
                        Watch paths (comma-separated globs)
                      </FieldLabel>
                      <Input
                        id="service-watch-paths"
                        value={watchPathsText}
                        onChange={(e) => setWatchPathsText(e.target.value)}
                        placeholder="e.g. apps/web/**, packages/ui/**"
                        className="font-mono"
                      />
                      <p className="text-xs text-muted-foreground">
                        Leave blank to deploy on every push to{" "}
                        <span className="font-mono">{gitBranch || "main"}</span>
                        . Pushes that do not match any path are recorded as{" "}
                        <span className="font-mono">skipped</span>.
                      </p>
                    </Field>
                  )}
                  {triggerType === "tag" && (
                    <Field>
                      <FieldLabel
                        htmlFor="service-tag-pattern"
                        className="text-xs"
                      >
                        Tag pattern (glob)
                      </FieldLabel>
                      <Input
                        id="service-tag-pattern"
                        value={tagPattern}
                        onChange={(e) => setTagPattern(e.target.value)}
                        placeholder="e.g. v*"
                        className="font-mono"
                      />
                      <p className="text-xs text-muted-foreground">
                        Deploy only when a pushed Git tag matches this pattern
                        (for example <span className="font-mono">v*</span> or{" "}
                        <span className="font-mono">release-*</span>).
                      </p>
                    </Field>
                  )}
                </div>

                {notDeployed && (
                  <Field>
                    <FieldLabel className="text-xs">Target node</FieldLabel>
                    <SearchableSelect
                      aria-label="Target node"
                      value={targetNodeId}
                      onChange={setTargetNodeId}
                      options={nodes
                        .filter(
                          (n) => !n.draining || n.id === service.targetNodeId
                        )
                        .map((n) => ({
                          value: n.id,
                          label: n.name,
                          description: n.publicIp,
                        }))}
                    />
                  </Field>
                )}

                {generalSaveError && (
                  <p className="text-xs text-destructive">{generalSaveError}</p>
                )}
              </FieldGroup>

              <div className="flex items-center justify-between border-t border-border pt-4">
                <span className="font-mono text-xs text-muted-foreground">
                  {!notDeployed &&
                    `Target Node: ${targetNode?.name || service.targetNodeId}`}
                </span>
                <Button
                  type="button"

                  onClick={handleSaveGeneral}
                  disabled={isSavingGeneral}
                >
                  {saveSuccess === "general" ? (
                    <>
                      <CheckIcon className="text-white" />
                      <span>Saved</span>
                    </>
                  ) : (
                    <>
                      <FloppyDiskIcon />
                      <span>Save Changes</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {activeSection === "general" && (
            <div className="mt-6 space-y-6">
              <ServiceIconSettings service={service} />
              <ServiceOperatorNotes service={service} />
            </div>
          )}

          {/* Panel 2: Domains & Routing */}
          {activeSection === "domains" && !service.databaseType && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Domains & Routing"
                description="Manage hostnames, public and internal paths, entrypoints, and TLS termination."
                action={
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setAddDomainDialogOpen(true)}
                    disabled={blocksNewDomains(targetNode)}
                    title={
                      blocksNewDomains(targetNode)
                        ? NO_INGRESS_REASON
                        : undefined
                    }
                  >
                    <PlusIcon />
                    <span>Add Domain</span>
                  </Button>
                }
              />

              {targetNode && domainsNotRouted(targetNode) && (
                <output className="flex items-start gap-2 border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-400">
                  <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
                  <span>
                    {blocksNewDomains(targetNode)
                      ? `${targetNode.name}: ${NO_INGRESS_REASON} Domains listed here are not routed.`
                      : `Traefik on ${targetNode.name} is not running, so the domains below are not routed until it is back.`}
                  </span>
                </output>
              )}

              {/* Domains List */}
              <div className="space-y-3">
                {domainDns && (
                  <output
                    className={cn(
                      "block border px-3 py-2 text-xs",
                      domainDns.dns.status === "resolves_here"
                        ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                        : "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400"
                    )}
                  >
                    {describeDomainDns(domainDns.domain, domainDns.dns)}
                  </output>
                )}

                {domainWarning && (
                  <output className="block border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-400">
                    {domainWarning}
                  </output>
                )}

                {domainDeleteError && (
                  <p role="alert" className="text-xs text-destructive">
                    {domainDeleteError}
                  </p>
                )}

                <div className="space-y-2.5">
                  {domains.map((dom) => {
                    const secure = dom.https ?? true
                    const path = normalizePath(dom.path)
                    const internalPath = domainInternalPath(dom)
                    const entryPoint = domainEntryPoint(dom)
                    const targetContainer = resolveDomainContainer(service, dom)
                    const url = domainUrl(dom)
                    const certificate = describeCertificate(
                      savedDomain(dom.domain)?.certificate
                    )
                    const isProtected = domainAuthUsers(dom.domain).length > 0

                    return (
                      <div
                        key={dom.id}
                        className="flex flex-col gap-2 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-center sm:justify-between"
                      >
                        <div className="flex min-w-0 flex-1 flex-col gap-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="truncate font-mono text-xs font-bold text-foreground">
                              {url}
                            </span>
                            {dom.isPrimary && (
                              <span className="py-0.2 bg-muted px-1.5 tk-label text-foreground">
                                Primary
                              </span>
                            )}
                            {domainsNotRouted(targetNode) ? (
                              <span className="bg-amber-500/10 px-1.5 py-0.5 tk-label text-amber-600 dark:text-amber-400">
                                Not routed
                              </span>
                            ) : (
                              <span
                                className={cn(
                                  "px-1.5 py-0.5 tk-label",
                                  secure
                                    ? "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                                    : "bg-amber-500/10 text-amber-600 dark:text-amber-400"
                                )}
                              >
                                {secure ? "HTTPS" : "HTTP"}
                              </span>
                            )}
                            {isProtected && (
                              <span className="bg-muted px-1.5 py-0.5 tk-label text-foreground">
                                Password
                              </span>
                            )}
                          </div>
                          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-xs text-muted-foreground">
                            {!domainsNotRouted(targetNode) && (
                              <span
                                className={cn(
                                  "flex w-full items-center gap-1",
                                  secure
                                    ? CERTIFICATE_TONE_CLASS[certificate.tone]
                                    : "text-amber-700 dark:text-amber-400"
                                )}
                              >
                                {secure && certificate.tone === "ok" ? (
                                  <ShieldCheckIcon className="size-3 shrink-0" />
                                ) : (
                                  <ShieldSlashIcon className="size-3 shrink-0" />
                                )}
                                <span>
                                  {secure ? certificate.text : "TLS disabled"}
                                </span>
                              </span>
                            )}
                            <span>Path: {path}</span>
                            <span>→ Internal: {internalPath}</span>
                            <span>Entry: {entryPoint}</span>
                            {isExternal ? (
                              <span>To: {service.upstream}</span>
                            ) : (
                              <>
                                <span>
                                  Container: {targetContainer?.name ?? "unset"}
                                </span>
                                <span>
                                  Port: {dom.targetPort}/
                                  {dom.targetProtocol ?? "tcp"}
                                </span>
                              </>
                            )}
                          </div>
                        </div>

                        <div className="flex shrink-0 items-center gap-2">
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() => setAuthDomain(dom.domain)}
                            aria-label={`Password protection for ${dom.domain}`}
                          >
                            <KeyIcon />
                            {isProtected ? "Edit Password" : "Set Password"}
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            disabled={dom.isPrimary && domains.length === 1}
                            onClick={() => handleDeleteDomain(dom.id)}
                            className="text-muted-foreground hover:text-destructive"
                            title="Delete Domain"
                          >
                            <TrashIcon />
                          </Button>
                        </div>
                      </div>
                    )
                  })}
                </div>
              </div>

              {authDomain && (
                <DomainAuthDialog
                  serviceId={service.id}
                  domain={authDomain}
                  authUsers={domainAuthUsers(authDomain)}
                  openPorts={service.openPorts ?? []}
                  onClose={() => setAuthDomain(null)}
                />
              )}
            </div>
          )}

          {activeSection === "domains" &&
            !service.databaseType &&
            !blocksNewDomains(targetNode) && (
              <RateLimitPanel
                key={service.id}
                service={service}
                canEdit={isAdminRole(currentUser.role)}
              />
            )}

          {/* Panel 3: Compute & Resources (Spec CPU & RAM per container) */}
          {activeSection === "specs" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="CPU and Memory per Container"
                description="Configure hard CPU and memory limits and the replica count."
              />

              <div className="space-y-5">
                {/* CPU Limits */}
                <div className="space-y-3 border-t border-border pt-4 first:border-t-0 first:pt-0">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <CpuIcon className="size-4 text-primary" />
                      <span className="text-xs font-bold text-foreground">
                        CPU allocation per container
                      </span>
                    </div>
                    <span className="shrink-0 font-mono text-xs font-semibold text-primary">
                      {specs.cpuLimit > 0
                        ? `Limit: ${specs.cpuLimit} vCPU`
                        : "No limit"}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">
                        CPU hard limit (vCPU)
                      </FieldLabel>
                      <Input
                        type="number"
                        step="0.1"
                        min="0.25"
                        max="32"
                        value={specs.cpuLimit}
                        onChange={(e) =>
                          setSpecs({
                            ...specs,
                            cpuLimit: Number.parseFloat(e.target.value) || 0.5,
                          })
                        }
                        className="font-mono"
                      />
                      <span className="text-xs text-muted-foreground">
                        Maximum throttle boundary on host cores
                      </span>
                    </Field>
                  </div>
                </div>

                {/* RAM Limits */}
                <div className="space-y-3 border-t border-border pt-4 first:border-t-0 first:pt-0">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <HardDrivesIcon className="size-4 text-primary" />
                      <span className="text-xs font-bold text-foreground">
                        Memory (RAM) allocation per container
                      </span>
                    </div>
                    <span className="shrink-0 font-mono text-xs font-semibold text-primary">
                      {specs.memoryLimitMb > 0
                        ? `Limit: ${specs.memoryLimitMb} MB`
                        : "No limit"}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">
                        Memory hard limit (MB)
                      </FieldLabel>
                      <Input
                        type="number"
                        step="128"
                        min="128"
                        max="65536"
                        value={specs.memoryLimitMb}
                        onChange={(e) =>
                          setSpecs({
                            ...specs,
                            memoryLimitMb:
                              Number.parseInt(e.target.value, 10) || 512,
                          })
                        }
                        className="font-mono"
                      />
                      <span className="text-xs text-muted-foreground">
                        Maximum memory the container may use
                      </span>
                    </Field>
                  </div>
                </div>

                {/* Replicas */}
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel className="text-xs">
                      Container replicas (instances)
                    </FieldLabel>
                    <Input
                      type="number"
                      min="1"
                      max="10"
                      value={specs.replicas}
                      onChange={(e) =>
                        setSpecs({
                          ...specs,
                          replicas: Number.parseInt(e.target.value, 10) || 1,
                        })
                      }
                      className="font-mono"
                    />
                    <span className="text-xs text-muted-foreground">
                      Containers spread across the node
                    </span>
                  </Field>
                </div>

                {/* Host Capacity Preview */}
                {targetNode && (
                  <div className="border-t border-border pt-4 text-xs first:border-t-0 first:pt-0">
                    <span className="font-semibold text-foreground">
                      Assigned Node Capacity ({targetNode.name})
                    </span>
                    <div className="mt-2 grid grid-cols-2 gap-3 font-mono text-xs text-muted-foreground sm:grid-cols-4">
                      <div>
                        <span>Total Cores:</span>{" "}
                        <span className="font-bold text-foreground">
                          {targetNode.totalCores} cores
                        </span>
                      </div>
                      <div>
                        <span>Total RAM:</span>{" "}
                        <span className="font-bold text-foreground">
                          {targetNode.totalMemoryGb} GB
                        </span>
                      </div>
                      <div>
                        <span>CPU Limit Share:</span>{" "}
                        <span className="font-bold text-primary">
                          {(
                            ((specs.cpuLimit * specs.replicas) /
                              targetNode.totalCores) *
                            100
                          ).toFixed(1)}
                          %
                        </span>
                      </div>
                      <div>
                        <span>RAM Limit Share:</span>{" "}
                        <span className="font-bold text-primary">
                          {(
                            ((specs.memoryLimitMb * specs.replicas) /
                              (targetNode.totalMemoryGb * 1024)) *
                            100
                          ).toFixed(1)}
                          %
                        </span>
                      </div>
                    </div>
                  </div>
                )}
              </div>

              {specsSaveError && (
                <p role="alert" className="text-xs text-destructive">
                  {specsSaveError}
                </p>
              )}

              <div className="flex items-center justify-end border-t border-border pt-4">
                <Button type="button" onClick={handleSaveSpecs}>
                  {saveSuccess === "specs" ? (
                    <>
                      <CheckIcon className="text-white" />
                      <span>Specs Saved</span>
                    </>
                  ) : (
                    <>
                      <FloppyDiskIcon />
                      <span>Save Limits</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel 4: Environment Variables */}
          {activeSection === "env" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Environment Variables"
                action={
                  <Segmented
                    size="sm"
                    label="Editor for the variables"
                    options={[
                      { id: "kv", label: "Key-value" },
                      { id: "raw", label: "Raw .env" },
                    ]}
                    value={envMode}
                    onChange={setEnvMode}
                  />
                }
              />

              {envMode === "kv" ? (
                <div className="space-y-3">
                  {envVars.map((item, idx) => {
                    const replaceRow = (row: EnvRow) =>
                      setEnvVars(envVars.map((r, i) => (i === idx ? row : r)))
                    return (
                      <div
                        key={idx}
                        className="flex flex-wrap items-center gap-2 sm:flex-nowrap"
                      >
                        <div className="flex min-w-0 basis-full items-center gap-2 sm:flex-1">
                          <Input
                            value={item.key}
                            onChange={(e) =>
                              replaceRow(
                                editEnvRow(item, { key: e.target.value })
                              )
                            }
                            placeholder="KEY"
                            className="flex-1 font-mono"
                          />
                          <span className="font-mono text-muted-foreground">
                            =
                          </span>
                          <Input
                            type={item.isSecret ? "password" : "text"}
                            value={item.value}
                            onChange={(e) =>
                              replaceRow(
                                editEnvRow(item, { value: e.target.value })
                              )
                            }
                            placeholder={
                              item.retype ? "Enter the value again" : "VALUE"
                            }
                            className="flex-1 font-mono"
                          />
                        </div>
                        <div className="flex items-center gap-2 text-xs">
                          <span aria-hidden>Secret</span>
                          <Switch
                            label={`Store ${item.key || "this variable"} as a secret`}
                            checked={Boolean(item.isSecret)}
                            onChange={(on) =>
                              replaceRow(setEnvRowSecret(item, on))
                            }
                          />
                        </div>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          onClick={() =>
                            setEnvVars(envVars.filter((_, i) => i !== idx))
                          }
                          className="text-muted-foreground hover:text-destructive max-sm:ml-auto"
                        >
                          <TrashIcon />
                        </Button>
                      </div>
                    )
                  })}

                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        setEnvVars([
                          ...envVars,
                          { key: "", value: "", autoSecret: true },
                        ])
                      }
                    >
                      <PlusIcon />
                      <span>Add Variable</span>
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setPasteOpen(true)}
                    >
                      Paste .env
                    </Button>
                  </div>

                  <PasteEnvDialog
                    open={pasteOpen}
                    onOpenChange={setPasteOpen}
                    current={envVars}
                    onApply={setEnvVars}
                  />
                </div>
              ) : (
                <CodeEditor
                  language="dotenv"
                  value={envRawText}
                  onChange={setEnvRawText}
                  minHeight="min-h-[300px]"
                  showLineNumbers={true}
                  showCopy={true}
                  title=".env"
                />
              )}

              <div className="flex items-start gap-2 border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-xs text-amber-600 dark:text-amber-400">
                <ArrowsClockwiseIcon className="mt-0.5 size-3.5 shrink-0" />
                <span>
                  Saving environment variables automatically triggers a redeploy
                  on running services so containers receive the updated values.
                </span>
              </div>

              {envSaveError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-500"
                >
                  <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
                  <span>{envSaveError}</span>
                </div>
              )}

              <div className="flex items-center justify-end border-t border-border pt-4">
                <Button
                  type="button"

                  disabled={updateEnvMutation.isPending || isServiceDeploying}
                  onClick={handleSaveEnv}
                >
                  {updateEnvMutation.isPending ? (
                    <>
                      <CircleNotchIcon className="animate-spin" />
                      <span>Saving & Redeploying...</span>
                    </>
                  ) : isServiceDeploying ? (
                    <>
                      <CircleNotchIcon className="animate-spin" />
                      <span>Deployment in Progress...</span>
                    </>
                  ) : saveSuccess === "env" ? (
                    <>
                      <CheckIcon className="text-white" />
                      <span>Variables Saved</span>
                    </>
                  ) : (
                    <>
                      <FloppyDiskIcon />
                      <span>Save Variables</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel 4b: Storage & Persistent Volumes */}
          {activeSection === "env" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Storage & Persistent Volumes"
                description="Configure named Docker volumes and host bind mounts that persist data across container redeployments."
                action={
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setVolumesError(null)
                      setVolumes((prev) => [
                        ...prev,
                        {
                          type: "volume",
                          source: "",
                          target: "",
                          readOnly: false,
                        },
                      ])
                    }}
                  >
                    <PlusIcon />
                    <span>Add Volume</span>
                  </Button>
                }
              />

              {volumesError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-500"
                >
                  <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
                  <span>{volumesError}</span>
                </div>
              )}

              {volumes.length === 0 ? (
                <div className="p-6 text-center text-xs text-muted-foreground">
                  No persistent volumes or bind mounts configured for this
                  service yet.
                </div>
              ) : (
                <div className="space-y-3">
                  {volumes.map((vol, idx) => (
                    <div
                      key={idx}
                      className="grid grid-cols-1 gap-2 border-t border-border pt-3 first:border-t-0 first:pt-0 sm:grid-cols-12 sm:items-center"
                    >
                      <SearchableSelect
                        aria-label={`Volume type ${idx + 1}`}
                        options={[
                          { value: "volume", label: "volume" },
                          ...(isAdminRole(currentUser.role) ||
                          vol.type === "bind"
                            ? [{ value: "bind", label: "bind" }]
                            : []),
                        ]}
                        value={vol.type}
                        onChange={(value) => {
                          const nextType = value === "bind" ? "bind" : "volume"
                          setVolumes((prev) =>
                            prev.map((item, i) =>
                              i === idx ? { ...item, type: nextType } : item
                            )
                          )
                          setVolumesError(null)
                        }}
                        size="sm"
                        className="sm:col-span-3"
                        triggerClassName="font-mono"
                      />

                      <Input
                        size="sm"
                        value={vol.source}
                        aria-label={`Volume source ${idx + 1}`}
                        onChange={(e) => {
                          setVolumes((prev) =>
                            prev.map((item, i) =>
                              i === idx
                                ? { ...item, source: e.target.value }
                                : item
                            )
                          )
                          setVolumesError(null)
                        }}
                        placeholder={
                          vol.type === "bind" ? "/host/config" : "app_data"
                        }
                        className="font-mono sm:col-span-3"
                      />

                      <Input
                        size="sm"
                        value={vol.target}
                        aria-label={`Volume target ${idx + 1}`}
                        onChange={(e) => {
                          setVolumes((prev) =>
                            prev.map((item, i) =>
                              i === idx
                                ? { ...item, target: e.target.value }
                                : item
                            )
                          )
                          setVolumesError(null)
                        }}
                        placeholder="/data"
                        className="font-mono sm:col-span-3"
                      />

                      <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground sm:col-span-2">
                        <Checkbox
                          checked={vol.readOnly}
                          onChange={(e) =>
                            setVolumes((prev) =>
                              prev.map((item, i) =>
                                i === idx
                                  ? { ...item, readOnly: e.target.checked }
                                  : item
                              )
                            )
                          }
                        />
                        <span>Read-only</span>
                      </label>

                      <div className="flex justify-end sm:col-span-1">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          onClick={() =>
                            setVolumes((prev) =>
                              prev.filter((_, i) => i !== idx)
                            )
                          }
                          className="text-muted-foreground hover:text-destructive"
                        >
                          <TrashIcon />
                          <span className="sr-only">Remove Volume</span>
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}

              <div className="flex items-center justify-end border-t border-border pt-4">
                <Button
                  type="button"

                  disabled={isSavingVolumes}
                  onClick={() => void handleSaveVolumes()}
                >
                  {isSavingVolumes ? (
                    <>
                      <CircleNotchIcon className="animate-spin" />
                      <span>Saving Volumes...</span>
                    </>
                  ) : saveSuccess === "volumes" ? (
                    <>
                      <CheckIcon className="text-white" />
                      <span>Volumes Saved</span>
                    </>
                  ) : (
                    <>
                      <FloppyDiskIcon />
                      <span>Save Volumes</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel 5: Networking & Ports */}
          {activeSection === "domains" && !isExternal && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Networking & Port Mappings"
                description="Configure container port ingress forwarding and network isolation."
              />

              {!service.databaseType && (
                <form
                  noValidate
                  onSubmit={(e) => {
                    e.preventDefault()
                    void handleSaveContainerPort()
                  }}
                  className="space-y-2"
                >
                  <Field data-invalid={Boolean(containerPortError)}>
                    <FieldLabel htmlFor="app-port" className="text-xs">
                      App port
                    </FieldLabel>
                    <div className="flex gap-2">
                      <Input
                        id="app-port"
                        type="number"
                        value={containerPort}
                        onChange={(e) => {
                          setContainerPort(e.target.value)
                          setContainerPortError(null)
                        }}
                        aria-invalid={Boolean(containerPortError)}
                        className="max-w-40 font-mono"
                      />
                      <Button type="submit">
                        {saveSuccess === "container-port" ? (
                          <CheckIcon />
                        ) : (
                          <FloppyDiskIcon />
                        )}
                        {saveSuccess === "container-port" ? "Saved" : "Save"}
                      </Button>
                    </div>
                    <FieldError className="text-xs">
                      {containerPortError}
                    </FieldError>
                  </Field>
                  <p className="text-xs text-muted-foreground">
                    The port the app listens on inside its container.
                    {!notDeployed && " A change applies on the next deploy."}
                  </p>
                </form>
              )}

              <div className="space-y-3">
                <span className="text-xs font-semibold text-foreground">
                  Active Port Forwarding
                </span>

                <div className="space-y-2">
                  {portMappings.map((pm, idx) => (
                    <div
                      key={idx}
                      className="flex items-center justify-between border-t border-border pt-4 font-mono text-xs first:border-t-0 first:pt-0"
                    >
                      <div className="flex items-center gap-3">
                        <span>
                          Host:{" "}
                          <strong className="text-primary">{pm.host}</strong>
                        </span>
                        <span className="text-muted-foreground">→</span>
                        <span>
                          Container:{" "}
                          <strong className="text-primary">
                            {pm.container}
                          </strong>
                        </span>
                        <span className="py-0.2 bg-muted px-1.5 tk-label text-muted-foreground">
                          {pm.protocol}
                        </span>
                        {pm.hostIp && (
                          <span className="border border-border/70 bg-background px-1.5 py-0.5 text-xs text-muted-foreground">
                            {pm.hostIp}
                          </span>
                        )}
                      </div>

                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => handleDeletePort(idx)}
                        className="text-muted-foreground hover:text-destructive"
                      >
                        <TrashIcon />
                      </Button>
                    </div>
                  ))}
                </div>

                {portError && (
                  <div
                    role="alert"
                    className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-500"
                  >
                    <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
                    <span>{portError}</span>
                  </div>
                )}

                {/* Add Port Form using shadcn Field, Input, and SearchableSelect */}
                <div className="flex flex-col gap-2.5 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-end">
                  <Field className="flex-1">
                    <FieldLabel className="text-xs">Host port</FieldLabel>
                    <Input
                      type="number"
                      aria-label="Host port"
                      value={newHostPort}
                      onChange={(e) => {
                        setNewHostPort(e.target.value)
                        setPortError(null)
                      }}
                      placeholder="53"
                      className="font-mono"
                    />
                  </Field>
                  <Field className="flex-1">
                    <FieldLabel className="text-xs">Container port</FieldLabel>
                    <Input
                      type="number"
                      aria-label="Container port"
                      value={newContainerPort}
                      onChange={(e) => {
                        setNewContainerPort(e.target.value)
                        setPortError(null)
                      }}
                      placeholder="53"
                      className="font-mono"
                    />
                  </Field>
                  <Field className="flex-1">
                    <FieldLabel className="text-xs">
                      Host IP (optional)
                    </FieldLabel>
                    <Input
                      aria-label="Host IP"
                      value={newHostIp}
                      onChange={(e) => {
                        setNewHostIp(e.target.value)
                        setPortError(null)
                      }}
                      placeholder="0.0.0.0"
                      className="font-mono"
                    />
                  </Field>
                  <Field className="w-28">
                    <FieldLabel className="text-xs">Protocol</FieldLabel>
                    <SearchableSelect
                      value={newProtocol}
                      onChange={(val) => setNewProtocol(val as "tcp" | "udp")}
                      options={PROTOCOL_OPTIONS}
                      placeholder="Proto"
                    />
                  </Field>
                  <Button
                    type="button"

                    onClick={handleAddPort}
                    className="shrink-0"
                  >
                    <PlusIcon />
                    <span>Bind Port</span>
                  </Button>
                </div>
              </div>
            </div>
          )}

          {/* Panel 6: Health Checks */}
          {activeSection === "health" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Container Health Check Probes"
                description="Define HTTP or TCP health checks run by the agent on the node."
              />

              <div className="flex items-center justify-between gap-4 text-xs">
                <div>
                  <div className="font-semibold text-foreground">
                    Enable periodic health checks
                  </div>
                  <div className="text-xs text-muted-foreground">
                    After consecutive probe failures the container is marked
                    unhealthy. Probes do not restart it.
                  </div>
                </div>
                <Switch
                  label="Toggle periodic health checks"
                  checked={healthEnabled}
                  onChange={setHealthEnabled}
                />
              </div>

              {healthEnabled && (
                <FieldGroup className="gap-4">
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">
                        HTTP probe path
                      </FieldLabel>
                      <Input
                        value={healthPath}
                        onChange={(e) => setHealthPath(e.target.value)}
                        placeholder="/healthz"
                        className="font-mono"
                      />
                    </Field>
                    <Field>
                      <FieldLabel className="text-xs">
                        Probe target port
                      </FieldLabel>
                      <Input
                        type="number"
                        value={healthPort}
                        onChange={(e) => setHealthPort(e.target.value)}
                        placeholder="8443"
                        className="font-mono"
                      />
                    </Field>
                  </div>

                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                    <Field>
                      <FieldLabel className="text-xs">
                        Interval (seconds)
                      </FieldLabel>
                      <Input
                        type="number"
                        value={healthInterval}
                        onChange={(e) => setHealthInterval(e.target.value)}
                        className="font-mono"
                      />
                    </Field>
                    <Field>
                      <FieldLabel className="text-xs">
                        Timeout (seconds)
                      </FieldLabel>
                      <Input
                        type="number"
                        value={healthTimeout}
                        onChange={(e) => setHealthTimeout(e.target.value)}
                        className="font-mono"
                      />
                    </Field>
                    <Field>
                      <FieldLabel className="text-xs">
                        Failure retries
                      </FieldLabel>
                      <Input
                        type="number"
                        value={healthRetries}
                        onChange={(e) => setHealthRetries(e.target.value)}
                        className="font-mono"
                      />
                    </Field>
                  </div>

                  {/* Probe tester button */}
                  <div className="flex flex-col gap-2 pt-2">
                    <div className="flex items-center gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={testingHealth}
                        onClick={handleTestHealth}
                      >
                        <ArrowsClockwiseIcon
                          className={cn(testingHealth && "animate-spin")}
                        />
                        <span>
                          {testingHealth
                            ? "Probing..."
                            : "Test Health Probe Now"}
                        </span>
                      </Button>
                    </div>

                    {healthTestResult && (
                      <div
                        role={healthTestResult.ok ? "status" : "alert"}
                        className={cn(
                          "border p-2.5 font-mono text-xs",
                          healthTestResult.ok
                            ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
                            : "border-destructive/30 bg-destructive/10 text-destructive"
                        )}
                      >
                        {healthTestResult.message}
                      </div>
                    )}
                  </div>
                </FieldGroup>
              )}

              {healthSaveError && (
                <p role="alert" className="text-xs text-destructive">
                  {healthSaveError}
                </p>
              )}

              <div className="flex items-center justify-end border-t border-border pt-4">
                <Button type="button" onClick={handleSaveHealth}>
                  {saveSuccess === "health" ? (
                    <>
                      <CheckIcon className="text-white" />
                      <span>Health Settings Saved</span>
                    </>
                  ) : (
                    <>
                      <FloppyDiskIcon />
                      <span>Save Health Settings</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel: Backups & S3 Storage (Table & Modal Workflow) */}
          {activeSection === "backups" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Database & Container Backups"
                description="Database dumps to S3 or local disk, on a schedule or when you press Run."
                action={
                  <Button
                    type="button"
                    size="sm"
                    // Saving replaces the whole list, so it needs the list first.
                    disabled={!initialBackupConfigs}
                    onClick={handleOpenAddBackupModal}
                    variant="outline"
                  >
                    <PlusIcon />
                    <span>Add Backup Plan</span>
                  </Button>
                }
              />

              {backupMessage && (
                <div
                  role={backupMessage.tone === "error" ? "alert" : "status"}
                  className={cn(
                    "border p-3 font-mono text-xs",
                    backupMessage.tone === "success" &&
                      "border-emerald-500/30 bg-emerald-500/10 text-emerald-400",
                    backupMessage.tone === "neutral" &&
                      "border-border bg-muted/30 text-foreground",
                    backupMessage.tone === "error" &&
                      "border-destructive/30 bg-destructive/10 text-destructive"
                  )}
                >
                  {backupMessage.text}
                </div>
              )}

              <LoadError what="backup plans" query={backupsQuery} />

              {backupLoading ? (
                <div className="flex items-center justify-center p-8 text-xs text-muted-foreground">
                  <CircleNotchIcon className="mr-2 size-4 animate-spin" />
                  <span>Loading backup configurations...</span>
                </div>
              ) : !initialBackupConfigs ? null : backupConfigs.length === 0 ? (
                <div className="p-8 text-center">
                  <DatabaseIcon
                    weight="duotone"
                    className="mx-auto size-8 text-muted-foreground"
                  />
                  <p className="mt-2 text-xs font-medium text-foreground">
                    No backup plans configured
                  </p>
                  <p className="mt-1 text-xs text-muted-foreground">
                    Add a plan to dump the database on a schedule.
                  </p>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={handleOpenAddBackupModal}
                    className="mt-4"
                  >
                    <PlusIcon />
                    <span>Create First Plan</span>
                  </Button>
                </div>
              ) : (
                <div
                  data-slot="panel-table"
                  className="-mx-5 -mb-5 overflow-hidden rounded-b-[inherit] border-t border-border sm:-mx-6 sm:-mb-6"
                >
                  <div className="overflow-x-auto">
                    <table className="table-bleed w-full text-left text-xs whitespace-nowrap">
                      <thead className="border-b border-border tk-label text-muted-foreground">
                        <tr>
                          <th className="hidden px-3 py-3 font-medium md:table-cell">
                            Last Run
                          </th>
                          <th className="px-3 py-3 font-medium">Plan Name</th>
                          <th className="hidden px-3 py-3 font-medium sm:table-cell">
                            Schedule
                          </th>
                          <th className="hidden px-3 py-3 font-medium lg:table-cell">
                            Container & Type
                          </th>
                          <th className="hidden px-3 py-3 font-medium md:table-cell">
                            S3 Destination
                          </th>
                          <th className="px-3 py-3 text-right font-medium">
                            Actions
                          </th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-border/60">
                        {backupConfigs.map((plan) => {
                          const targetBucket =
                            (settings.s3Buckets || []).find(
                              (b) => b.id === plan.destinationBucketId
                            ) ||
                            (settings.s3Buckets || []).find(
                              (b) => b.isDefault
                            ) ||
                            (settings.s3Buckets || [])[0]

                          return (
                            <tr
                              key={plan.id}
                              className="transition-colors hover:bg-muted/20"
                            >
                              <td className="hidden px-3 py-3 text-muted-foreground md:table-cell">
                                {lastBackupRun(plan)}
                              </td>

                              <td className="px-3 py-3 font-semibold text-foreground">
                                <div className="flex items-center gap-1.5">
                                  <span>{plan.name}</span>
                                </div>
                              </td>

                              <td className="hidden px-3 py-3 text-muted-foreground sm:table-cell">
                                {plan.enabled ? (
                                  <>
                                    <span className="font-mono text-foreground">
                                      {plan.cronSchedule}
                                    </span>{" "}
                                    UTC, keep {plan.retentionDays} days
                                  </>
                                ) : (
                                  "Off"
                                )}
                              </td>

                              <td className="hidden px-3 py-3 font-mono text-xs lg:table-cell">
                                <div className="flex items-center gap-1.5">
                                  <span className="max-w-[96px] truncate text-foreground">
                                    {plan.targetContainer}
                                  </span>
                                  <span className="bg-muted px-1.5 py-0.5 tk-label text-muted-foreground">
                                    {plan.databaseType}
                                  </span>
                                </div>
                              </td>

                              <td className="hidden px-3 py-3 font-mono text-xs text-muted-foreground md:table-cell">
                                <div className="flex items-center gap-1">
                                  <CloudIcon className="size-3 shrink-0 text-primary" />
                                  <span className="max-w-[96px] truncate">
                                    {targetBucket
                                      ? targetBucket.name
                                      : "Local disk"}
                                  </span>
                                </div>
                              </td>

                              <td className="px-3 py-3 text-right">
                                <div className="flex items-center justify-end gap-1.5">
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-muted-foreground"
                                    aria-label="Run Backup Now"
                                    disabled={triggeringBackupId === plan.id}
                                    onClick={() =>
                                      handleTriggerBackupNow(plan.id)
                                    }
                                    title="Run Backup Now"
                                  >
                                    {triggeringBackupId === plan.id ? (
                                      <CircleNotchIcon className="animate-spin" />
                                    ) : (
                                      <LightningIcon />
                                    )}
                                  </Button>

                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon-sm"
                                    onClick={() =>
                                      handleOpenEditBackupModal(plan)
                                    }
                                    title="Edit Configuration"
                                  >
                                    <PencilSimpleIcon className="text-muted-foreground" />
                                  </Button>

                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon-sm"
                                    disabled={backupSaving}
                                    onClick={() =>
                                      handleRemoveBackupPlan(plan.id)
                                    }
                                    title="Delete Plan"
                                    className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                                  >
                                    <TrashIcon />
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
            </div>
          )}

          {activeSection === "backups" && (
            <ServiceBackupHistory service={service} />
          )}

          {/* Panel 7: Danger Zone */}
          {activeSection === "danger" && (
            <div className="tk-enter space-y-6 overflow-clip rounded-[var(--tk-arch)] border border-destructive/40 bg-card p-5 sm:p-6">
              <SettingsSectionHeader
                title="Danger Zone"
                description="Irreversible operations. Proceed with extreme caution."
                className="border-destructive/30 [&_h2]:text-destructive"
              />

              <div className="space-y-4">
                <div className="flex flex-col gap-3 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-center sm:justify-between">
                  <div>
                    <div className="text-xs font-bold text-foreground">
                      Move to Another Project
                    </div>
                    <div className="text-xs text-muted-foreground">
                      Changes the project grouping only. No redeploy and no
                      downtime.
                    </div>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setMoveDialogOpen(true)}
                  >
                    Move Service
                  </Button>
                </div>

                {nodes.length > 1 && !notDeployed && !isExternal && (
                  <div className="flex flex-col gap-3 border-t border-border pt-4 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                      <div className="text-xs font-bold text-foreground">
                        Move to Another Node
                      </div>
                      <div className="text-xs text-muted-foreground">
                        For services without volumes. Domains need new DNS
                        records.
                      </div>
                    </div>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setMoveNodeDialogOpen(true)}
                    >
                      Move to Node
                    </Button>
                  </div>
                )}

                <div className="flex flex-col gap-3 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-center sm:justify-between">
                  <div>
                    <div className="text-xs font-bold text-destructive">
                      Delete This Service
                    </div>
                    <div className="text-xs text-muted-foreground">
                      {isExternal
                        ? "Deletes the service and its routes. What it leads to keeps running."
                        : "Deletes the service, stops its containers, and deletes its metric history."}
                    </div>
                  </div>
                  <Button
                    type="button"
                    variant="destructive"
                    size="sm"
                    onClick={() => setDeleteDialogOpen(true)}
                  >
                    Delete Service
                  </Button>
                </div>
              </div>
            </div>
          )}
        </motion.div>
      </main>

      {/* Add Domain Route Modal */}
      <Dialog
        open={addDomainDialogOpen}
        onOpenChange={(open) => {
          setAddDomainDialogOpen(open)
          if (!open) resetNewDomainForm()
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <GlobeIcon className="size-4 text-primary" />
              <span>Add Domain Route</span>
            </DialogTitle>
            <DialogDescription className="text-xs text-muted-foreground">
              {isExternal
                ? `Route a public host and path to ${service.upstream}.`
                : "Route a public host and path to a declared container port through a configured entrypoint."}
            </DialogDescription>
          </DialogHeader>

          <form
            onSubmit={(event) => {
              event.preventDefault()
              handleAddDomain()
            }}
            noValidate
            className="space-y-4"
          >
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <Field
                data-invalid={Boolean(domainErrors.domain)}
                className="gap-1.5 sm:col-span-2"
              >
                <FieldLabel htmlFor="new-domain-name" className="text-xs">
                  Domain name
                </FieldLabel>
                <Input
                  id="new-domain-name"
                  autoComplete="off"
                  value={newDomainInput}
                  onChange={(e) => {
                    setNewDomainInput(e.target.value)
                    clearDomainError("domain")
                  }}
                  placeholder="app.mydomain.com"
                  aria-invalid={Boolean(domainErrors.domain)}
                  aria-describedby={
                    domainErrors.domain ? "new-domain-name-error" : undefined
                  }
                  className="font-mono"
                />
                <FieldError id="new-domain-name-error" className="text-xs">
                  {domainErrors.domain}
                </FieldError>
                {(() => {
                  const ip = targetNode?.publicIp || targetNode?.ipAddress || ""
                  const name = newDomainInput.trim() || "this domain"
                  return ip && !isPrivateIp(ip) ? (
                    <p className="text-xs text-muted-foreground">
                      Point an A record for{" "}
                      <code className="font-mono text-foreground">{name}</code>{" "}
                      at <code className="font-mono text-foreground">{ip}</code>
                      .
                    </p>
                  ) : (
                    <p className="text-xs text-muted-foreground">
                      This node has no public IP, so a public DNS record cannot
                      point at it.
                    </p>
                  )
                })()}
              </Field>
              <Field
                data-invalid={Boolean(domainErrors.path)}
                className="gap-1.5"
              >
                <FieldLabel htmlFor="new-domain-path" className="text-xs">
                  Path
                </FieldLabel>
                <Input
                  id="new-domain-path"
                  autoComplete="off"
                  value={newDomainPath}
                  onChange={(e) => {
                    setNewDomainPath(e.target.value)
                    clearDomainError("path")
                  }}
                  placeholder="/"
                  aria-invalid={Boolean(domainErrors.path)}
                  aria-describedby={
                    domainErrors.path ? "new-domain-path-error" : undefined
                  }
                  className="font-mono"
                />
                <FieldError id="new-domain-path-error" className="text-xs">
                  {domainErrors.path}
                </FieldError>
              </Field>
              <Field
                data-invalid={Boolean(domainErrors.internalPath)}
                className="gap-1.5"
              >
                <FieldLabel
                  htmlFor="new-domain-internal-path"
                  className="text-xs"
                >
                  Internal path
                </FieldLabel>
                <Input
                  id="new-domain-internal-path"
                  autoComplete="off"
                  value={newDomainInternalPath}
                  onChange={(e) => {
                    setNewDomainInternalPath(e.target.value)
                    clearDomainError("internalPath")
                  }}
                  placeholder="/"
                  aria-invalid={Boolean(domainErrors.internalPath)}
                  aria-describedby={
                    domainErrors.internalPath
                      ? "new-domain-internal-path-error"
                      : undefined
                  }
                  className="font-mono"
                />
                <FieldError
                  id="new-domain-internal-path-error"
                  className="text-xs"
                >
                  {domainErrors.internalPath}
                </FieldError>
              </Field>
              {!isExternal && (
                <>
                  <Field
                    data-invalid={Boolean(domainErrors.container)}
                    className="gap-1.5"
                  >
                    {serviceContainers.length > 1 ? (
                      <>
                        <FieldLabel
                          htmlFor="new-domain-container"
                          className="text-xs"
                        >
                          Target container
                        </FieldLabel>
                        <SearchableSelect
                          id="new-domain-container"
                          value={newDomainContainer}
                          onChange={(value) => {
                            setNewDomainContainer(value)
                            clearDomainError("container")
                            const nextContainer = serviceContainers.find(
                              (container) => container.name === value
                            )
                            const firstPort = nextContainer?.ports[0]
                            setNewDomainPort(
                              firstPort ? String(firstPort.port) : ""
                            )
                          }}
                          options={domainContainerOptions}
                          placeholder="Select container..."
                        />
                      </>
                    ) : (
                      <>
                        <FieldLabel className="text-xs">
                          Target container
                        </FieldLabel>
                        <div className="flex h-9 items-center justify-between gap-2 border border-input bg-muted/20 px-2.5 font-mono text-xs">
                          <span className="truncate">
                            {mainContainer?.name ?? "unset"}
                          </span>
                          <span className="shrink-0 bg-muted px-1.5 py-0.5 tk-label text-muted-foreground">
                            main
                          </span>
                        </div>
                      </>
                    )}
                    <FieldError
                      id="new-domain-container-error"
                      className="text-xs"
                    >
                      {domainErrors.container}
                    </FieldError>
                  </Field>
                  <Field
                    data-invalid={Boolean(domainErrors.port)}
                    className="gap-1.5"
                  >
                    <FieldLabel htmlFor="new-domain-port" className="text-xs">
                      Target port
                    </FieldLabel>
                    {selectedDomainPorts.length > 0 ? (
                      <SearchableSelect
                        id="new-domain-port"
                        value={newDomainPort}
                        onChange={(value) => {
                          setNewDomainPort(value)
                          clearDomainError("port")
                        }}
                        options={domainPortOptions}
                        placeholder="Select port..."
                      />
                    ) : (
                      <Input
                        id="new-domain-port"
                        type="number"
                        min={1}
                        max={65535}
                        inputMode="numeric"
                        value={newDomainPort}
                        onChange={(e) => {
                          setNewDomainPort(e.target.value)
                          clearDomainError("port")
                        }}
                        placeholder="e.g. 3000"
                        aria-invalid={Boolean(domainErrors.port)}
                        className="font-mono"
                      />
                    )}
                    <FieldError id="new-domain-port-error" className="text-xs">
                      {domainErrors.port}
                    </FieldError>
                  </Field>
                </>
              )}
              <Field
                data-invalid={Boolean(domainErrors.entryPoint)}
                className="gap-1.5 sm:col-span-2"
              >
                <FieldLabel
                  htmlFor="new-domain-entry-point"
                  className="text-xs"
                >
                  Entry point
                </FieldLabel>
                <SearchableSelect
                  id="new-domain-entry-point"
                  value={newDomainEntryPoint}
                  onChange={(value) => {
                    setNewDomainEntryPoint(value)
                    clearDomainError("entryPoint")
                  }}
                  options={EDGE_ENTRYPOINT_OPTIONS}
                  placeholder="Select entrypoint..."
                />
                <FieldError
                  id="new-domain-entry-point-error"
                  className="text-xs"
                >
                  {domainErrors.entryPoint}
                </FieldError>
              </Field>
            </div>

            <div className="flex items-center justify-between gap-3 border border-border/80 bg-muted/20 p-3">
              <div className="flex items-center gap-2.5">
                {newDomainHttps ? (
                  <ShieldCheckIcon className="size-4 shrink-0 text-emerald-500" />
                ) : (
                  <ShieldSlashIcon className="size-4 shrink-0 text-muted-foreground" />
                )}
                <div>
                  <div className="text-xs font-medium text-foreground">
                    {selectedEdgeEntryPoint
                      ? newDomainHttps
                        ? "TLS terminated by Traefik"
                        : "Unencrypted route"
                      : "No entrypoint selected"}
                  </div>
                  <div className="text-xs text-muted-foreground">
                    {selectedEdgeEntryPoint
                      ? `HTTPS mode follows ${selectedEdgeEntryPoint.name}`
                      : "TLS mode is derived from the selected entrypoint"}
                  </div>
                </div>
              </div>
              <span
                className={cn(
                  "px-1.5 py-0.5 tk-label",
                  !selectedEdgeEntryPoint
                    ? "bg-muted text-muted-foreground"
                    : newDomainHttps
                      ? "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                      : "bg-amber-500/10 text-amber-600 dark:text-amber-400"
                )}
              >
                {selectedEdgeEntryPoint
                  ? newDomainHttps
                    ? "HTTPS"
                    : "HTTP"
                  : "UNSET"}
              </span>
            </div>

            <DialogFooter className="gap-2">
              <Button type="submit">
                <span>Add Domain</span>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <MoveNodeDialog
        service={service}
        open={moveNodeDialogOpen}
        onOpenChange={setMoveNodeDialogOpen}
      />

      <MoveServiceDialog
        service={service}
        open={moveDialogOpen}
        onOpenChange={setMoveDialogOpen}
        // The address carries the project, so follow the service there.
        onMoved={(projectId) =>
          window.location.assign(
            `/projects/${projectId}/services/${service.id}`
          )
        }
      />

      <DeleteServiceDialog
        service={deleteDialogOpen ? service : null}
        onClose={() => setDeleteDialogOpen(false)}
        onDeleted={() =>
          window.location.assign(`/projects/${service.projectId}`)
        }
      />

      {/* Add / Edit Backup Plan Modal */}
      <Dialog open={backupModalOpen} onOpenChange={setBackupModalOpen}>
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArchiveIcon className="size-4 text-primary" />
              <span>
                {editingPlan &&
                backupConfigs.some((c) => c.id === editingPlan.id)
                  ? "Edit Backup Plan"
                  : "Create Backup Plan"}
              </span>
            </DialogTitle>
            <DialogDescription className="text-xs text-muted-foreground">
              Choose what to dump, when, and where to keep it.
            </DialogDescription>
          </DialogHeader>

          {editingPlan && (
            <form onSubmit={handleSaveModalPlan} className="space-y-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <Field className="sm:col-span-2">
                  <FieldLabel className="text-xs">Plan name</FieldLabel>
                  <Input
                    value={editingPlan.name}
                    onChange={(e) =>
                      setEditingPlan({ ...editingPlan, name: e.target.value })
                    }
                    placeholder="e.g. Postgres Daily, Redis Dump"
                    required
                    className="font-medium"
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">Target container</FieldLabel>
                  <SearchableSelect
                    value={editingPlan.targetContainer}
                    onChange={(val) =>
                      setEditingPlan({ ...editingPlan, targetContainer: val })
                    }
                    options={
                      serviceContainers.length > 0
                        ? serviceContainers.map((c) => ({
                            value: c.name,
                            label: c.name,
                            description: c.isMain
                              ? "Primary container"
                              : "Container",
                            badge: c.isMain ? "main" : undefined,
                          }))
                        : [
                            {
                              value: `tako-app-${service.slug || service.id}`,
                              label: `tako-app-${service.slug || service.id}`,
                              description: "Default service container",
                            },
                          ]
                    }
                    placeholder="Select container..."
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">
                    Database dump type
                  </FieldLabel>
                  <SearchableSelect
                    value={editingPlan.databaseType}
                    onChange={(val) =>
                      setEditingPlan({
                        ...editingPlan,
                        databaseType:
                          val as ServiceBackupConfig["databaseType"],
                      })
                    }
                    options={[
                      {
                        value: "auto",
                        label: "Auto-detect",
                        description: "Detect from container name / env",
                      },
                      {
                        value: "postgres",
                        label: "PostgreSQL (pg_dump)",
                        description: "Exports SQL dump using pg_dump",
                      },
                      {
                        value: "mysql",
                        label: "MySQL / MariaDB (mysqldump)",
                        description: "Exports SQL dump using mysqldump",
                      },
                      {
                        value: "redis",
                        label: "Redis / Valkey (rdb snapshot)",
                        description: "Captures dump.rdb via BGSAVE",
                      },
                      {
                        value: "mongodb",
                        label: "MongoDB (mongodump)",
                        description: "Exports archive using mongodump",
                      },
                      {
                        value: "none",
                        label: "None (service settings only)",
                        description: "Metadata snapshot without db dump",
                      },
                    ]}
                  />
                </Field>

                {/* Database Name & User Override */}
                {(editingPlan.databaseType === "postgres" ||
                  editingPlan.databaseType === "mysql" ||
                  editingPlan.databaseType === "mariadb" ||
                  editingPlan.databaseType === "auto") && (
                  <>
                    <Field>
                      <FieldLabel className="text-xs">
                        Database name (optional)
                      </FieldLabel>
                      <Input
                        value={editingPlan.databaseName || ""}
                        onChange={(e) =>
                          setEditingPlan({
                            ...editingPlan,
                            databaseName: e.target.value,
                          })
                        }
                        placeholder="Leave blank to use env default"
                        className="font-mono"
                      />
                    </Field>

                    <Field>
                      <FieldLabel className="text-xs">
                        Database user (optional)
                      </FieldLabel>
                      <Input
                        value={editingPlan.databaseUser || ""}
                        onChange={(e) =>
                          setEditingPlan({
                            ...editingPlan,
                            databaseUser: e.target.value,
                          })
                        }
                        placeholder="Leave blank to use env default"
                        className="font-mono"
                      />
                    </Field>
                  </>
                )}

                <Field>
                  <FieldLabel className="text-xs">
                    Destination S3 bucket
                  </FieldLabel>
                  <SearchableSelect
                    value={editingPlan.destinationBucketId}
                    onChange={(val) =>
                      setEditingPlan({
                        ...editingPlan,
                        destinationBucketId: val,
                      })
                    }
                    options={[
                      {
                        value: "",
                        label: "Default cluster bucket",
                        description:
                          settings.s3Buckets?.find((b) => b.isDefault)?.name ||
                          "Cluster fallback storage",
                      },
                      ...(settings.s3Buckets || []).map((b) => ({
                        value: b.id,
                        label: `${b.name} (${b.bucket})`,
                        description: `${b.endpoint} • ${b.region}`,
                        badge: b.isDefault ? "default" : undefined,
                      })),
                    ]}
                    placeholder="Select target bucket..."
                  />
                </Field>

                <Field>
                  <FieldLabel htmlFor="backup-cron" className="text-xs">
                    Cron schedule (UTC)
                  </FieldLabel>
                  <Input
                    id="backup-cron"
                    value={editingPlan.cronSchedule}
                    onChange={(e) =>
                      setEditingPlan({
                        ...editingPlan,
                        cronSchedule: e.target.value,
                      })
                    }
                    placeholder="0 2 * * *"
                    required
                    className="font-mono"
                  />
                </Field>

                <Field>
                  <FieldLabel htmlFor="backup-retention" className="text-xs">
                    Keep backups (days)
                  </FieldLabel>
                  <Input
                    id="backup-retention"
                    type="number"
                    min={1}
                    max={3650}
                    value={editingPlan.retentionDays || ""}
                    onChange={(e) =>
                      setEditingPlan({
                        ...editingPlan,
                        retentionDays: Number(e.target.value),
                      })
                    }
                    required
                    className="font-mono"
                  />
                </Field>

                <label className="flex items-center gap-2 text-xs sm:col-span-2">
                  <Checkbox
                    checked={editingPlan.enabled}
                    onChange={(e) =>
                      setEditingPlan({
                        ...editingPlan,
                        enabled: e.target.checked,
                      })
                    }
                  />
                  Run on this schedule
                </label>
              </div>

              {backupPlanError && (
                <p role="alert" className="text-xs text-destructive">
                  {backupPlanError}
                </p>
              )}

              <DialogFooter className="gap-2 pt-2">
                <Button type="submit" disabled={backupSaving}>
                  {backupSaving ? "Saving..." : "Save Backup Plan"}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
