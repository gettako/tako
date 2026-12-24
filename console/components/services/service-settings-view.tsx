"use client"

import * as React from "react"
import {
  AlertTriangle,
  Archive,
  Check,
  Clock,
  Cloud,
  Cpu,
  Database,
  Edit2,
  Globe,
  KeyRound,
  Loader2,
  Play,
  Plus,
  RefreshCw,
  Save,
  Server,
  ShieldCheck,
  ShieldOff,
  Trash2,
} from "lucide-react"
import { z } from "zod"
import { motion } from "motion/react"

import {
  ServiceSettingsTabs,
  serviceSettingsTabs,
} from "@/components/services/service-settings-tabs"
import { Checkbox } from "@/components/ui/checkbox"
import { formatRelativeTime } from "@/lib/adapters"
import { Button } from "@/components/ui/button"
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
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { DomainAuthDialog } from "@/components/services/domain-auth-dialog"
import { MoveNodeDialog } from "@/components/services/move-node-dialog"
import { MoveServiceDialog } from "@/components/services/move-service-dialog"
import { PasteEnvDialog } from "@/components/services/paste-env-dialog"
import { ServiceIconSettings } from "@/components/services/service-icon-settings"
import { ServiceOperatorNotes } from "@/components/services/service-operator-notes"
import { useUpdateServiceEnvVars } from "@/hooks/use-env"
import {
  formatRawEnv,
  normalizeEnvVarsPayload,
  parseDotenv,
} from "@/services/env.service"
import {
  SearchableSelect,
  type SelectOption,
} from "@/components/ui/searchable-select"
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
} from "@/types/platform"
import { failureMessage } from "@/lib/failure"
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
    deleteService,
    settings,
    registries = [],
    activeDeployingId,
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

  const [activeSection, setActiveSection] = useUrlParam(
    "section",
    serviceSettingsTabs(service.type).map((tab) => tab.id)
  )
  const [saveSuccess, setSaveSuccess] = React.useState<string | null>(null)

  // General state. Slug, description, assigned node, and restart policy are not
  // editable here: the backend PATCH does not accept them.
  const [name, setName] = React.useState(service.name)
  const [gitBranch, setGitBranch] = React.useState(service.gitBranch)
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
  const [triggerType, setTriggerType] = React.useState<"push" | "tag">(
    service.triggerType === "tag" ? "tag" : "push"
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
  const [envVars, setEnvVars] = React.useState(service.envVars || [])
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
  const [healthTestResult, setHealthTestResult] = React.useState<string | null>(
    null
  )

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
  const [deleteConfirmText, setDeleteConfirmText] = React.useState("")
  const [deleteError, setDeleteError] = React.useState<string | null>(null)
  const [isDeleting, setIsDeleting] = React.useState(false)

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
      setHealthTestResult(res.message || "Health probe succeeded.")
    } catch (err: unknown) {
      setHealthTestResult(
        err instanceof Error
          ? err.message
          : "Health probe failed to contact container port."
      )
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
      name: `Backup Plan ${nextIdx}`,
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

  // Handle delete service
  const handleConfirmDelete = async () => {
    if (deleteConfirmText !== service.name || isDeleting) return
    setDeleteError(null)
    setIsDeleting(true)
    try {
      await deleteService(service.id)
    } catch (err) {
      setDeleteError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to delete the service."
      )
      setIsDeleting(false)
      return
    }
    window.location.assign(`/projects/${service.projectId}`)
  }

  return (
    <div className="flex flex-col gap-6 lg:flex-row lg:items-start lg:gap-6">
      {/* Left Column: Vertical Sub-Menu (matching main platform settings width & transition) */}
      <ServiceSettingsTabs
        serviceType={service.type}
        activeSection={activeSection}
        onSelect={setActiveSection}
        isCollapsed={isNavCollapsed}
        onToggleCollapse={() => setIsNavCollapsed(!isNavCollapsed)}
      />

      {/* Right Column: Settings Content Panels */}
      <main className="min-w-0 flex-1">
        <motion.div
          key={activeSection}
          initial={{ opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
        >
          {/* Panel 1: General Settings */}
          {activeSection === "general" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="border-b border-border pb-4">
                <h2 className="text-sm font-semibold text-foreground">
                  General Service Settings
                </h2>
                <p className="text-xs text-muted-foreground">
                  Service name, container registry, and deploy triggers.
                </p>
              </div>

              <FieldGroup className="gap-4">
                <Field>
                  <FieldLabel className="text-xs">Service Name</FieldLabel>
                  <Input
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    className="text-xs"
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">
                    Private Container Registry
                  </FieldLabel>
                  <SearchableSelect
                    value={registryId}
                    onChange={(val) => setRegistryId(val)}
                    options={[
                      {
                        value: "",
                        label: "Auto-detect / Public Registry",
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
                    searchPlaceholder="Search registry..."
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
                        className="font-mono text-xs"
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
                        placeholder="docker-compose.yml"
                        disabled={!gitRepo.trim()}
                        className="font-mono text-xs"
                      />
                      {gitRepo.trim() && !composePath.trim() && (
                        <FieldDescription className="text-xs">
                          Uses the first of docker-compose.yml,
                          docker-compose.yaml, compose.yml and compose.yaml in
                          the repository root.
                          {lastComposeFile &&
                            ` The last deploy used ${lastComposeFile}.`}
                        </FieldDescription>
                      )}
                    </Field>
                  </div>
                )}

                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel className="text-xs">
                      Git Tracking Branch
                    </FieldLabel>
                    <Input
                      value={gitBranch}
                      onChange={(e) => setGitBranch(e.target.value)}
                      className="font-mono text-xs"
                    />
                  </Field>
                </div>

                {/* Deploy Triggers (Monorepo Watch Paths & Tag Releases) */}
                <div className="space-y-4 border-t border-border pt-4">
                  <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                      <span className="text-xs font-semibold text-foreground">
                        Deploy Triggers
                      </span>
                      <p className="text-xs text-muted-foreground">
                        Filter webhook deployments by changed file paths in a
                        monorepo or trigger only on matching Git tags.
                      </p>
                    </div>
                    <fieldset
                      aria-label="Deploy trigger type"
                      className="inline-flex gap-0.5"
                    >
                      <button
                        type="button"
                        onClick={() => setTriggerType("push")}
                        className={cn(
                          "px-2.5 py-1 text-xs font-medium transition-colors",
                          triggerType === "push"
                            ? "bg-muted font-semibold text-foreground"
                            : "text-muted-foreground hover:text-foreground"
                        )}
                      >
                        On Push
                      </button>
                      <button
                        type="button"
                        onClick={() => setTriggerType("tag")}
                        className={cn(
                          "px-2.5 py-1 text-xs font-medium transition-colors",
                          triggerType === "tag"
                            ? "bg-muted font-semibold text-foreground"
                            : "text-muted-foreground hover:text-foreground"
                        )}
                      >
                        On Tag
                      </button>
                    </fieldset>
                  </div>

                  {triggerType === "push" ? (
                    <Field>
                      <FieldLabel
                        htmlFor="service-watch-paths"
                        className="text-xs"
                      >
                        Watch Paths (comma-separated globs)
                      </FieldLabel>
                      <Input
                        id="service-watch-paths"
                        value={watchPathsText}
                        onChange={(e) => setWatchPathsText(e.target.value)}
                        placeholder="apps/web/**, packages/ui/**"
                        className="font-mono text-xs"
                      />
                      <p className="text-xs text-muted-foreground">
                        Leave blank to deploy on every push to{" "}
                        <span className="font-mono">{gitBranch || "main"}</span>
                        . Pushes that do not match any path are recorded as{" "}
                        <span className="font-mono">skipped</span>.
                      </p>
                    </Field>
                  ) : (
                    <Field>
                      <FieldLabel
                        htmlFor="service-tag-pattern"
                        className="text-xs"
                      >
                        Tag Pattern (glob)
                      </FieldLabel>
                      <Input
                        id="service-tag-pattern"
                        value={tagPattern}
                        onChange={(e) => setTagPattern(e.target.value)}
                        placeholder="v*"
                        className="font-mono text-xs"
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
                    <FieldLabel className="text-xs">Target Node</FieldLabel>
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
                      searchPlaceholder="Search nodes"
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
                  size="sm"
                  onClick={handleSaveGeneral}
                  disabled={isSavingGeneral}
                  className="gap-2 text-xs"
                >
                  {saveSuccess === "general" ? (
                    <>
                      <Check className="size-3.5 text-white" />
                      <span>Saved</span>
                    </>
                  ) : (
                    <>
                      <Save className="size-3.5" />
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
          {activeSection === "domains" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="border-b border-border pb-4">
                <h2 className="text-sm font-semibold text-foreground">
                  Domains & routing
                </h2>
                <p className="text-xs text-muted-foreground">
                  Manage hostnames, public and internal paths, entrypoints, and
                  TLS termination.
                </p>
              </div>

              {targetNode && domainsNotRouted(targetNode) && (
                <output className="flex items-start gap-2 border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-400">
                  <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                  <span>
                    {blocksNewDomains(targetNode)
                      ? `${targetNode.name}: ${NO_INGRESS_REASON} Domains listed here are not routed.`
                      : `Traefik on ${targetNode.name} is not running, so the domains below are not routed until it is back.`}
                  </span>
                </output>
              )}

              {/* Domains List */}
              <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-foreground">
                      Configured Domains &amp; Routes
                    </span>
                    <span className="bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">
                      {domains.length}
                    </span>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => setAddDomainDialogOpen(true)}
                    disabled={blocksNewDomains(targetNode)}
                    title={
                      blocksNewDomains(targetNode)
                        ? NO_INGRESS_REASON
                        : undefined
                    }
                    className="gap-1.5 text-xs"
                  >
                    <Plus className="size-3.5" />
                    <span>Add Domain</span>
                  </Button>
                </div>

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
                                  <ShieldCheck className="size-3 shrink-0" />
                                ) : (
                                  <ShieldOff className="size-3 shrink-0" />
                                )}
                                <span>
                                  {secure ? certificate.text : "TLS disabled"}
                                </span>
                              </span>
                            )}
                            <span>Path: {path}</span>
                            <span>→ Internal: {internalPath}</span>
                            <span>Entry: {entryPoint}</span>
                            <span>
                              Container: {targetContainer?.name ?? "unset"}
                            </span>
                            <span>
                              Port: {dom.targetPort}/
                              {dom.targetProtocol ?? "tcp"}
                            </span>
                          </div>
                        </div>

                        <div className="flex shrink-0 items-center gap-2">
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() => setAuthDomain(dom.domain)}
                            aria-label={`Password protection for ${dom.domain}`}
                            className="gap-1.5 text-xs"
                          >
                            <KeyRound className="size-3.5" />
                            {isProtected ? "Edit password" : "Set password"}
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-xs"
                            disabled={dom.isPrimary && domains.length === 1}
                            onClick={() => handleDeleteDomain(dom.id)}
                            className="text-muted-foreground hover:text-destructive"
                            title="Delete domain"
                          >
                            <Trash2 className="size-3.5" />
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
                  onClose={() => setAuthDomain(null)}
                />
              )}
            </div>
          )}

          {/* Panel 3: Compute & Resources (Spec CPU & RAM per container) */}
          {activeSection === "specs" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="border-b border-border pb-4">
                <h2 className="text-sm font-semibold text-foreground">
                  CPU and memory per container
                </h2>
                <p className="text-xs text-muted-foreground">
                  Configure hard CPU and memory limits and the replica count.
                </p>
              </div>

              <div className="space-y-5">
                {/* CPU Limits */}
                <div className="space-y-3 border-t border-border pt-4 first:border-t-0 first:pt-0">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <Cpu className="size-4 text-primary" />
                      <span className="text-xs font-bold text-foreground">
                        CPU Allocation per Container
                      </span>
                    </div>
                    <span className="font-mono text-xs font-semibold text-primary">
                      {specs.cpuLimit > 0
                        ? `Limit: ${specs.cpuLimit} vCPU`
                        : "No limit"}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">
                        CPU Hard Limit (vCPU)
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
                        className="font-mono text-xs"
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
                      <Server className="size-4 text-emerald-500" />
                      <span className="text-xs font-bold text-foreground">
                        Memory (RAM) Allocation per Container
                      </span>
                    </div>
                    <span className="font-mono text-xs font-semibold text-emerald-500">
                      {specs.memoryLimitMb > 0
                        ? `Limit: ${specs.memoryLimitMb} MB`
                        : "No limit"}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">
                        Memory Hard Limit (MB)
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
                        className="font-mono text-xs"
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
                      Container Replicas (Instances)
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
                      className="font-mono text-xs"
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
                        <span>CPU limit share:</span>{" "}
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
                        <span>RAM limit share:</span>{" "}
                        <span className="font-bold text-emerald-500">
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
                <Button
                  type="button"
                  size="sm"
                  onClick={handleSaveSpecs}
                  className="gap-2 text-xs"
                >
                  {saveSuccess === "specs" ? (
                    <>
                      <Check className="size-3.5 text-white" />
                      <span>Specs Saved</span>
                    </>
                  ) : (
                    <>
                      <Save className="size-3.5" />
                      <span>Save limits</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel 4: Environment Variables */}
          {activeSection === "env" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="flex flex-col gap-3 border-b border-border pb-4 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <h2 className="text-sm font-semibold text-foreground">
                    Environment Variables
                  </h2>
                </div>

                {/* Mode switch */}
                <div className="flex gap-0.5 font-mono text-xs">
                  <button
                    type="button"
                    onClick={() => setEnvMode("kv")}
                    className={cn(
                      "px-3 py-1 transition-colors",
                      envMode === "kv"
                        ? "bg-card font-semibold text-foreground"
                        : "text-muted-foreground hover:text-foreground"
                    )}
                  >
                    Key-Value
                  </button>
                  <button
                    type="button"
                    onClick={() => setEnvMode("raw")}
                    className={cn(
                      "px-3 py-1 transition-colors",
                      envMode === "raw"
                        ? "bg-card font-semibold text-foreground"
                        : "text-muted-foreground hover:text-foreground"
                    )}
                  >
                    Raw .env
                  </button>
                </div>
              </div>

              {envMode === "kv" ? (
                <div className="space-y-3">
                  {envVars.map((item, idx) => (
                    <div key={idx} className="flex items-center gap-2">
                      <Input
                        value={item.key}
                        onChange={(e) => {
                          const next = [...envVars]
                          next[idx].key = e.target.value
                          setEnvVars(next)
                        }}
                        placeholder="KEY"
                        className="flex-1 font-mono text-xs"
                      />
                      <span className="font-mono text-muted-foreground">=</span>
                      <div className="relative flex-1">
                        <Input
                          type={item.isSecret ? "password" : "text"}
                          value={item.value}
                          onChange={(e) => {
                            const next = [...envVars]
                            next[idx].value = e.target.value
                            setEnvVars(next)
                          }}
                          placeholder="VALUE"
                          className="font-mono text-xs"
                        />
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        onClick={() =>
                          setEnvVars(envVars.filter((_, i) => i !== idx))
                        }
                        className="text-muted-foreground hover:text-destructive"
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  ))}

                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        setEnvVars([
                          ...envVars,
                          { key: "", value: "", isSecret: false },
                        ])
                      }
                      className="gap-1.5 font-mono text-xs"
                    >
                      <Plus className="size-3.5" />
                      <span>Add Variable</span>
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setPasteOpen(true)}
                      className="font-mono text-xs"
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
                <RefreshCw className="mt-0.5 size-3.5 shrink-0" />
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
                  <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                  <span>{envSaveError}</span>
                </div>
              )}

              <div className="flex items-center justify-end border-t border-border pt-4">
                <Button
                  type="button"
                  size="sm"
                  disabled={updateEnvMutation.isPending || isServiceDeploying}
                  onClick={handleSaveEnv}
                  className="gap-2 text-xs"
                >
                  {updateEnvMutation.isPending ? (
                    <>
                      <Loader2 className="size-3.5 animate-spin" />
                      <span>Saving & Redeploying...</span>
                    </>
                  ) : isServiceDeploying ? (
                    <>
                      <Loader2 className="size-3.5 animate-spin" />
                      <span>Deployment in Progress...</span>
                    </>
                  ) : saveSuccess === "env" ? (
                    <>
                      <Check className="size-3.5 text-white" />
                      <span>Variables Saved</span>
                    </>
                  ) : (
                    <>
                      <Save className="size-3.5" />
                      <span>Save Variables</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel 4b: Storage & Persistent Volumes */}
          {activeSection === "volumes" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="flex flex-col gap-3 border-b border-border pb-4 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <h2 className="text-sm font-semibold text-foreground">
                    Storage & Persistent Volumes
                  </h2>
                  <p className="text-xs text-muted-foreground">
                    Configure named Docker volumes and host bind mounts that
                    persist data across container redeployments.
                  </p>
                </div>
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
                  className="gap-1.5 font-mono text-xs"
                >
                  <Plus className="size-3.5" />
                  <span>Add Volume</span>
                </Button>
              </div>

              {volumesError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-500"
                >
                  <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                  <span>{volumesError}</span>
                </div>
              )}

              {volumes.length === 0 ? (
                <div className="border border-dashed border-border p-6 text-center text-xs text-muted-foreground">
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
                          { value: "bind", label: "bind" },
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
                        className="sm:col-span-3"
                        triggerClassName="h-8 px-2 font-mono"
                      />

                      <Input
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
                        className="h-8 font-mono text-xs sm:col-span-3"
                      />

                      <Input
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
                        className="h-8 font-mono text-xs sm:col-span-3"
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
                          size="icon-xs"
                          onClick={() =>
                            setVolumes((prev) =>
                              prev.filter((_, i) => i !== idx)
                            )
                          }
                          className="text-muted-foreground hover:text-destructive"
                        >
                          <Trash2 className="size-3.5" />
                          <span className="sr-only">Remove volume</span>
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}

              <div className="flex items-center justify-end border-t border-border pt-4">
                <Button
                  type="button"
                  size="sm"
                  disabled={isSavingVolumes}
                  onClick={() => void handleSaveVolumes()}
                  className="gap-2 text-xs"
                >
                  {isSavingVolumes ? (
                    <>
                      <Loader2 className="size-3.5 animate-spin" />
                      <span>Saving Volumes...</span>
                    </>
                  ) : saveSuccess === "volumes" ? (
                    <>
                      <Check className="size-3.5 text-white" />
                      <span>Volumes Saved</span>
                    </>
                  ) : (
                    <>
                      <Save className="size-3.5" />
                      <span>Save Volumes</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel 5: Networking & Ports */}
          {activeSection === "networking" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="border-b border-border pb-4">
                <h2 className="text-sm font-semibold text-foreground">
                  Networking & Port Mappings
                </h2>
                <p className="text-xs text-muted-foreground">
                  Configure container port ingress forwarding and network
                  isolation.
                </p>
              </div>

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
                      App Port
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
                        className="max-w-40 font-mono text-xs"
                      />
                      <Button type="submit" size="sm" className="h-9 text-xs">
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
                          <strong className="text-emerald-500">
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
                        size="icon-xs"
                        onClick={() => handleDeletePort(idx)}
                        className="text-muted-foreground hover:text-destructive"
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    </div>
                  ))}
                </div>

                {portError && (
                  <div
                    role="alert"
                    className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-500"
                  >
                    <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                    <span>{portError}</span>
                  </div>
                )}

                {/* Add Port Form using shadcn Field, Input, and SearchableSelect */}
                <div className="flex flex-col gap-2.5 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-end">
                  <Field className="flex-1">
                    <FieldLabel className="text-xs">Host Port</FieldLabel>
                    <Input
                      type="number"
                      aria-label="Host Port"
                      value={newHostPort}
                      onChange={(e) => {
                        setNewHostPort(e.target.value)
                        setPortError(null)
                      }}
                      placeholder="53"
                      className="font-mono text-xs"
                    />
                  </Field>
                  <Field className="flex-1">
                    <FieldLabel className="text-xs">Container Port</FieldLabel>
                    <Input
                      type="number"
                      aria-label="Container Port"
                      value={newContainerPort}
                      onChange={(e) => {
                        setNewContainerPort(e.target.value)
                        setPortError(null)
                      }}
                      placeholder="53"
                      className="font-mono text-xs"
                    />
                  </Field>
                  <Field className="flex-1">
                    <FieldLabel className="text-xs">
                      Host IP (Optional)
                    </FieldLabel>
                    <Input
                      aria-label="Host IP"
                      value={newHostIp}
                      onChange={(e) => {
                        setNewHostIp(e.target.value)
                        setPortError(null)
                      }}
                      placeholder="0.0.0.0"
                      className="font-mono text-xs"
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
                    className="h-9 shrink-0 gap-1 text-xs"
                  >
                    <Plus className="size-3.5" />
                    <span>Bind Port</span>
                  </Button>
                </div>
              </div>
            </div>
          )}

          {/* Panel 6: Health Checks */}
          {activeSection === "health" && (
            <div className="tk-enter space-y-6 border border-border bg-card p-5 sm:p-6">
              <div className="border-b border-border pb-4">
                <h2 className="text-sm font-semibold text-foreground">
                  Container Health Check Probes
                </h2>
                <p className="text-xs text-muted-foreground">
                  Define HTTP or TCP health checks run by the agent on the node.
                </p>
              </div>

              <div className="flex items-center justify-between border-t border-border pt-4 text-xs first:border-t-0 first:pt-0">
                <div>
                  <div className="font-semibold text-foreground">
                    Enable Periodic Health Checks
                  </div>
                  <div className="text-xs text-muted-foreground">
                    After consecutive probe failures the container is marked
                    unhealthy. Probes do not restart it.
                  </div>
                </div>
                <button
                  type="button"
                  aria-label="Toggle periodic health checks"
                  onClick={() => setHealthEnabled(!healthEnabled)}
                  className={cn(
                    "relative inline-flex h-5 w-9 shrink-0 cursor-pointer border-2 border-transparent transition-colors",
                    healthEnabled ? "bg-emerald-500" : "bg-muted"
                  )}
                >
                  <span
                    className={cn(
                      "pointer-events-none inline-block size-4 transform bg-white transition-transform",
                      healthEnabled ? "translate-x-4" : "translate-x-0"
                    )}
                  />
                </button>
              </div>

              {healthEnabled && (
                <FieldGroup className="gap-4">
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    <Field>
                      <FieldLabel className="text-xs">
                        HTTP Probe Path
                      </FieldLabel>
                      <Input
                        value={healthPath}
                        onChange={(e) => setHealthPath(e.target.value)}
                        placeholder="/healthz"
                        className="font-mono text-xs"
                      />
                    </Field>
                    <Field>
                      <FieldLabel className="text-xs">
                        Probe Target Port
                      </FieldLabel>
                      <Input
                        type="number"
                        value={healthPort}
                        onChange={(e) => setHealthPort(e.target.value)}
                        placeholder="8443"
                        className="font-mono text-xs"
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
                        className="font-mono text-xs"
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
                        className="font-mono text-xs"
                      />
                    </Field>
                    <Field>
                      <FieldLabel className="text-xs">
                        Failure Retries
                      </FieldLabel>
                      <Input
                        type="number"
                        value={healthRetries}
                        onChange={(e) => setHealthRetries(e.target.value)}
                        className="font-mono text-xs"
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
                        className="gap-1.5 font-mono text-xs"
                      >
                        <RefreshCw
                          className={cn(
                            "size-3.5",
                            testingHealth && "animate-spin"
                          )}
                        />
                        <span>
                          {testingHealth
                            ? "Probing..."
                            : "Test Health Probe Now"}
                        </span>
                      </Button>
                    </div>

                    {healthTestResult && (
                      <div className="border border-emerald-500/30 bg-emerald-500/10 p-2.5 font-mono text-xs text-emerald-400">
                        {healthTestResult}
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
                <Button
                  type="button"
                  size="sm"
                  onClick={handleSaveHealth}
                  className="gap-2 text-xs"
                >
                  {saveSuccess === "health" ? (
                    <>
                      <Check className="size-3.5 text-white" />
                      <span>Health Settings Saved</span>
                    </>
                  ) : (
                    <>
                      <Save className="size-3.5" />
                      <span>Save Health Settings</span>
                    </>
                  )}
                </Button>
              </div>
            </div>
          )}

          {/* Panel: Backups & S3 Storage (Table & Modal Workflow) */}
          {activeSection === "backups" && (
            <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <h2 className="text-sm font-semibold text-foreground">
                    Database & Container Backups
                  </h2>
                  <p className="text-xs text-muted-foreground">
                    Database dumps to S3 or local disk, on a schedule or when
                    you press Run.
                  </p>
                </div>
                <Button
                  type="button"
                  size="sm"
                  // Saving replaces the whole list, so it needs the list first.
                  disabled={!initialBackupConfigs}
                  onClick={handleOpenAddBackupModal}
                  className="gap-1.5 self-start text-xs sm:self-auto"
                >
                  <Plus className="size-3.5" />
                  <span>Add Backup Plan</span>
                </Button>
              </div>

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
                  <RefreshCw className="mr-2 size-4 animate-spin" />
                  <span>Loading backup configurations...</span>
                </div>
              ) : !initialBackupConfigs ? null : backupConfigs.length === 0 ? (
                <div className="border border-dashed border-border p-8 text-center">
                  <Database className="mx-auto size-8 text-muted-foreground" />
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
                    className="mt-4 gap-1.5 text-xs"
                  >
                    <Plus className="size-3.5" />
                    <span>Create First Plan</span>
                  </Button>
                </div>
              ) : (
                <div className="-mx-5 overflow-hidden border-y border-border sm:-mx-6">
                  <div className="overflow-x-auto">
                    <table className="table-bleed w-full text-left text-xs whitespace-nowrap">
                      <thead className="border-b border-border tk-label text-muted-foreground">
                        <tr>
                          <th className="px-3 py-3 font-medium">Last run</th>
                          <th className="px-3 py-3 font-medium">Plan Name</th>
                          <th className="px-3 py-3 font-medium">Schedule</th>
                          <th className="px-3 py-3 font-medium">
                            Container & Type
                          </th>
                          <th className="px-3 py-3 font-medium">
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
                              <td className="px-3 py-3 text-muted-foreground">
                                {lastBackupRun(plan)}
                              </td>

                              <td className="px-3 py-3 font-semibold text-foreground">
                                <div className="flex items-center gap-1.5">
                                  <span>{plan.name}</span>
                                </div>
                              </td>

                              <td className="px-3 py-3 text-muted-foreground">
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

                              <td className="px-3 py-3 font-mono text-xs">
                                <div className="flex items-center gap-1.5">
                                  <span className="max-w-[96px] truncate text-foreground">
                                    {plan.targetContainer}
                                  </span>
                                  <span className="bg-muted px-1.5 py-0.5 tk-label text-muted-foreground">
                                    {plan.databaseType}
                                  </span>
                                </div>
                              </td>

                              <td className="px-3 py-3 font-mono text-xs text-muted-foreground">
                                <div className="flex items-center gap-1">
                                  <Cloud className="size-3 shrink-0 text-primary" />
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
                                    variant="outline"
                                    size="sm"
                                    disabled={triggeringBackupId === plan.id}
                                    onClick={() =>
                                      handleTriggerBackupNow(plan.id)
                                    }
                                    title="Run Backup Now"
                                    className="h-7 gap-1 px-2 font-mono text-xs"
                                  >
                                    {triggeringBackupId === plan.id ? (
                                      <Loader2 className="size-3 animate-spin" />
                                    ) : (
                                      <Play className="size-3 fill-current" />
                                    )}
                                    <span>
                                      {triggeringBackupId === plan.id
                                        ? "Dumping..."
                                        : "Run"}
                                    </span>
                                  </Button>

                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    onClick={() =>
                                      handleOpenEditBackupModal(plan)
                                    }
                                    title="Edit Configuration"
                                    className="h-7 w-7 p-0"
                                  >
                                    <Edit2 className="size-3 text-muted-foreground" />
                                  </Button>

                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    disabled={backupSaving}
                                    onClick={() =>
                                      handleRemoveBackupPlan(plan.id)
                                    }
                                    title="Delete Plan"
                                    className="h-7 w-7 p-0 text-destructive hover:bg-destructive/10 hover:text-destructive"
                                  >
                                    <Trash2 className="size-3" />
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

          {/* Panel 7: Danger Zone */}
          {activeSection === "danger" && (
            <div className="tk-enter space-y-6 border border-destructive/40 bg-card p-5 sm:p-6">
              <div className="border-b border-destructive/30 pb-4">
                <h2 className="text-sm font-semibold text-destructive">
                  Danger Zone
                </h2>
                <p className="text-xs text-muted-foreground">
                  Irreversible operations. Proceed with extreme caution.
                </p>
              </div>

              <div className="space-y-4">
                <div className="flex flex-col gap-3 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-center sm:justify-between">
                  <div>
                    <div className="text-xs font-bold text-foreground">
                      Move to another project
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
                    className="text-xs"
                  >
                    Move service
                  </Button>
                </div>

                {nodes.length > 1 && !notDeployed && (
                  <div className="flex flex-col gap-3 border-t border-border pt-4 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                      <div className="text-xs font-bold text-foreground">
                        Move to another node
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
                      className="text-xs"
                    >
                      Move to node
                    </Button>
                  </div>
                )}

                <div className="flex flex-col gap-3 border-t border-border pt-4 first:border-t-0 first:pt-0 sm:flex-row sm:items-center sm:justify-between">
                  <div>
                    <div className="text-xs font-bold text-destructive">
                      Delete this Service
                    </div>
                    <div className="text-xs text-muted-foreground">
                      Deletes the service, stops its containers, and deletes its
                      metric history.
                    </div>
                  </div>
                  <Button
                    type="button"
                    variant="destructive"
                    size="sm"
                    onClick={() => setDeleteDialogOpen(true)}
                    className="text-xs"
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
            <DialogTitle className="flex items-center gap-2 text-sm font-bold">
              <Globe className="size-4 text-primary" />
              <span>Add Domain Route</span>
            </DialogTitle>
            <DialogDescription className="text-xs text-muted-foreground">
              Route a public host and path to a declared container port through
              a configured entrypoint.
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
                  Domain Name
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
                  className="font-mono text-xs"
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
                  className="font-mono text-xs"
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
                  Internal Path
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
                  className="font-mono text-xs"
                />
                <FieldError
                  id="new-domain-internal-path-error"
                  className="text-xs"
                >
                  {domainErrors.internalPath}
                </FieldError>
              </Field>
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
                      Target Container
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
                      searchPlaceholder="Search containers..."
                    />
                  </>
                ) : (
                  <>
                    <FieldLabel className="text-xs">
                      Target Container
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
                <FieldError id="new-domain-container-error" className="text-xs">
                  {domainErrors.container}
                </FieldError>
              </Field>
              <Field
                data-invalid={Boolean(domainErrors.port)}
                className="gap-1.5"
              >
                <FieldLabel htmlFor="new-domain-port" className="text-xs">
                  Target Port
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
                    searchPlaceholder="Search ports..."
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
                    className="font-mono text-xs"
                  />
                )}
                <FieldError id="new-domain-port-error" className="text-xs">
                  {domainErrors.port}
                </FieldError>
              </Field>
              <Field
                data-invalid={Boolean(domainErrors.entryPoint)}
                className="gap-1.5 sm:col-span-2"
              >
                <FieldLabel
                  htmlFor="new-domain-entry-point"
                  className="text-xs"
                >
                  Entry Point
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
                  searchPlaceholder="Search entrypoints..."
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
                  <ShieldCheck className="size-4 shrink-0 text-emerald-500" />
                ) : (
                  <ShieldOff className="size-4 shrink-0 text-muted-foreground" />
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
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setAddDomainDialogOpen(false)}
                className="text-xs"
              >
                Cancel
              </Button>
              <Button type="submit" size="sm" className="gap-1.5 text-xs">
                <Plus className="size-3.5" />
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

      {/* Delete Service Confirmation Modal */}
      <Dialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <AlertTriangle className="size-4" />
              <span>Confirm Service Deletion</span>
            </DialogTitle>
            <DialogDescription className="text-xs text-muted-foreground">
              This will permanently remove the service from the cluster.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            <div className="border border-destructive/30 bg-destructive/5 px-3 py-3">
              <p className="text-xs leading-relaxed text-muted-foreground">
                Deleting this service stops all running containers, removes its
                routes and domains, and deletes metric history. This action
                cannot be undone.
              </p>
            </div>

            <div className="space-y-1.5">
              <span className="block tk-label text-muted-foreground">
                Service name
              </span>
              <div className="border border-border/80 bg-muted/20 px-3 py-2.5">
                <strong className="block font-mono text-xs leading-relaxed font-semibold break-all text-foreground">
                  {service.name}
                </strong>
              </div>
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="delete-service-confirmation"
                className="text-xs font-medium text-foreground"
              >
                Type the service name to confirm
              </label>
              <Input
                id="delete-service-confirmation"
                value={deleteConfirmText}
                onChange={(e) => setDeleteConfirmText(e.target.value)}
                placeholder={service.name}
                aria-label="Service name confirmation"
                autoComplete="off"
                className="font-mono text-xs"
              />
            </div>

            {deleteError && (
              <p role="alert" className="text-xs text-destructive">
                {deleteError}
              </p>
            )}
          </div>

          <DialogFooter className="gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isDeleting}
              onClick={() => {
                setDeleteDialogOpen(false)
                setDeleteConfirmText("")
                setDeleteError(null)
              }}
              className="text-xs"
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={deleteConfirmText !== service.name || isDeleting}
              onClick={handleConfirmDelete}
              className="text-xs"
            >
              {isDeleting ? "Deleting..." : "Permanently Delete"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Add / Edit Backup Plan Modal */}
      <Dialog open={backupModalOpen} onOpenChange={setBackupModalOpen}>
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-sm font-bold">
              <Archive className="size-4 text-primary" />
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
                  <FieldLabel className="text-xs">Plan Name</FieldLabel>
                  <Input
                    value={editingPlan.name}
                    onChange={(e) =>
                      setEditingPlan({ ...editingPlan, name: e.target.value })
                    }
                    placeholder="e.g. Postgres Daily, Redis Dump"
                    required
                    className="text-xs font-medium"
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">Target Container</FieldLabel>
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
                    searchPlaceholder="Search container..."
                  />
                </Field>

                <Field>
                  <FieldLabel className="text-xs">
                    Database Dump Type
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
                        Database Name (Optional)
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
                        className="font-mono text-xs"
                      />
                    </Field>

                    <Field>
                      <FieldLabel className="text-xs">
                        Database User (Optional)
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
                        className="font-mono text-xs"
                      />
                    </Field>
                  </>
                )}

                <Field>
                  <FieldLabel className="text-xs">
                    Destination S3 Bucket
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
                        label: "Default Cluster Bucket",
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
                    searchPlaceholder="Search S3 buckets..."
                  />
                </Field>

                <Field>
                  <FieldLabel htmlFor="backup-cron" className="text-xs">
                    Cron Schedule (UTC)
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
                    className="font-mono text-xs"
                  />
                </Field>

                <Field>
                  <FieldLabel htmlFor="backup-retention" className="text-xs">
                    Keep Backups (days)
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
                    className="font-mono text-xs"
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
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setBackupModalOpen(false)}
                  className="text-xs"
                >
                  Cancel
                </Button>
                <Button
                  type="submit"
                  size="sm"
                  disabled={backupSaving}
                  className="text-xs"
                >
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
