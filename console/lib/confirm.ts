export interface ConfirmOptions {
  title: string
  description: string
  /** What speaks against it here. */
  warning?: string
  /** The button that goes ahead. */
  label: string
  destructive?: boolean
}

type Ask = (options: ConfirmOptions) => Promise<boolean>

let ask: Ask | null = null

/** The mounted ConfirmDialog answers every confirmAction. */
export function setConfirmHandler(handler: Ask | null) {
  ask = handler
}

/** Asks in the console's own dialog. Without one on the page the answer is no. */
export function confirmAction(options: ConfirmOptions): Promise<boolean> {
  return ask ? ask(options) : Promise.resolve(false)
}

export const confirmRestart = (service: string) =>
  confirmAction({
    title: `Restart ${service}?`,
    description: "It may not answer until it is running again.",
    label: "Restart",
  })

export const confirmNodeUpdate = (node: string, isMaster: boolean) =>
  confirmAction({
    title: `Update ${node}?`,
    description: `Installs the newest Tako on this node${isMaster ? " and restarts the console" : ""}. If a check fails, the previous version is put back.`,
    label: "Update",
  })

export const confirmStopDeploys = (what: string) =>
  confirmAction({
    title: `Stop ${what}?`,
    description: "The version that runs now stays.",
    label: "Stop Deploy",
    destructive: true,
  })
