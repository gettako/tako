import { apiGet, apiPut, type ApiServiceEnvVar } from "@/lib/api"
import type { EnvVariable } from "@/types/platform"

export interface SaveEnvVarItem {
  key: string
  value: string
  isSecret?: boolean
}

export interface ServiceEnvPayloadItem {
  key: string
  value: string
  isSecret: boolean
}

export function normalizeEnvVarsPayload(
  envVars: SaveEnvVarItem[]
): ServiceEnvPayloadItem[] {
  return envVars
    .map((item) => ({
      key: item.key.trim(),
      value: item.value ?? "",
      isSecret: Boolean(item.isSecret),
    }))
    .filter((item) => item.key.length > 0)
}

export async function getServiceEnvVars(
  serviceId: string
): Promise<EnvVariable[]> {
  const data = await apiGet<ApiServiceEnvVar[]>(
    `/services/${encodeURIComponent(serviceId)}/env`
  )
  if (!Array.isArray(data)) return []
  return data.map((item) => ({
    key: item.key,
    value: item.value,
    isSecret: Boolean(item.isSecret),
  }))
}

export async function updateServiceEnvVars(
  serviceId: string,
  envVars: SaveEnvVarItem[]
): Promise<EnvVariable[]> {
  const payload = normalizeEnvVarsPayload(envVars)
  const data = await apiPut<ApiServiceEnvVar[]>(
    `/services/${encodeURIComponent(serviceId)}/env`,
    payload
  )
  if (!Array.isArray(data)) {
    return payload
  }
  return data.map((item) => ({
    key: item.key,
    value: item.value,
    isSecret: Boolean(item.isSecret),
  }))
}

export function parseRawEnv(raw: string): SaveEnvVarItem[] {
  return raw
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line && !line.startsWith("#"))
    .map((rawLine) => {
      let line = rawLine
      // Copied .env files often start lines with `export `.
      line = line.replace(/^export\s+/, "")
      const eq = line.indexOf("=")
      if (eq === -1) {
        return { key: line, value: "", isSecret: false }
      }
      let val = line.slice(eq + 1).trim()
      if (
        (val.startsWith('"') && val.endsWith('"')) ||
        (val.startsWith("'") && val.endsWith("'"))
      ) {
        val = val.slice(1, -1)
      }
      return {
        key: line.slice(0, eq).trim(),
        value: val,
        isSecret:
          line.toLowerCase().includes("secret") ||
          line.toLowerCase().includes("key") ||
          line.toLowerCase().includes("token"),
      }
    })
    .filter((item) => item.key.length > 0)
}

export function formatRawEnv(
  envVars: Array<{ key: string; value: string }>
): string {
  return envVars.map((e) => `${e.key}=${e.value}`).join("\n")
}
