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
