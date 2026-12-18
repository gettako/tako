export interface NodeLocationForm {
  latitude: string
  longitude: string
  city: string
}

export type NodeLocationResult =
  | { ok: true; latitude: number; longitude: number; city: string }
  | {
      ok: false
      errors: { latitude?: string; longitude?: string; city?: string }
    }

const MAX_CITY = 80

function parseCoordinate(raw: string, limit: number) {
  const text = raw.trim().replace(",", ".")
  if (text === "") return { error: "Required" }
  // Number("") and Number(" ") are 0, so the empty case is handled above.
  const value = Number(text)
  if (!Number.isFinite(value)) return { error: "Enter a number" }
  if (value < -limit || value > limit) {
    return { error: `Must be between -${limit} and ${limit}` }
  }
  return { value }
}

/** Checks the location form the same way the server does. */
export function parseNodeLocation(form: NodeLocationForm): NodeLocationResult {
  const lat = parseCoordinate(form.latitude, 90)
  const lng = parseCoordinate(form.longitude, 180)
  const city = form.city.trim()
  const errors: { latitude?: string; longitude?: string; city?: string } = {}
  if (lat.error) errors.latitude = lat.error
  if (lng.error) errors.longitude = lng.error
  if ([...city].length > MAX_CITY) {
    errors.city = `At most ${MAX_CITY} characters`
  }
  if (Object.keys(errors).length > 0) return { ok: false, errors }
  return {
    ok: true,
    latitude: lat.value as number,
    longitude: lng.value as number,
    city,
  }
}

/** Rounds a dragged position to about 11 m, plenty for a map pin. */
export function roundCoordinate(value: number): number {
  return Math.round(value * 1e4) / 1e4
}
