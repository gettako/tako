export type NodeRemovalMode = "detach" | "uninstall"

export interface NodeRemovalOptions {
  mode: NodeRemovalMode
  /** Only with mode "uninstall": also delete service volumes and Tako data on the machine. */
  purge?: boolean
}

export const DEFAULT_NODE_REMOVAL: NodeRemovalOptions = { mode: "detach" }

/** Query string for DELETE /nodes/{id}. Detach keeps today's behaviour (force-remove assigned service records). */
export function nodeRemovalQuery(options: NodeRemovalOptions): string {
  if (options.mode === "uninstall") {
    return options.purge ? "?uninstall=true&purge=true" : "?uninstall=true"
  }
  return "?force=true"
}

/** Command to run on the machine when its agent is offline and cannot be uninstalled remotely. */
export function manualUninstallCommand(purge: boolean): string {
  return `curl -fsSL https://gettako.dev/install.sh | sudo bash -s -- --uninstall${purge ? " --purge" : ""}`
}
