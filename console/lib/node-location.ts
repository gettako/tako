export interface NodeLocationForm {
  latitude: string
  longitude: string
  /** The name shown for the node on the map. */
  city: string
}

export type NodeLocationResult =
  | {
      ok: true
      /** Both null when only the label is being set. */
      latitude: number | null
      longitude: number | null
      city: string
    }
  | {
      ok: false
      errors: { latitude?: string; longitude?: string; city?: string }
    }

const MAX_CITY = 80

function parseCoordinate(raw: string, limit: number) {
  const text = raw.trim().replace(",", ".")
  // Number("") and Number(" ") are 0, so the empty case is handled first.
  const value = Number(text)
  if (!Number.isFinite(value)) return { error: "Enter a number" }
  if (value < -limit || value > limit) {
    return { error: `Must be between -${limit} and ${limit}` }
  }
  return { value }
}

/**
 * Checks the location form the same way the server does. Both coordinates
 * empty means "label only"; one without the other is an error.
 */
export function parseNodeLocation(form: NodeLocationForm): NodeLocationResult {
  const city = form.city.trim()
  const errors: { latitude?: string; longitude?: string; city?: string } = {}
  if ([...city].length > MAX_CITY) {
    errors.city = `At most ${MAX_CITY} characters`
  }

  const latBlank = form.latitude.trim() === ""
  const lngBlank = form.longitude.trim() === ""
  if (latBlank && lngBlank) {
    if (errors.city) return { ok: false, errors }
    return { ok: true, latitude: null, longitude: null, city }
  }

  const lat = latBlank
    ? { error: "Required with longitude" }
    : parseCoordinate(form.latitude, 90)
  const lng = lngBlank
    ? { error: "Required with latitude" }
    : parseCoordinate(form.longitude, 180)
  if (lat.error) errors.latitude = lat.error
  if (lng.error) errors.longitude = lng.error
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
