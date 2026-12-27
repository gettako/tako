import { apiGet, apiPut } from "@/lib/api"

/** What one address may send. 0 for both means no limit. */
export interface RateLimit {
  /** Requests per second. */
  average: number
  /** Requests at once. */
  burst: number
}

const path = (serviceId: string) =>
  `/services/${encodeURIComponent(serviceId)}/rate-limit`

export const getRateLimit = (serviceId: string) =>
  apiGet<RateLimit>(path(serviceId))

export const saveRateLimit = (serviceId: string, limit: RateLimit) =>
  apiPut<RateLimit>(path(serviceId), limit)
