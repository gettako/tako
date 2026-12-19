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

/** What the server returns for a secret. Sending it back keeps the stored value. */
export const SECRET_MASK = "••••••••"

/**
 * Parses a pasted .env. A line whose value is the secret mask stays secret when
 * `current` already holds that key as one, whatever the key is called.
 */
export function parseRawEnv(
  raw: string,
  current: SaveEnvVarItem[] = []
): SaveEnvVarItem[] {
  const secretKeys = new Set(
    current.filter((item) => item.isSecret).map((item) => item.key)
  )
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
      const key = line.slice(0, eq).trim()
      if (val === SECRET_MASK && secretKeys.has(key)) {
        return { key, value: val, isSecret: true }
      }
      return {
        key,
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

export interface EnvPastePreview {
  added: SaveEnvVarItem[]
  overwritten: SaveEnvVarItem[]
  unchanged: SaveEnvVarItem[]
}

/** Sorts pasted variables by what applying them does to the current list. */
export function previewEnvPaste(
  current: SaveEnvVarItem[],
  pasted: SaveEnvVarItem[]
): EnvPastePreview {
  const byKey = new Map(current.map((item) => [item.key, item]))
  const preview: EnvPastePreview = { added: [], overwritten: [], unchanged: [] }
  for (const item of pasted) {
    const existing = byKey.get(item.key)
    if (!existing) preview.added.push(item)
    else if (existing.value === item.value) preview.unchanged.push(item)
    else preview.overwritten.push(item)
  }
  return preview
}

/** Applies a preview: overwritten keys keep their place, added keys go last. */
export function applyEnvPaste<T extends SaveEnvVarItem>(
  current: T[],
  preview: EnvPastePreview
): SaveEnvVarItem[] {
  const overwrites = new Map(
    preview.overwritten.map((item) => [item.key, item])
  )
  return [
    ...current.map((item) => overwrites.get(item.key) ?? item),
    ...preview.added,
  ]
}
