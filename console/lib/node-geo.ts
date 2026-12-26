import DottedMap from "dotted-map"
import proj4 from "proj4"
import type { ClusterNode } from "@/types/platform"

export interface NodeGeo {
  lat: number
  lng: number
  city: string
  country: string
  flag: string
  percentX: number
  percentY: number
  pinX: number
  pinY: number
}

// Single instance of DottedMap matching the 100-height diagonal grid
const dottedMapProjection = new DottedMap({ height: 100, grid: "diagonal" })
const MAP_WIDTH = 198
const MAP_HEIGHT = 100

// DottedMap draws a Web Mercator style map over fixed bounds. These are the
// values its own getPin uses, read back here to turn a point on the map into a
// latitude and longitude.
const mapBounds = dottedMapProjection as unknown as {
  X_MIN: number
  X_RANGE: number
  Y_MAX: number
  Y_RANGE: number
  width: number
  height: number
}
const MERCATOR = "+proj=merc +lon_0=0 +x_0=0 +y_0=0 +datum=WGS84 +units=m"

/**
 * Inverse of projectCoordinatesToPercent for a point the user pointed at.
 * Takes percentages of the map's width and height (0 to 100).
 */
export function percentToLatLng(percentX: number, percentY: number) {
  const x = (percentX / 100) * MAP_WIDTH
  const y = (percentY / 100) * MAP_HEIGHT
  const [lng, lat] = proj4(MERCATOR, "WGS84", [
    (x * mapBounds.X_RANGE) / mapBounds.width + mapBounds.X_MIN,
    mapBounds.Y_MAX - (y * mapBounds.Y_RANGE) / mapBounds.height,
  ])
  return {
    lat: Math.max(-90, Math.min(90, lat)),
    lng: Math.max(-180, Math.min(180, lng)),
  }
}

export function projectCoordinatesToPercent(lat: number, lng: number) {
  const pin = dottedMapProjection.getPin({ lat, lng })
  if (pin) {
    const percentX = (pin.x / MAP_WIDTH) * 100
    const percentY = (pin.y / MAP_HEIGHT) * 100
    return {
      percentX: Math.max(2, Math.min(98, percentX)),
      percentY: Math.max(4, Math.min(96, percentY)),
      pinX: pin.x,
      pinY: pin.y,
    }
  }

  // Fallback: Mercator approximation if pin outside standard bounds
  const radLat = (lat * Math.PI) / 180
  const mercN = Math.log(Math.tan(Math.PI / 4 + radLat / 2))
  const normY = (1 - mercN / Math.PI) / 2
  const normX = (lng + 180) / 360

  const percentX = Math.max(2, Math.min(98, normX * 100))
  const percentY = Math.max(4, Math.min(96, normY * 100))

  return {
    percentX,
    percentY,
    pinX: (percentX / 100) * MAP_WIDTH,
    pinY: (percentY / 100) * MAP_HEIGHT,
  }
}

/**
 * Map position of a node, or null while it has no coordinates. Nothing is
 * guessed from the IP address: an unplaced node is listed next to the map.
 */
export function getNodeGeo(node: ClusterNode): NodeGeo | null {
  const { lat, lng } = node.location ?? {}
  if (typeof lat !== "number" || typeof lng !== "number") return null

  const { percentX, percentY, pinX, pinY } = projectCoordinatesToPercent(
    lat,
    lng
  )
  return {
    lat,
    lng,
    city: node.location.city || node.location.name,
    country: node.location.country || node.location.name,
    flag: node.location.flag,
    percentX,
    percentY,
    pinX,
    pinY,
  }
}

/** Map units between two dots that would cover each other, and between them once they are apart. */
const COVERED = 1.5
const APART = 4

/**
 * Nodes without a place of their own sit in the middle of their country, so those of one country
 * cover each other. They are put in a small circle around that point; their location stays the same.
 */
export function spreadNodes(
  nodes: ClusterNode[]
): { node: ClusterNode; geo: NodeGeo }[] {
  const groups: { node: ClusterNode; geo: NodeGeo }[][] = []
  // By id, so that a dot does not jump when the list is sorted in another way.
  for (const node of nodes.toSorted((a, b) => a.id.localeCompare(b.id))) {
    const geo = getNodeGeo(node)
    if (!geo) continue
    const group = groups.find(
      ([{ geo: first }]) =>
        Math.hypot(first.pinX - geo.pinX, first.pinY - geo.pinY) < COVERED
    )
    if (group) group.push({ node, geo })
    else groups.push([{ node, geo }])
  }
  return groups.flatMap((group) => {
    if (group.length === 1) return group
    const radius = APART / 2 / Math.sin(Math.PI / group.length)
    const center = group[0].geo
    return group.map(({ node, geo }, i) => {
      const angle = Math.PI + (i * 2 * Math.PI) / group.length
      const pinX = center.pinX + radius * Math.cos(angle)
      const pinY = center.pinY + radius * Math.sin(angle)
      return {
        node,
        geo: {
          ...geo,
          pinX,
          pinY,
          percentX: (pinX / MAP_WIDTH) * 100,
          percentY: (pinY / MAP_HEIGHT) * 100,
        },
      }
    })
  })
}

/**
 * Calculates the great-circle distance between two geographic coordinates in kilometers.
 */
export function calculateGeoDistanceKm(
  lat1: number,
  lon1: number,
  lat2: number,
  lon2: number
): number {
  const R = 6371 // Earth radius in kilometers
  const dLat = ((lat2 - lat1) * Math.PI) / 180
  const dLon = ((lon2 - lon1) * Math.PI) / 180
  const a =
    Math.sin(dLat / 2) * Math.sin(dLat / 2) +
    Math.cos((lat1 * Math.PI) / 180) *
      Math.cos((lat2 * Math.PI) / 180) *
      Math.sin(dLon / 2) *
      Math.sin(dLon / 2)
  const c = 2 * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a))
  return R * c
}

/** Without the port, in lower case. */
function hostname(host: string): string {
  return host.trim().toLowerCase().replace(/:\d+$/, "")
}

/** Health checks, private addresses, and everything sent to the console itself. */
export function isInternalTraffic(
  { clientIp, path, host }: { clientIp?: string; path?: string; host?: string },
  consoleHosts: string[]
): boolean {
  if (host && consoleHosts.some((own) => hostname(own) === hostname(host))) {
    return true
  }

  if (path) {
    const cleanPath = path.toLowerCase().split("?")[0]
    if (
      cleanPath === "/health" ||
      cleanPath === "/ping" ||
      cleanPath === "/metrics" ||
      cleanPath === "/favicon.ico" ||
      cleanPath.endsWith("/health") ||
      cleanPath.endsWith("/ping")
    ) {
      return true
    }
  }

  if (!clientIp) return false
  const cleanIp = clientIp.trim().toLowerCase()
  if (
    cleanIp === "127.0.0.1" ||
    cleanIp === "localhost" ||
    cleanIp === "::1" ||
    cleanIp.startsWith("10.") ||
    cleanIp.startsWith("192.168.") ||
    cleanIp.startsWith("169.254.") ||
    (cleanIp.startsWith("172.") &&
      parseInt(cleanIp.split(".")[1] || "0", 10) >= 16 &&
      parseInt(cleanIp.split(".")[1] || "0", 10) <= 31)
  ) {
    return true
  }

  return false
}

/**
 * How long a pulse takes between two points of the map, which is 198 by 100. The farther node
 * always arrives later. The fixed part keeps a node next to the master from flickering.
 */
export function pulseSeconds(
  from: { x: number; y: number },
  to: { x: number; y: number }
): number {
  return 5 + Math.hypot(to.x - from.x, to.y - from.y) / 6
}
