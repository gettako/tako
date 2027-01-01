import { apiGet, apiRequest, type ApiServiceEnvVar } from "@/lib/api"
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

/** `redeployError` is set when the variables are saved but the containers keep the old ones. */
export async function updateServiceEnvVars(
  serviceId: string,
  envVars: SaveEnvVarItem[]
): Promise<{ envVars: EnvVariable[]; redeployError: string }> {
  const payload = normalizeEnvVarsPayload(envVars)
  let redeployError = ""
  const data = await apiRequest<ApiServiceEnvVar[]>(
    `/services/${encodeURIComponent(serviceId)}/env`,
    { method: "PUT", body: JSON.stringify(payload) },
    (headers) => (redeployError = headers.get("X-Tako-Redeploy-Error") ?? "")
  )
  return {
    envVars: Array.isArray(data)
      ? data.map((item) => ({
          key: item.key,
          value: item.value,
          isSecret: Boolean(item.isSecret),
        }))
      : payload,
    redeployError,
  }
}

/** What the server returns for a secret. Sending it back keeps the stored value. */
export const SECRET_MASK = "••••••••"

export interface DotenvError {
  line: number
  message: string
}

export interface ParsedDotenv {
  items: SaveEnvVarItem[]
  errors: DotenvError[]
}

const ENV_KEY = /^[A-Za-z_][A-Za-z0-9_.-]*$/
const SECRET_HINT = /secret|key|token|password/i
/** An address with a password in it, such as postgres://user:password@host. */
const URL_PASSWORD = /:\/\/[^\s/:@]*:[^\s@]+@/
const DOUBLE_QUOTE_ESCAPES: Record<string, string> = {
  n: "\n",
  r: "\r",
  t: "\t",
  '"': '"',
  "\\": "\\",
}

function looksSecret(key: string, value: string): boolean {
  return SECRET_HINT.test(`${key}=${value}`) || URL_PASSWORD.test(value)
}

/** A row of the key-value editor. */
export interface EnvRow extends SaveEnvVarItem {
  /** A new row follows looksSecret until the operator uses its switch. */
  autoSecret?: boolean
  /** A stored secret was made plain, so its value has to be entered again. */
  retype?: boolean
}

export function editEnvRow(
  row: EnvRow,
  patch: { key?: string; value?: string }
): EnvRow {
  const next = { ...row, ...patch }
  return next.autoSecret
    ? { ...next, isSecret: looksSecret(next.key, next.value) }
    : next
}

export function setEnvRowSecret(row: EnvRow, isSecret: boolean): EnvRow {
  const { key, value, retype } = row
  if (isSecret) {
    return { key, isSecret, value: retype && !value ? SECRET_MASK : value }
  }
  return value === SECRET_MASK
    ? { key, isSecret, value: "", retype: true }
    : { key, isSecret, value, retype }
}

/** Index of the quote that closes a value opened just before `from`, or -1. */
function closingQuote(text: string, quote: string, from: number): number {
  for (let i = from; i < text.length; i++) {
    if (quote === '"' && text[i] === "\\") i++
    else if (text[i] === quote) return i
  }
  return -1
}

/**
 * Parses a .env file. Quoted values may span lines, and a repeated key takes its
 * last value. A secret in `current` stays one, and a plain variable stays plain
 * as long as its value is the same.
 */
export function parseDotenv(
  raw: string,
  current: SaveEnvVarItem[] = []
): ParsedDotenv {
  const currentByKey = new Map(current.map((item) => [item.key, item]))
  const items = new Map<string, SaveEnvVarItem>()
  const errors: DotenvError[] = []
  const lines = raw.split(/\r?\n/)

  for (let i = 0; i < lines.length; i++) {
    const line = i + 1
    const text = lines[i].trim().replace(/^export\s+/, "")
    if (!text || text.startsWith("#")) continue

    const eq = text.indexOf("=")
    const key = (eq === -1 ? text : text.slice(0, eq)).trim()
    if (!ENV_KEY.test(key)) {
      errors.push({
        line,
        message: key
          ? "not a valid variable name"
          : "no variable name before =",
      })
      continue
    }

    let value = eq === -1 ? "" : text.slice(eq + 1).trim()
    const quote = value[0]
    if (quote === '"' || quote === "'") {
      // Untrimmed, so whitespace at the end of a line inside the quotes is kept.
      const rest = [lines[i].slice(lines[i].indexOf("=") + 1).trimStart()]
        .concat(lines.slice(i + 1))
        .join("\n")
      const end = closingQuote(rest, quote, 1)
      if (end === -1) {
        errors.push({ line, message: `${quote} is never closed` })
        continue
      }
      value = rest.slice(1, end)
      i += value.split("\n").length - 1
      const after = rest
        .slice(end + 1)
        .split("\n", 1)[0]
        .trim()
      if (after && !after.startsWith("#")) {
        errors.push({ line: i + 1, message: "text after the closing quote" })
        continue
      }
      if (quote === '"') {
        value = value.replace(
          /\\(.)/g,
          (match, char: string) => DOUBLE_QUOTE_ESCAPES[char] ?? match
        )
      }
    } else {
      value = value.replace(/(^|\s)#.*$/, "").trimEnd()
    }

    const existing = currentByKey.get(key)
    const unchanged = existing?.value === value
    if (value === SECRET_MASK && !existing?.isSecret && !unchanged) {
      errors.push({ line, message: "value is masked, paste the real one" })
      continue
    }
    items.set(key, {
      key,
      value,
      isSecret:
        Boolean(existing?.isSecret) || (!unchanged && looksSecret(key, value)),
    })
  }
  return { items: [...items.values()], errors }
}

function formatEnvValue(value: string): string {
  if (!/[\n\r"'#]|^\s|\s$/.test(value)) return value
  if (!/['\r]/.test(value)) return `'${value}'`
  const escaped = value
    .replace(/\\/g, "\\\\")
    .replace(/"/g, '\\"')
    .replace(/\r/g, "\\r")
    .replace(/\n/g, "\\n")
  return `"${escaped}"`
}

export function formatRawEnv(
  envVars: Array<{ key: string; value: string }>
): string {
  return envVars.map((e) => `${e.key}=${formatEnvValue(e.value)}`).join("\n")
}

export interface EnvPastePreview {
  added: SaveEnvVarItem[]
  overwritten: SaveEnvVarItem[]
  unchanged: SaveEnvVarItem[]
  /** Set now but absent from the paste. Kept unless the operator says otherwise. */
  missing: SaveEnvVarItem[]
}

/** Sorts pasted variables by what applying them does to the current list. */
export function previewEnvPaste(
  current: SaveEnvVarItem[],
  pasted: SaveEnvVarItem[]
): EnvPastePreview {
  const byKey = new Map(current.map((item) => [item.key, item]))
  const pastedKeys = new Set(pasted.map((item) => item.key))
  const preview: EnvPastePreview = {
    added: [],
    overwritten: [],
    unchanged: [],
    missing: current.filter((item) => item.key && !pastedKeys.has(item.key)),
  }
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
  preview: EnvPastePreview,
  deleteMissing = false
): SaveEnvVarItem[] {
  const deleted = new Set(
    deleteMissing ? preview.missing.map((item) => item.key) : []
  )
  const overwrites = new Map(
    preview.overwritten.map((item) => [item.key, item])
  )
  return [
    ...current
      .filter((item) => !deleted.has(item.key))
      .map((item) => overwrites.get(item.key) ?? item),
    ...preview.added,
  ]
}
