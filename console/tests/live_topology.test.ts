import { describe, expect, it } from "bun:test"
import {
  calculateGeoDistanceKm,
  getNodeGeo,
  isInternalTraffic,
  pulseSeconds,
  spreadNodes,
} from "@/lib/node-geo"
import { ClusterNode } from "@/types/platform"

describe("Live topology geometry and traffic filtering", () => {
  const masterNode: ClusterNode = {
    id: "tako-master-01",
    name: "tako-master-01",
    role: "master",
    status: "online",
    ipAddress: "43.156.243.241",
    location: {
      code: "SG",
      name: "Singapore",
      city: "Singapore",
      flag: "/images/flags/SG.png",
      lat: 1.3521,
      lng: 103.8198,
    },
    cpuPercent: 2,
    memoryPercent: 18,
    diskPercent: 24,
    totalCores: 2,
    totalMemoryGb: 8,
    diskTotalGb: 80,
    runningContainers: 0,
    servicesCount: 0,
    uptime: "19d",
    lastHeartbeat: "Just now",
    dockerVersion: "29.8.2",
    agentVersion: "v1.0.0",
    agentConnected: true,
    os: "Ubuntu",
  }

  const workerLauterbourg: ClusterNode = {
    id: "tako-worker-01",
    name: "tako-worker-01",
    role: "worker",
    status: "online",
    ipAddress: "169.58.246.127",
    location: {
      code: "FR",
      name: "France",
      city: "Lauterbourg",
      flag: "/images/flags/FR.png",
      lat: 48.9742,
      lng: 8.1851,
    },
    cpuPercent: 1,
    memoryPercent: 25,
    diskPercent: 21,
    totalCores: 2,
    totalMemoryGb: 2,
    diskTotalGb: 18,
    runningContainers: 0,
    servicesCount: 0,
    uptime: "13h",
    lastHeartbeat: "Just now",
    dockerVersion: "29.9.2",
    agentVersion: "v1.0.0",
    agentConnected: true,
    os: "Ubuntu",
  }

  it("calculates great-circle distance accurately between France and Singapore", () => {
    // Distance between Lauterbourg, FR (48.97, 8.19) and Singapore (1.35, 103.82) is ~10,400 km
    const distanceKm = calculateGeoDistanceKm(
      workerLauterbourg.location!.lat!,
      workerLauterbourg.location!.lng!,
      masterNode.location!.lat!,
      masterNode.location!.lng!
    )

    expect(distanceKm).toBeGreaterThan(10000)
    expect(distanceKm).toBeLessThan(11000)
  })

  it("pins a node only where it has coordinates", () => {
    const placed = getNodeGeo(masterNode)
    expect(placed).not.toBeNull()
    expect(placed!.lat).toBe(1.3521)
    expect(placed!.percentX).toBeGreaterThan(0)

    // No guess from the IP address or the country code.
    const unplaced: ClusterNode = {
      ...workerLauterbourg,
      location: { code: "FR", name: "France", flag: "/images/flags/FR.png" },
    }
    expect(getNodeGeo(unplaced)).toBeNull()
  })

  // #414: the console filled its own access log.
  it("tells the console from an application by its host, not by the path", () => {
    const from = (host: string, path: string) =>
      isInternalTraffic({ clientIp: "82.165.197.1", path, host }, [
        "tako.example.com",
        "",
      ])
    expect(from("tako.example.com", "/api/v1/services")).toBe(true)
    expect(from("Tako.Example.com:443", "/projects")).toBe(true)
    expect(from("shop.example.com", "/api/v1/services")).toBe(false)
    expect(from("api.tako.example.com", "/")).toBe(false)
    expect(from("", "/")).toBe(false)
  })

  it("identifies internal / healthcheck traffic accurately", () => {
    const internal = (clientIp: string, path: string) =>
      isInternalTraffic({ clientIp, path, host: "shop.example.com" }, [
        "tako.example.com",
      ])
    // Path-based internal checks
    expect(internal("8.8.8.8", "/health")).toBe(true)
    expect(internal("8.8.8.8", "/ping")).toBe(true)
    expect(internal("8.8.8.8", "/metrics")).toBe(true)
    expect(internal("8.8.8.8", "/api/v1/health")).toBe(true)

    // IP-based private ranges
    expect(internal("127.0.0.1", "/api/v1/services")).toBe(true)
    expect(internal("10.0.0.5", "/api/v1/services")).toBe(true)
    expect(internal("192.168.1.50", "/api/v1/services")).toBe(true)
    expect(internal("172.18.0.2", "/api/v1/services")).toBe(true)

    // Real external customer traffic
    expect(internal("145.220.1.10", "/dashboard")).toBe(false)
    expect(internal("82.165.197.1", "/api/v1/deployments")).toBe(false)
  })

  it("lets the pulse of a nearer node arrive first, and never rushes", () => {
    const master = { x: 150, y: 55 }
    const next = pulseSeconds({ x: 152, y: 56 }, master)
    const near = pulseSeconds({ x: 140, y: 50 }, master)
    const far = pulseSeconds({ x: 50, y: 40 }, master)
    expect(next).toBeGreaterThan(5)
    expect(near).toBeGreaterThan(next)
    expect(far).toBeGreaterThan(near)
  })

  it("keeps nodes of the same place apart, wherever they are in the list", () => {
    const at = (id: string, lat: number, lng: number): ClusterNode => ({
      ...masterNode,
      id,
      location: { ...masterNode.location, lat, lng },
    })
    const nodes = [
      at("sg-1", 1.35, 103.82),
      at("sg-2", 1.35, 103.82),
      at("sg-3", 1.35, 103.82),
      at("id-1", -0.79, 113.92),
      at("id-2", -0.79, 113.92),
      at("fr-1", 48.97, 8.18),
    ]
    const spread = spreadNodes(nodes)
    expect(spread).toHaveLength(6)
    for (const a of spread) {
      for (const b of spread) {
        if (a === b) continue
        expect(
          Math.hypot(a.geo.pinX - b.geo.pinX, a.geo.pinY - b.geo.pinY)
        ).toBeGreaterThan(2.5)
      }
      const own = getNodeGeo(a.node)!
      expect(
        Math.hypot(a.geo.pinX - own.pinX, a.geo.pinY - own.pinY)
      ).toBeLessThan(2.5)
      expect(a.geo.lat).toBe(own.lat)
    }
    const alone = spread.find((s) => s.node.id === "fr-1")!
    expect(alone.geo).toEqual(getNodeGeo(alone.node)!)

    const places = (list: ClusterNode[]) =>
      Object.fromEntries(
        spreadNodes(list).map((s) => [s.node.id, s.geo.percentX])
      )
    expect(places(nodes.toReversed())).toEqual(places(nodes))
  })
})
