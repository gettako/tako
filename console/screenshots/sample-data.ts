/**
 * An invented cluster for the pictures in the README, the docs and gettako.dev. Names are examples,
 * domains are under example.com and public addresses come from the ranges kept for documentation.
 */
import type {
  ApiAccessLog,
  ApiAuditLog,
  ApiMetricPoint,
  ApiNode,
  ApiProject,
  ApiService,
} from "@/lib/api"
import type {
  FuguCountry,
  FuguEvent,
  FuguHour,
  FuguNode,
} from "@/services/fugu.service"

const VERSION = "nightly+7706a53"
const NOW = Date.now()
const SECOND = 1000
const MINUTE = 60 * SECOND
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

const ago = (ms: number) => new Date(NOW - ms).toISOString()

/** The same numbers in every run, between 0 and 1. */
function sequence(seed: number) {
  let state = seed
  return () => {
    state = (state * 16807) % 2147483647
    return state / 2147483647
  }
}

const node = (
  id: string,
  more: Partial<ApiNode> &
    Pick<ApiNode, "ipAddress" | "cpuTotalCores" | "memoryTotalMb" | "usage">
): ApiNode => ({
  id,
  name: id,
  hostname: id,
  role: "worker",
  status: "online",
  diskTotalGb: more.usage.diskTotalGb ?? 0,
  servicesCount: SERVICES_ON[id] ?? 0,
  agentConnected: true,
  agentVersion: VERSION,
  agentBuild: "current",
  ingressStatus: "active",
  dockerVersion: "29.1.3",
  os: "Ubuntu 24.04.3 LTS",
  kernelVersion: "6.8.0",
  uptime: "23d 4h 11m",
  lastHeartbeat: ago(2 * SECOND),
  locationSource: "auto",
  ...more,
})

const project = (
  id: string,
  name: string,
  description: string,
  updated: number
): ApiProject => ({
  id,
  name,
  slug: id,
  description,
  environment: "production",
  status: "active",
  tags: [],
  createdAt: ago(60 * DAY),
  updatedAt: ago(updated),
  servicesCount: 0,
  healthyServicesCount: 0,
})

const service = (
  id: string,
  projectId: string,
  nodeId: string,
  cpuPercent: number,
  memoryUsedMb: number,
  more: Partial<ApiService> = {}
): ApiService => ({
  id,
  projectId,
  nodeId,
  nodeName: nodeId,
  name: id,
  slug: id,
  type: "dockerfile",
  status: "running",
  repository: `https://github.com/example/${projectId}`,
  branch: "main",
  commitHash: "4f2c9ae",
  ports: [3000],
  domains: [],
  publishToHost: false,
  autoRollbackEnabled: true,
  replicas: 1,
  limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
  usage: {
    cpuPercent,
    memoryUsedMb,
    memoryLimitMb: 512,
    networkRxKbps: 0,
    networkTxKbps: 0,
    containerState: "running",
  },
  health: { state: "running", at: ago(6 * DAY) },
  envVars: [],
  maintenanceMode: false,
  createdAt: ago(60 * DAY),
  updatedAt: ago(2 * HOUR),
  ...more,
})

const database = (
  databaseType: string,
  image: string,
  port: number
): Partial<ApiService> => ({
  type: "image",
  repository: undefined,
  branch: undefined,
  commitHash: undefined,
  image,
  databaseType,
  ports: [port],
})

export const STOREFRONT = "storefront"

export const SERVICES: ApiService[] = [
  service(STOREFRONT, "shop", "singapore-1", 6.4, 236, {
    domains: ["shop.example.com"],
    ports: [3000],
    healthCheckPath: "/health",
    usage: {
      cpuPercent: 6.4,
      memoryUsedMb: 236,
      memoryLimitMb: 512,
      networkRxKbps: 348,
      networkTxKbps: 1290,
      containerState: "running",
    },
    containers: [
      {
        name: "tako-app-storefront",
        state: "running",
        health: "healthy",
        restartCount: 0,
        exitCode: 0,
        startedAt: ago(9 * DAY),
        oomKilled: false,
      },
    ],
    lastDeployment: {
      id: "deployment-1",
      serviceId: STOREFRONT,
      commitHash: "4f2c9ae",
      commitMessage: "Show delivery times at checkout",
      branch: "main",
      author: "Maya",
      status: "live",
      url: "https://shop.example.com",
      steps: [],
      durationMs: 74_000,
      startedAt: ago(9 * DAY),
      createdAt: ago(9 * DAY),
    },
  }),
  service(
    "storefront-db",
    "shop",
    "singapore-1",
    1.8,
    236,
    database("postgresql", "postgres:18-alpine", 5432)
  ),
  service(
    "storefront-cache",
    "shop",
    "singapore-1",
    0.4,
    24,
    database("redis", "redis:8-alpine", 6379)
  ),
  service("checkout-worker", "shop", "singapore-1", 0.9, 142),
  service("api", "platform", "jakarta-1", 4.2, 188, {
    domains: ["api.example.com"],
  }),
  service(
    "api-db",
    "platform",
    "jakarta-1",
    1.1,
    204,
    database("mysql", "mysql:8.4", 3306)
  ),
  service("api-docs", "platform", "jakarta-1", 0.1, 38, {
    domains: ["developers.example.com"],
  }),
  service("blog", "website", "frankfurt-1", 0.7, 96, {
    domains: ["blog.example.com"],
  }),
  service("landing", "website", "frankfurt-1", 0.2, 31, {
    domains: ["www.example.com"],
  }),
  service("search", "website", "tokyo-1", 2.6, 274, {
    domains: ["search.example.com"],
  }),
  service("reports", "internal", "office-1", 3.1, 166),
  service("wiki", "internal", "office-1", 0.5, 128, {
    domains: ["wiki.example.com"],
  }),
]

const GB = 1024 ** 3

const SERVICES_ON: Record<string, number> = {}
for (const { nodeId } of SERVICES) {
  SERVICES_ON[nodeId] = (SERVICES_ON[nodeId] ?? 0) + 1
}

export const PROJECTS: ApiProject[] = [
  project("shop", "Shop", "Storefront and checkout", 2 * HOUR),
  project("platform", "Platform", "Public API", 5 * HOUR),
  project("website", "Website", "Pages, blog and search", DAY),
  project("internal", "Internal", "Tools for the team", 3 * DAY),
].map((item) => {
  const count = SERVICES.filter((s) => s.projectId === item.id).length
  return { ...item, servicesCount: count, healthyServicesCount: count }
})

const usage = (
  cpuPercent: number,
  memoryUsedMb: number,
  memoryLimitMb: number,
  diskUsedGb: number,
  diskTotalGb: number
) => ({ cpuPercent, memoryUsedMb, memoryLimitMb, diskUsedGb, diskTotalGb })

export const NODES: ApiNode[] = [
  node("singapore-1", {
    role: "leader",
    ipAddress: "203.0.113.10",
    publicIp: "203.0.113.10",
    cpuTotalCores: 4,
    memoryTotalMb: 8192,
    usage: usage(12.6, 2710, 8192, 41.2, 160),
    locationCountry: "SG",
    fugu: "running",
  }),
  node("jakarta-1", {
    ipAddress: "203.0.113.24",
    publicIp: "203.0.113.24",
    cpuTotalCores: 2,
    memoryTotalMb: 4096,
    usage: usage(24.7, 2790, 4096, 22.6, 80),
    locationCountry: "ID",
    fugu: "running",
  }),
  node("frankfurt-1", {
    ipAddress: "198.51.100.7",
    publicIp: "198.51.100.7",
    cpuTotalCores: 2,
    memoryTotalMb: 4096,
    usage: usage(4.1, 980, 4096, 18.3, 80),
    locationCountry: "DE",
    os: "Debian GNU/Linux 13",
  }),
  node("tokyo-1", {
    ipAddress: "198.51.100.41",
    publicIp: "198.51.100.41",
    cpuTotalCores: 2,
    memoryTotalMb: 2048,
    usage: usage(7.8, 760, 2048, 11.9, 40),
    locationCountry: "JP",
  }),
  node("office-1", {
    ipAddress: "192.168.1.20",
    cpuTotalCores: 4,
    memoryTotalMb: 16384,
    usage: usage(5.2, 3340, 16384, 96.4, 480),
    location: { latitude: -33.87, longitude: 151.21, city: "Sydney office" },
    locationSource: "manual",
    os: "Rocky Linux 10.1",
  }),
]

const activity = (
  minutes: number,
  action: string,
  targetType: string,
  targetName: string,
  metadata: Record<string, string>,
  actor = "Maya"
): ApiAuditLog => ({
  id: `audit-${minutes}`,
  actor: {
    id: actor === "GitHub" ? "github" : actor.toLowerCase(),
    name: actor,
    email: "",
  },
  action,
  targetType,
  targetId: targetName,
  targetName,
  metadata,
  ipAddress: "",
  timestamp: ago(minutes * MINUTE),
  status: "success",
})

export const ACTIVITY: ApiAuditLog[] = [
  activity(
    4,
    "deploy_service",
    "service",
    "search",
    { service: "search", node: "tokyo-1" },
    "Arif"
  ),
  activity(
    122,
    "github_push_deploy",
    "service",
    "checkout-worker",
    { service: "checkout-worker", branch: "main", commit: "4f2c9ae" },
    "GitHub"
  ),
  activity(185, "update_service_env", "service", "api", { service: "api" }),
  activity(260, "install_fugu", "node", "jakarta-1", { node: "jakarta-1" }),
  activity(
    310,
    "github_push_deploy",
    "service",
    "api",
    { service: "api", branch: "main", commit: "b81d03e" },
    "GitHub"
  ),
  activity(
    600,
    "move_service_node",
    "service",
    "landing",
    { service: "landing", from: "tokyo-1", to: "frankfurt-1" },
    "Arif"
  ),
  activity(1500, "create_project", "project", "Internal", {
    project: "Internal",
  }),
]

/** A line that wanders around a value and comes back to it. */
function wave(seed: number, base: number, spread: number) {
  const random = sequence(seed)
  let drift = 0
  return (i: number) => {
    drift = drift * 0.8 + (random() - 0.5) * spread
    return Math.max(0, base + drift + Math.sin(i / 7) * spread * 0.4)
  }
}

export function metrics(
  points: number,
  stepMs: number,
  { cpu, memory, rx, tx }: Record<"cpu" | "memory" | "rx" | "tx", number>
): ApiMetricPoint[] {
  const lines = {
    cpu: wave(11, cpu, cpu * 0.6),
    memory: wave(23, memory, memory * 0.04),
    rx: wave(37, rx, rx * 0.7),
    tx: wave(41, tx, tx * 0.7),
  }
  return Array.from({ length: points }, (_, i) => ({
    timestamp: ago((points - 1 - i) * stepMs),
    cpu: lines.cpu(i),
    memory: lines.memory(i),
    networkRx: lines.rx(i),
    networkTx: lines.tx(i),
    disk: 0,
    diskPercent: 23,
  }))
}

export const CLUSTER_METRICS = metrics(61, MINUTE, {
  cpu: 9.2,
  memory: 12_900,
  rx: 2600,
  tx: 7400,
})

/** What Docker takes of the 22.6 GB in use on jakarta-1. */
export const DISK_USAGE = {
  images: 7.4 * GB,
  containers: 0.2 * GB,
  volumes: 5.9 * GB,
  buildCache: 3.8 * GB,
  logs: 0.6 * GB,
  prunable: 2.1 * GB,
}

export const JAKARTA_METRICS = metrics(61, MINUTE, {
  cpu: 21,
  memory: 2720,
  rx: 1100,
  tx: 3200,
})

export const STOREFRONT_METRICS = metrics(91, 10 * SECOND, {
  cpu: 6.4,
  memory: 236,
  rx: 348,
  tx: 1290,
})

export const STOREFRONT_HEALTH = {
  uptime24h: 100,
  uptime7d: 100,
  changes: [{ state: "running", at: ago(9 * DAY) }],
}

const VISITORS: [ip: string, country: string][] = [
  ["198.51.100.112", "ID"],
  ["203.0.113.88", "AU"],
  ["192.0.2.14", "US"],
  ["198.51.100.203", "DE"],
  ["203.0.113.151", "JP"],
  ["192.0.2.77", "IN"],
  ["198.51.100.61", "BR"],
  ["203.0.113.199", "GB"],
]

const PAGES: [node: string, host: string, method: string, path: string][] = [
  ["singapore-1", "shop.example.com", "GET", "/"],
  ["singapore-1", "shop.example.com", "GET", "/products/desk-lamp"],
  ["jakarta-1", "api.example.com", "GET", "/v1/orders?page=2"],
  ["tokyo-1", "search.example.com", "GET", "/?q=desk+lamp"],
  ["singapore-1", "shop.example.com", "POST", "/cart"],
  ["frankfurt-1", "blog.example.com", "GET", "/2026/how-we-ship"],
  ["jakarta-1", "api.example.com", "POST", "/v1/orders"],
  ["singapore-1", "shop.example.com", "GET", "/checkout"],
  ["frankfurt-1", "www.example.com", "GET", "/pricing"],
  ["jakarta-1", "developers.example.com", "GET", "/guides/webhooks"],
]

function request(i: number, at: number): ApiAccessLog {
  const [clientIp, country] = VISITORS[(i * 5) % VISITORS.length]
  const [nodeId, host, method, path] = PAGES[(i * 7) % PAGES.length]
  const attack = i % 17 === 5
  return {
    timestamp: new Date(at).toISOString(),
    clientIp,
    country,
    method: attack ? "GET" : method,
    path: attack ? "/.env" : path,
    protocol: "HTTP/2.0",
    statusCode: attack ? 403 : i % 23 === 9 ? 404 : i % 13 === 4 ? 304 : 200,
    durationMs: Math.round((3 + ((i * 37) % 190) / 10) * 10) / 10,
    routerName: "",
    serviceName: "",
    userAgent: "",
    nodeId: attack ? "singapore-1" : nodeId,
    nodeName: attack ? "singapore-1" : nodeId,
    host: attack ? "shop.example.com" : host,
    ...(attack && { fugu: { id: `event-${i}`, result: "blocked" as const } }),
  }
}

/** The requests of the last minute, and the newest ones that move on the map. */
export function traffic() {
  const now = Date.now()
  return {
    history: Array.from({ length: 84 }, (_, i) =>
      request(i, now - (84 - i) * 690)
    ),
    fresh: Array.from({ length: 6 }, (_, i) =>
      request(84 + i, now + (i - 5) * 40)
    ),
  }
}

export function fuguHours(days: number): FuguHour[] {
  const random = sequence(97)
  const hour = Math.floor(NOW / HOUR) * HOUR
  return Array.from({ length: days * 24 }, (_, i) => {
    const busy = i % 11 === 4 ? 16 : 0
    return {
      at: new Date(hour - (days * 24 - 1 - i) * HOUR).toISOString(),
      stopped: Math.round(random() * 7 + busy * random()),
      banned: i % 11 === 4 ? 1 : 0,
      passed: Math.round(random() * 2.2),
    }
  })
}

export const FUGU_NODE: FuguNode = {
  installed: true,
  applying: false,
  queued: false,
  removing: false,
  error: "",
  health: "running",
  usage: {},
  rules: { checkedAt: ago(5 * HOUR) },
}

export const FUGU_COUNTRIES: FuguCountry[] = [
  { country: "NL", events: 64, addresses: 9 },
  { country: "US", events: 41, addresses: 17 },
  { country: "SG", events: 22, addresses: 6 },
  { country: "DE", events: 13, addresses: 4 },
  { country: "ID", events: 5, addresses: 2 },
]

const caught = (
  seq: number,
  minutes: number,
  action: string,
  rule: string,
  visitor: number,
  [serviceId, host, method, path]: [string, string, string, string],
  repeats: { count: number; minutes: number } = { count: 1, minutes: 0 },
  query?: string
): FuguEvent => ({
  seq,
  id: `event-${seq}`,
  serviceId,
  serviceName: serviceId,
  projectId: "shop",
  at: ago(minutes * MINUTE),
  action,
  clientIp: VISITORS[visitor][0],
  country: VISITORS[visitor][1],
  method,
  host,
  path,
  query,
  rules: [{ name: rule, variables: [] }],
  engineMs: 2,
  groupId: `group-${seq}`,
  count: repeats.count,
  since: ago((minutes + repeats.minutes) * MINUTE),
})

const SHOP = "shop.example.com"
const API = "api.example.com"

export const FUGU_EVENTS: FuguEvent[] = [
  caught(
    12,
    1,
    "blocked",
    "crowdsecurity/vpatch-env-access",
    2,
    [STOREFRONT, SHOP, "GET", "/.env"],
    { count: 24, minutes: 48 }
  ),
  caught(
    11,
    3,
    "blocked",
    "native_rule:930120",
    6,
    [STOREFRONT, SHOP, "GET", "/download"],
    { count: 6, minutes: 12 },
    "file=../../etc/passwd"
  ),
  caught(
    10,
    9,
    "blocked",
    "native_rule:942100",
    2,
    ["api", API, "GET", "/v1/orders"],
    { count: 12, minutes: 24 },
    "id=1%27%20OR%201=1"
  ),
  caught(9, 14, "blocked", "crowdsecurity/vpatch-git-config", 5, [
    STOREFRONT,
    SHOP,
    "GET",
    "/.git/config",
  ]),
  caught(
    8,
    21,
    "would_block",
    "native_rule:941100",
    0,
    ["search", "search.example.com", "GET", "/"],
    { count: 3, minutes: 6 },
    "q=%3Cscript%3E"
  ),
  caught(7, 26, "blocked", "crowdsecurity/vpatch-CVE-2017-9841", 6, [
    "api",
    API,
    "POST",
    "/vendor/phpunit/phpunit/src/Util/PHP/eval-stdin.php",
  ]),
  caught(
    6,
    38,
    "banned",
    "native_rule:913100",
    2,
    [STOREFRONT, SHOP, "GET", "/wp-login.php"],
    {
      count: 41,
      minutes: 30,
    }
  ),
  caught(
    5,
    52,
    "blocked",
    "native_rule:932100",
    5,
    ["api", API, "GET", "/v1/export"],
    { count: 2, minutes: 4 },
    "name=;cat%20/etc/hosts"
  ),
  caught(
    4,
    67,
    "would_block",
    "native_rule:942190",
    0,
    ["search", "search.example.com", "GET", "/"],
    { count: 1, minutes: 0 },
    "q=select+a+lamp+from+the+list"
  ),
  caught(3, 84, "blocked", "native_rule:933100", 6, [
    STOREFRONT,
    SHOP,
    "POST",
    "/upload",
  ]),
]
