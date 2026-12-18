import { ApiError } from "@/lib/api"

export const DEPLOYMENTS_IN_PROGRESS = "deployments_in_progress"

/**
 * Runs an update request. When the server refuses because deployments are still running, asks
 * whether to update anyway and repeats the request with force set. Declining rethrows the refusal.
 */
export async function withDeployDrain<T>(
  run: (force: boolean) => Promise<T>
): Promise<T> {
  try {
    return await run(false)
  } catch (error) {
    if (
      error instanceof ApiError &&
      error.code === DEPLOYMENTS_IN_PROGRESS &&
      typeof window !== "undefined" &&
      window.confirm(`${error.message}\n\nUpdate anyway?`)
    ) {
      return run(true)
    }
    throw error
  }
}
