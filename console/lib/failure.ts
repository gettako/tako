/** "Could not deploy api: the agent is offline". */
export function failureMessage(action: string, error: unknown): string {
  return error instanceof Error && error.message
    ? `Could not ${action}: ${error.message}`
    : `Could not ${action}.`
}
