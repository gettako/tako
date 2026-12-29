"use client"

import * as React from "react"
import {
  ArrowCircleUpIcon,
  ArrowsClockwiseIcon,
  CaretDownIcon,
  CaretRightIcon,
  CheckIcon,
  FileCodeIcon,
  FloppyDiskIcon,
  FolderIcon,
  FolderOpenIcon,
  HardDrivesIcon,
  PlusIcon,
  PowerIcon,
  TrashIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"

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
import { Input } from "@/components/ui/input"
import { NODE_ROLE, type ClusterNode } from "@/types/platform"
import {
  useDeleteNodeTraefikFile,
  useNodeTraefikFile,
  useNodeTraefikFiles,
  useNodeTraefikVersion,
  useReloadNodeTraefik,
  useSaveNodeTraefikFile,
  useUpgradeNodeTraefik,
} from "@/hooks/use-domain"
import { NEW_FILE_STARTER_TEMPLATE } from "@/services/domain.service"
import { checkYaml } from "@/services/yaml.service"
import { confirmAction } from "@/lib/confirm"
import { cn } from "@/lib/utils"

interface NodeTraefikConfigViewProps {
  node: ClusterNode
}

export function NodeTraefikConfigView({ node }: NodeTraefikConfigViewProps) {
  const isMaster = node.role === NODE_ROLE.MASTER

  const {
    data: rawFiles = [],
    isFetching: isFetchingList,
    error: listError,
    refetch: fetchFiles,
  } = useNodeTraefikFiles(node.id)

  const files = React.useMemo(() => {
    return isMaster ? rawFiles : rawFiles.filter((f) => f.name !== "tako.yml")
  }, [rawFiles, isMaster])

  const [selectedFileName, setSelectedFileName] =
    React.useState<string>("traefik.yml")

  React.useEffect(() => {
    if (files.length > 0 && !files.some((f) => f.name === selectedFileName)) {
      setSelectedFileName(files[0].name)
    }
  }, [files, selectedFileName])

  const {
    data: fileData,
    isLoading: isLoadingFile,
    error: fileError,
    refetch: fetchFile,
  } = useNodeTraefikFile(node.id, selectedFileName)

  const [errorMessage, setErrorMessage] = React.useState<string | null>(null)
  const [saveError, setSaveError] = React.useState<string | null>(null)

  // The edits remember the content they started from, to notice a change on the node.
  const [edits, setEdits] = React.useState<{
    fileName: string
    base: string
    content: string
  } | null>(null)
  const openEdits = edits?.fileName === selectedFileName ? edits : null
  const fileContent = openEdits?.content ?? fileData?.content ?? ""
  const isDirty = openEdits !== null && openEdits.content !== openEdits.base

  const handleEdit = (content: string) => {
    setSaveError(null)
    setEdits({
      fileName: selectedFileName,
      base: openEdits?.base ?? fileData?.content ?? "",
      content,
    })
  }

  const canLeaveEdits = async () =>
    !isDirty ||
    (await confirmAction({
      title: `Discard your changes to ${selectedFileName}?`,
      description: "They have not been saved to the node.",
      label: "Discard changes",
      destructive: true,
    }))

  const selectFile = async (fileName: string) => {
    if (fileName === selectedFileName || !(await canLeaveEdits())) return
    setEdits(null)
    setErrorMessage(null)
    setSaveError(null)
    setSelectedFileName(fileName)
  }

  const handleRefresh = async () => {
    if (!(await canLeaveEdits())) return
    setErrorMessage(null)
    setSaveError(null)
    const [, file] = await Promise.all([fetchFiles(), fetchFile()])
    if (!file.error) setEdits(null)
  }

  const saveFileMutation = useSaveNodeTraefikFile(node.id)
  const deleteFileMutation = useDeleteNodeTraefikFile(node.id)
  const traefikVersion = useNodeTraefikVersion(node.id, node.agentConnected)
  const runningVersion = traefikVersion.data?.current ?? ""
  const pinnedVersion = traefikVersion.data?.pinned ?? ""
  const alreadyCurrent =
    Boolean(runningVersion) && runningVersion === pinnedVersion
  const upgradeTraefikMutation = useUpgradeNodeTraefik(node.id)

  const [saveSuccess, setSaveSuccess] = React.useState(false)
  const [upgradeSuccess, setUpgradeSuccess] = React.useState(false)
  const [upgradeConfirmOpen, setUpgradeConfirmOpen] = React.useState(false)

  // traefik.yml is read when Traefik starts, so a save waits for a restart.
  const reloadMutation = useReloadNodeTraefik(node.id)
  const [savedStatic, setSavedStatic] = React.useState(false)
  const [reloaded, setReloaded] = React.useState(false)
  const handleReload = async () => {
    const ok = await confirmAction({
      title: `Restart Traefik on ${node.name}?`,
      description:
        "Traefik reads traefik.yml again. Sites on this node are unreachable for a few seconds. With a mistake in traefik.yml, Traefik does not come back and they stay offline until it is fixed.",
      label: "Restart Traefik",
      destructive: true,
    })
    if (!ok) return
    setErrorMessage(null)
    setReloaded(false)
    try {
      await reloadMutation.mutateAsync()
      setSavedStatic(false)
      setReloaded(true)
      setTimeout(() => setReloaded(false), 5000)
    } catch (err: unknown) {
      setErrorMessage(
        err instanceof Error ? err.message : "Traefik could not be restarted"
      )
    }
  }

  // Dynamic directory collapse toggle
  const [isDynamicOpen, setIsDynamicOpen] = React.useState(true)

  // Create new file modal state
  const [isCreateOpen, setIsCreateOpen] = React.useState(false)
  const [newFileName, setNewFileName] = React.useState("")
  const [createError, setCreateError] = React.useState<string | null>(null)

  const shownError =
    errorMessage ?? listError?.message ?? fileError?.message ?? null
  const [isChecking, setIsChecking] = React.useState(false)
  const isSaving = isChecking || saveFileMutation.isPending
  const isUpgradingTraefik = upgradeTraefikMutation.isPending

  const handleUpgradeTraefik = async () => {
    setUpgradeConfirmOpen(false)
    setErrorMessage(null)
    try {
      await upgradeTraefikMutation.mutateAsync()
      setUpgradeSuccess(true)
      setTimeout(() => setUpgradeSuccess(false), 3000)
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : "Failed to upgrade Traefik"
      setErrorMessage(msg)
    }
  }

  const selectedFileMeta = React.useMemo(() => {
    return files.find((f) => f.name === selectedFileName)
  }, [files, selectedFileName])

  const handleSave = async () => {
    if (!openEdits) return
    const { fileName, base, content } = openEdits
    setSaveError(null)
    setIsChecking(true)
    try {
      const latest = await fetchFile()
      if (latest.error) throw latest.error
      if (
        latest.data?.content !== base &&
        !(await confirmAction({
          title: `${fileName} changed on the node`,
          description:
            "Someone or a deployment changed it after you opened it. Saving replaces that version with yours. To see it first, copy your changes and refresh.",
          label: "Replace it",
          destructive: true,
        }))
      ) {
        return
      }
      await saveFileMutation.mutateAsync({ fileName, content })
      if (fileName === "traefik.yml") setSavedStatic(true)
      setEdits((now) =>
        now?.fileName === fileName && now.content !== content
          ? { ...now, base: content }
          : null
      )
      setSaveSuccess(true)
      setTimeout(() => setSaveSuccess(false), 3000)
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to save file"
      setSaveError(msg)
    } finally {
      setIsChecking(false)
    }
  }

  const handleDeleteFile = async (filename: string) => {
    if (filename === "traefik.yml") return
    const confirmed = await confirmAction({
      title: `Delete ${filename}?`,
      description: "Traefik drops its routing rules immediately.",
      label: "Delete file",
      destructive: true,
    })
    if (!confirmed) return
    setErrorMessage(null)

    try {
      await deleteFileMutation.mutateAsync(filename)
      if (filename === selectedFileName) {
        setEdits(null)
        setSelectedFileName("traefik.yml")
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to delete file"
      setErrorMessage(msg)
    }
  }

  const handleCreateFile = async (e: React.FormEvent) => {
    e.preventDefault()
    let cleanName = newFileName.trim()
    if (!cleanName) return

    if (!cleanName.endsWith(".yml") && !cleanName.endsWith(".yaml")) {
      cleanName += ".yml"
    }

    if (files.some((f) => f.name.toLowerCase() === cleanName.toLowerCase())) {
      setCreateError(`File "${cleanName}" already exists.`)
      return
    }

    try {
      await saveFileMutation.mutateAsync({
        fileName: cleanName,
        content: NEW_FILE_STARTER_TEMPLATE,
      })
      setIsCreateOpen(false)
      setNewFileName("")
      setCreateError(null)
      setSelectedFileName(cleanName)
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to create file"
      setCreateError(msg)
    }
  }

  const dynamicFiles = React.useMemo(() => {
    return files.filter((f) => f.name !== "traefik.yml")
  }, [files])

  return (
    <div className="space-y-6">
      {/* Top Banner & Overview */}
      <div className="tk-enter flex flex-col gap-3 border border-border bg-card p-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <HardDrivesIcon className="size-4 text-primary" />
            <h3 className="text-sm font-semibold text-foreground">
              Traefik configuration
            </h3>
            <span className="bg-muted px-2 py-0.5 font-mono text-xs font-medium text-muted-foreground">
              {runningVersion ? `Traefik ${runningVersion}` : "File Provider"}
            </span>
          </div>
          <p className="text-xs text-muted-foreground">
            Traefik applies a saved dynamic file on its own, and reads
            traefik.yml when it restarts.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            onClick={() => void handleRefresh()}
            disabled={isFetchingList}

            title="Refresh files"
          >
            <ArrowsClockwiseIcon
              className={cn("size-3.5", isFetchingList && "animate-spin")}
            />
            <span>Refresh</span>
          </Button>

          <Button
            size="sm"
            variant="outline"
            onClick={() => void handleReload()}
            disabled={reloadMutation.isPending || !node.agentConnected}
            title={
              !node.agentConnected
                ? "The agent on this node is not connected"
                : "Restart Traefik so it reads traefik.yml again"
            }
          >
            {reloadMutation.isPending ? (
              <ArrowsClockwiseIcon className="size-3.5 animate-spin text-primary" />
            ) : reloaded ? (
              <CheckIcon className="size-3.5 text-emerald-500" />
            ) : (
              <PowerIcon className="size-3.5" />
            )}
            <span>
              {reloadMutation.isPending
                ? "Restarting..."
                : reloaded
                  ? "Traefik restarted"
                  : "Restart Traefik"}
            </span>
          </Button>

          <Button
            size="sm"
            variant="outline"
            onClick={() => setUpgradeConfirmOpen(true)}
            disabled={
              isUpgradingTraefik || !node.agentConnected || alreadyCurrent
            }
            className="text-foreground hover:border-primary/50 hover:bg-muted"
            title={
              !node.agentConnected
                ? "The agent on this node is not connected"
                : alreadyCurrent
                  ? `Already on ${pinnedVersion}, the version this release pins`
                  : "Pull the Traefik image pinned by this Tako release and recreate the container"
            }
          >
            {isUpgradingTraefik ? (
              <ArrowsClockwiseIcon className="size-3.5 animate-spin text-primary" />
            ) : upgradeSuccess ? (
              <CheckIcon className="size-3.5 text-emerald-500" />
            ) : (
              <ArrowCircleUpIcon className="size-3.5" />
            )}
            <span>
              {upgradeSuccess
                ? "Upgrade requested"
                : isUpgradingTraefik
                  ? "Upgrading..."
                  : "Upgrade Traefik"}
            </span>
          </Button>

          <Button
            size="sm"
            onClick={async () => {
              if (!(await canLeaveEdits())) return
              setEdits(null)
              setNewFileName("")
              setCreateError(null)
              setIsCreateOpen(true)
            }}
            disabled={Boolean(listError)}
          >
            <PlusIcon className="size-3.5" />
            <span>New Dynamic File</span>
          </Button>
        </div>
      </div>

      {shownError && (
        <div
          role="alert"
          className="flex items-center gap-2 border border-destructive/30 bg-destructive/10 p-3 text-xs text-destructive"
        >
          <WarningCircleIcon className="size-4 shrink-0" />
          <span>{shownError}</span>
        </div>
      )}

      {savedStatic && !shownError && (
        <output className="flex items-center gap-2 border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-600 dark:text-amber-400">
          <WarningCircleIcon className="size-4 shrink-0" />
          <span>traefik.yml is saved. Traefik reads it when it restarts.</span>
        </output>
      )}

      {/* Main Two-Column File Manager + Editor View */}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        {/* Left Column: File Explorer (Tree) */}
        <div className="tk-enter border border-border bg-card p-3 lg:col-span-4 xl:col-span-3">
          <div className="mb-2.5 flex items-center justify-between border-b border-border pb-2">
            <span className="tk-label text-muted-foreground">
              Files Explorer
            </span>
            <span className="font-mono text-xs text-muted-foreground">
              {files.length} {files.length === 1 ? "file" : "files"}
            </span>
          </div>

          <div className="space-y-1 font-mono text-xs">
            {/* Root Static: traefik.yml */}
            <button
              type="button"
              onClick={() => void selectFile("traefik.yml")}
              className={cn(
                "flex w-full items-center justify-between px-2.5 py-1.5 text-left transition-colors",
                selectedFileName === "traefik.yml"
                  ? "bg-muted font-semibold text-primary"
                  : "text-foreground hover:bg-muted/60"
              )}
            >
              <div className="flex items-center gap-2 truncate">
                <FileCodeIcon className="size-3.5 shrink-0 text-muted-foreground" />
                <span className="truncate">traefik.yml</span>
              </div>
              <span className="py-0.2 shrink-0 border border-border bg-muted px-1.5 tk-label text-muted-foreground">
                Static
              </span>
            </button>

            {/* Folder: dynamic/ */}
            <div className="pt-1.5">
              <button
                type="button"
                onClick={() => setIsDynamicOpen((prev) => !prev)}
                className="flex w-full items-center gap-1.5 px-1 py-1 text-left text-xs font-medium text-muted-foreground hover:text-foreground"
              >
                {isDynamicOpen ? (
                  <CaretDownIcon className="size-3 text-muted-foreground" />
                ) : (
                  <CaretRightIcon className="size-3 text-muted-foreground" />
                )}
                {isDynamicOpen ? (
                  <FolderOpenIcon className="size-3.5 text-amber-500" />
                ) : (
                  <FolderIcon className="size-3.5 text-amber-500" />
                )}
                <span className="font-semibold">dynamic/</span>
                <span className="ml-auto text-xs text-muted-foreground">
                  ({dynamicFiles.length})
                </span>
              </button>

              {isDynamicOpen && (
                <div className="mt-1 ml-2.5 space-y-0.5 border-l border-border/80 pl-1.5">
                  {dynamicFiles.length === 0 ? (
                    <div className="py-2 text-xs text-muted-foreground italic">
                      {listError
                        ? "Files could not be read"
                        : "No dynamic files yet"}
                    </div>
                  ) : (
                    dynamicFiles.map((file) => {
                      const isSelected = selectedFileName === file.name
                      const isTako = file.name === "tako.yml"

                      return (
                        <div
                          key={file.name}
                          className={cn(
                            "group flex w-full items-center justify-between px-2 py-1.5 transition-colors",
                            isSelected
                              ? "bg-muted font-semibold text-primary"
                              : "text-foreground hover:bg-muted/60"
                          )}
                        >
                          <button
                            type="button"
                            onClick={() => void selectFile(file.name)}
                            className="flex min-w-0 flex-1 items-center gap-2 text-left"
                          >
                            <FileCodeIcon className="size-3.5 shrink-0 text-muted-foreground" />
                            <span className="truncate text-xs">
                              {file.name}
                            </span>
                          </button>

                          <div className="flex items-center gap-1.5">
                            {isTako ? (
                              <span className="py-0.2 shrink-0 border border-border bg-muted px-1 text-xs font-normal text-primary">
                                Console
                              </span>
                            ) : (
                              <span className="py-0.2 shrink-0 border border-border bg-muted px-1 text-xs font-normal text-muted-foreground">
                                Service
                              </span>
                            )}

                            {!isTako && (
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  handleDeleteFile(file.name)
                                }}
                                className="hidden text-muted-foreground opacity-60 group-hover:block hover:text-destructive"
                                title={`Delete ${file.name}`}
                                aria-label={`Delete ${file.name}`}
                              >
                                <TrashIcon className="size-3" />
                              </button>
                            )}
                          </div>
                        </div>
                      )
                    })
                  )}
                </div>
              )}
            </div>
          </div>
        </div>

        {/* Right Column: Code Editor */}
        <div className="tk-enter flex flex-col border border-border bg-card lg:col-span-8 xl:col-span-9">
          {/* Editor Header Bar */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border p-3">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <FileCodeIcon className="size-4 text-primary" />
                <span className="font-mono text-xs font-semibold text-foreground">
                  {selectedFileMeta?.path ||
                    (selectedFileName === "traefik.yml"
                      ? "/etc/tako/traefik/traefik.yml"
                      : `/etc/tako/traefik/dynamic/${selectedFileName}`)}
                </span>
                {isDirty && (
                  <span className="py-0.2 bg-amber-500/10 px-1.5 font-mono text-xs font-medium text-amber-500">
                    Unsaved
                  </span>
                )}
              </div>
              <div className="mt-0.5 flex items-center gap-3 font-mono text-xs text-muted-foreground">
                <span>
                  {selectedFileName === "traefik.yml"
                    ? "Traefik static configuration"
                    : selectedFileName === "tako.yml"
                      ? "Console routes"
                      : "Service routes"}
                </span>
                {selectedFileMeta?.size !== undefined && (
                  <>
                    <span>•</span>
                    <span>{(selectedFileMeta.size / 1024).toFixed(1)} KB</span>
                  </>
                )}
              </div>
              {selectedFileName === "traefik.yml" && (
                <p className="mt-1 flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400">
                  <WarningCircleIcon className="size-3.5 shrink-0" />A mistake
                  here stops Traefik on this node, and every site on it is
                  offline until it is fixed.
                </p>
              )}
            </div>

            <div className="flex items-center gap-2">
              <Button
                size="sm"
                onClick={handleSave}
                disabled={isSaving || !isDirty}
              >
                {saveSuccess ? (
                  <>
                    <CheckIcon className="size-3.5 text-emerald-300" />
                    <span>Saved</span>
                  </>
                ) : (
                  <>
                    <FloppyDiskIcon className="size-3.5" />
                    <span>{isSaving ? "Saving..." : "Save File"}</span>
                  </>
                )}
              </Button>
            </div>
          </div>

          {/* Editor Container */}
          <div className="p-3">
            {isLoadingFile ? (
              <div className="flex min-h-[350px] items-center justify-center font-mono text-xs text-muted-foreground">
                <ArrowsClockwiseIcon className="mr-2 size-4 animate-spin text-primary" />
                Loading {selectedFileName}...
              </div>
            ) : !fileData ? (
              <div className="flex min-h-[350px] items-center justify-center text-xs text-muted-foreground">
                {selectedFileName} could not be read.
              </div>
            ) : (
              <CodeEditor
                value={fileContent}
                onChange={handleEdit}
                language="yaml"
                minHeight="min-h-[420px]"
                maxHeight="max-h-[600px]"
                showLineNumbers={true}
                showCopy={true}
                showSave={false}
                error={saveError}
                onValidate={
                  selectedFileName.endsWith(".json")
                    ? undefined
                    : () =>
                        checkYaml({
                          kind: "traefik",
                          name: selectedFileName,
                          content: fileContent,
                        })
                }
              />
            )}
          </div>
        </div>
      </div>

      <Dialog open={upgradeConfirmOpen} onOpenChange={setUpgradeConfirmOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ArrowCircleUpIcon className="size-4 shrink-0 text-primary" />
              <span className="min-w-0 break-words">
                Upgrade Traefik on {node.name}?
              </span>
            </DialogTitle>
            <DialogDescription>
              {runningVersion && pinnedVersion
                ? `Running ${runningVersion}, this release pins ${pinnedVersion}. `
                : ""}
              The agent pulls the Traefik image pinned by this Tako release and
              recreates the container. Ingress on this node is briefly
              interrupted while it restarts. Certificates and dynamic
              configuration are kept.
            </DialogDescription>
          </DialogHeader>
          {isDirty && (
            <p className="text-xs text-amber-600">
              Unsaved edits in the editor are not applied by the upgrade.
            </p>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setUpgradeConfirmOpen(false)}
            >
              Cancel
            </Button>
            <Button type="button" onClick={handleUpgradeTraefik}>
              Upgrade Traefik
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Dialog: Create New Dynamic Config File */}
      <Dialog open={isCreateOpen} onOpenChange={setIsCreateOpen}>
        <DialogContent className="sm:max-w-md">
          <form onSubmit={handleCreateFile}>
            <DialogHeader>
              <DialogTitle className="flex items-center gap-2">
                <FileCodeIcon className="size-4 shrink-0 text-primary" />
                <span>New Traefik Dynamic File</span>
              </DialogTitle>
              <DialogDescription>
                Create a new dynamic YAML file in{" "}
                <code className="font-mono text-foreground">
                  /etc/tako/traefik/dynamic/
                </code>{" "}
                for service routing.
              </DialogDescription>
            </DialogHeader>

            <div className="space-y-3 py-4">
              <div className="space-y-1.5">
                <label
                  htmlFor="dynamic-config-filename"
                  className="font-mono text-xs font-medium text-foreground"
                >
                  File Name
                </label>
                <div className="flex items-center gap-1 font-mono text-xs">
                  <span className="text-muted-foreground">./dynamic/</span>
                  <Input
                    id="dynamic-config-filename"
                    placeholder="project-service.yml"
                    value={newFileName}
                    onChange={(e) => {
                      setNewFileName(e.target.value)
                      setCreateError(null)
                    }}
                    className="font-mono"
                  />
                </div>
                <p className="text-xs text-muted-foreground">
                  Suggested format:{" "}
                  <code className="text-foreground">
                    &lt;project&gt;-&lt;service&gt;.yml
                  </code>
                </p>
              </div>

              {createError && (
                <div className="flex items-center gap-1.5 text-xs text-destructive">
                  <WarningCircleIcon className="size-3.5 shrink-0" />
                  <span>{createError}</span>
                </div>
              )}
            </div>

            <DialogFooter>
              <Button type="submit" size="sm" disabled={!newFileName.trim()}>
                Create File
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
