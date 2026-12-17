import type { ServiceVolume } from "@/types/platform"

const VOLUME_NAME_RE = /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/

export function validateServiceVolume(
  volume: Partial<ServiceVolume>
): string | null {
  const type = volume.type === "bind" ? "bind" : "volume"
  const source = (volume.source ?? "").trim()
  const target = (volume.target ?? "").trim()

  if (!source) {
    return type === "bind"
      ? "Host path is required for bind mounts."
      : "Volume name is required."
  }

  if (type === "volume") {
    if (!VOLUME_NAME_RE.test(source)) {
      return "Volume name must start with a letter or number and contain only letters, numbers, dots, underscores, or hyphens."
    }
  } else {
    if (!source.startsWith("/") || source.includes("..")) {
      return "Bind mount host path must be an absolute path starting with / and cannot contain '..'."
    }
  }

  if (!target || !target.startsWith("/") || target.includes("..")) {
    return "Container mount target must start with / and cannot contain '..'."
  }

  return null
}

export function normalizeServiceVolumes(
  volumes?: Array<{
    type?: string
    source?: string
    target?: string
    readOnly?: boolean
  }> | null
): ServiceVolume[] {
  if (!Array.isArray(volumes)) return []
  return volumes
    .map((v) => ({
      type: (v.type === "bind" ? "bind" : "volume") as "volume" | "bind",
      source: (v.source ?? "").trim(),
      target: (v.target ?? "").trim(),
      readOnly: Boolean(v.readOnly),
    }))
    .filter((v) => v.source.length > 0 && v.target.length > 0)
}
