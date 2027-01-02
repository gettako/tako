import { expect, type Page } from "@playwright/test"

import type {
  ApiAlertRuleStatus,
  ApiCronJob,
  ApiDeployment,
  ApiDomain,
  ApiService,
  ApiSnapshot,
} from "@/lib/api"
import type { FuguOwnRule, ServiceFugu } from "@/services/fugu.service"
import type {
  FuguFinding,
  FuguReport,
  StatusPage,
  TakoPro,
} from "@/services/tako-pro.service"
import { shoot } from "./cluster"
import { FUGU_EVENTS, FUGU_NODE, SERVICES, STOREFRONT } from "./sample-data"

/** The pictures that only the docs have. */

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR
const NOW = Date.now()
const TODAY = Math.floor(NOW / DAY) * DAY
const iso = (at: number) => new Date(at).toISOString()
const ago = (ms: number) => iso(NOW - ms)

const PAGE = `/projects/shop/services/${STOREFRONT}`
const settings = (section: string) => `${PAGE}?tab=settings&section=${section}`

const certificate = {
  status: "valid" as const,
  issuer: "Let's Encrypt",
  expiresAt: iso(TODAY + 61 * DAY),
  daysLeft: 61,
  checkedAt: ago(HOUR),
}
const domain = (name: string, more: Partial<ApiDomain> = {}): ApiDomain => ({
  id: name,
  domain: name,
  ssl: true,
  primary: false,
  port: 3000,
  path: "/",
  internalPath: "/",
  createdAt: ago(60 * DAY),
  certificate,
  ...more,
})

const service: ApiService = {
  ...SERVICES.find(({ id }) => id === STOREFRONT)!,
  domains: ["shop.example.com", "admin.shop.example.com"],
  domainDetails: [
    domain("shop.example.com", { primary: true }),
    domain("admin.shop.example.com", { authUsers: ["maya"] }),
  ],
  healthCheckPort: 3000,
  healthCheckInterval: 10,
  healthCheckTimeout: 5,
  healthCheckRetries: 3,
  envVars: [
    ["NODE_ENV", "production"],
    ["PORT", "3000"],
    ["PUBLIC_URL", "https://shop.example.com"],
    ["DATABASE_URL", ""],
    ["REDIS_URL", ""],
    ["MAIL_FROM", "orders@example.com"],
  ].map(([key, value]) => ({
    id: key,
    key,
    value: value || "••••••••",
    isSecret: !value,
  })),
}
const storefront = (more: [string, unknown][] = []): [string, unknown][] => [
  [`services/${STOREFRONT}`, service],
  ["services", SERVICES.map((s) => (s.id === STOREFRONT ? service : s))],
  ...more,
]

const STEPS: [name: string, ms: number][] = [
  ["Queued", 300],
  ["Clone", 2_100],
  ["Build", 58_400],
  ["Push/Load image", 700],
  ["Deploy", 1_500],
  ["Health check", 10_400],
  ["Live", 600],
]
const LOG = `[08:14:02] [Queued] Deployment accepted by singapore-1
[08:14:02] [Clone] Cloning https://github.com/example/shop (main)
[08:14:04] [Clone] Checked out 4f2c9ae: Show delivery times at checkout
[08:14:05] [Build] #1 load build definition from Dockerfile
[08:14:06] [Build] #5 FROM docker.io/library/node:26-alpine
[08:14:09] [Build] #7 COPY package.json package-lock.json ./
[08:14:10] [Build] #8 RUN npm ci
[08:14:31] [Build] #9 COPY . .
[08:14:32] [Build] #10 RUN npm run build
[08:15:03] [Build] #11 exporting to image
[08:15:04] [Push/Load image] Image tako-app-storefront:4f2c9ae is ready
[08:15:05] [Deploy] Starting the new container
[08:15:16] [Health check] GET /health answered 200
[08:15:16] [Live] The new container takes the requests`
const deployments: ApiDeployment[] = (
  [
    ["4f2c9ae", "Show delivery times at checkout", "live", 2 * HOUR],
    ["b81d03e", "Sort products by price", "superseded", 1 * DAY],
    ["97ac410", "Read the currency from the cart", "failed", 2 * DAY],
    ["2e6f7b1", "Use smaller product pictures", "superseded", 3 * DAY],
    ["c05d9f8", "Remember the chosen address", "superseded", 6 * DAY],
  ] as const
).map(([commitHash, commitMessage, status, age], i) => ({
  id: `dep-${i + 1}`,
  serviceId: STOREFRONT,
  serviceName: STOREFRONT,
  projectId: "shop",
  nodeId: "singapore-1",
  nodeName: "singapore-1",
  commitHash,
  commitMessage,
  branch: "main",
  author: i % 2 ? "Arif" : "Maya",
  status,
  url: "https://shop.example.com",
  steps: STEPS.map(([name, durationMs]) => ({
    name,
    status: "success",
    durationMs,
  })),
  durationMs: 74_000 - i * 3_100,
  startedAt: ago(age),
  createdAt: ago(age),
}))

/** As the service names its last one. */
const latest = { ...service, lastDeployment: deployments[0] }

const cron = (
  name: string,
  schedule: string,
  command: string,
  last: number,
  next: number
): ApiCronJob => ({
  id: name,
  serviceId: STOREFRONT,
  name,
  schedule,
  command,
  status: "active",
  lastRunAt: iso(last),
  nextRunAt: iso(next),
  lastStatus: "success",
  createdAt: ago(40 * DAY),
})

const snapshots: ApiSnapshot[] = [0, 1, 2, 3, 4].map((day) => ({
  id: `s${day}`,
  filename: `tako-cluster-snapshot-${day}.tar.gz`,
  sizeBytes: 5_033_165 - day * 40_000,
  sizeMb: 4.8,
  checksum: "sha256:0123456789abcdef",
  status: "completed",
  origin: "scheduled",
  locations: ["local", "s3"],
  createdAt: iso(
    TODAY - day * DAY + 2 * HOUR - (NOW % DAY < 2 * HOUR ? DAY : 0)
  ),
}))

const rule = (
  id: ApiAlertRuleStatus["id"],
  more: Partial<ApiAlertRuleStatus> = {}
): ApiAlertRuleStatus => ({ id, enabled: true, firing: [], ...more })
const alerts = {
  firing: [],
  rules: [
    rule("node_disk", { threshold: 85, minutes: 5 }),
    rule("node_memory", { threshold: 90, minutes: 10 }),
    rule("node_offline", {
      minutes: 5,
      lastFiredAt: ago(9 * DAY),
      lastTarget: "office-1",
    }),
    rule("service_down", { minutes: 5 }),
    rule("service_oom"),
    rule("cron_failed"),
    rule("fugu_down", { minutes: 5 }),
    rule("domain_dns", { minutes: 15 }),
    rule("backup_failed"),
    rule("backup_overdue"),
  ],
  deliveryFailures: [],
}

const fugu: ServiceFugu = {
  mode: "block",
  profile: "strict",
  failClosed: false,
  ban: "30m",
  exclusions: [
    { path: "/search", rule: "native_rule:942190", field: "ARGS.q" },
  ],
  node: FUGU_NODE,
  bans: [],
  checks: { count: 18_240, p50Ms: 2, p95Ms: 6 },
}
const ownRules: FuguOwnRule[] = [
  {
    id: "r1",
    name: "Our uptime check",
    action: "allow",
    enabled: true,
    any: [[{ field: "ip", is: "in", value: "203.0.113.64/28" }]],
    since: ago(40 * DAY),
    matches: 20_160,
    lastMatch: ago(MINUTE),
  },
  {
    id: "r2",
    name: "Office",
    action: "watch",
    enabled: true,
    serviceId: "wiki",
    any: [[{ field: "ip", is: "equal", value: "198.51.100.23" }]],
    since: ago(31 * DAY),
    matches: 412,
    lastMatch: ago(2 * HOUR),
  },
  {
    id: "r3",
    name: "No WordPress here",
    action: "deny",
    enabled: true,
    any: [
      [{ field: "path", is: "contains", value: "/wp-" }],
      [{ field: "path", is: "below", value: "/xmlrpc.php" }],
    ],
    since: ago(20 * DAY),
    matches: 1_934,
    lastMatch: ago(6 * MINUTE),
  },
  {
    id: "r4",
    name: "Old scraper",
    action: "deny",
    enabled: true,
    serviceId: "api",
    any: [
      [
        { field: "user_agent", is: "contains", value: "example-scraper" },
        { field: "path", is: "below", value: "/v1/products" },
      ],
    ],
    since: ago(3 * DAY),
    until: iso(NOW + 27 * DAY),
    matches: 287,
    lastMatch: ago(44 * MINUTE),
  },
]

/** What people search for, and not an attack. */
const honest = {
  ...FUGU_EVENTS.find(({ seq }) => seq === 4)!,
  serviceId: STOREFRONT,
  serviceName: STOREFRONT,
  host: "shop.example.com",
  path: "/search",
  at: ago(MINUTE / 2),
  action: "blocked",
  rules: [{ name: "native_rule:942190", variables: ["ARGS.q"] }],
}

const attack = {
  ...FUGU_EVENTS[2],
  id: "01MB8QCGPPY68MXB7XXTTXVMVG",
  query: "id=1%27%20UNION%20SELECT%20username,password%20FROM%20users--",
  userAgent: "sqlmap/1.9",
  asn: 64500,
  asOwner: "Example Hosting",
  rules: [
    { name: "native_rule:942100", variables: ["ARGS.id"] },
    { name: "native_rule:942190", variables: ["ARGS.id"] },
    { name: "native_rule:913100", variables: ["REQUEST_HEADERS.User-Agent"] },
  ],
}

const pro: TakoPro = {
  available: true,
  installed: true,
  applying: false,
  error: "",
  installationId: "0123456789abcdef0123456789abcdef",
  status: {
    phase: "active",
    pro: true,
    features: [
      "reports",
      "report-mail",
      "review",
      "status-pages",
      "network-rules",
      "brand",
      "page-password",
    ],
    licenseId: "EXAMPLE",
    plan: "pro",
    maxNodes: 5,
    nodesInUse: 2,
    expiresAt: iso(TODAY + 300 * DAY).slice(0, 10),
    reportName: "Juniper Studio",
    weeklyOff: false,
    slowOff: false,
    online: "check-in",
    checkedAt: ago(3 * HOUR),
  },
}
const withPro = (more: [string, unknown][] = []): [string, unknown][] => [
  ["fugu/pro", pro],
  ["fugu/pro/api/status", pro.status],
  ["fugu/pro/api/mailings", { mailings: [], hasMailServer: true }],
  ...more,
]

// The last whole week, which begins on a Monday.
const monday = TODAY - (((new Date(TODAY).getUTCDay() + 6) % 7) + 7) * DAY
const week = (back: number) => {
  const first = iso(monday - back * 7 * DAY).slice(0, 10)
  const end = iso(monday - (back - 1) * 7 * DAY).slice(0, 10)
  const thursday = new Date(monday - back * 7 * DAY + 3 * DAY)
  const number = Math.ceil(
    ((+thursday - Date.UTC(thursday.getUTCFullYear(), 0, 1)) / DAY + 1) / 7
  )
  return {
    id: `${thursday.getUTCFullYear()}-W${String(number).padStart(2, "0")}`,
    first,
    end,
  }
}
const stopped = [84, 61, 132, 97, 70, 41, 38]
const report: FuguReport = {
  period: week(0),
  project: "",
  stopped: 523,
  passed: 24,
  banned: 9,
  before: { stopped: 418, passed: 31, banned: 6 },
  hasBefore: true,
  days: stopped.map((n, i) => ({ stopped: n, passed: 2 + (i % 4), banned: 1 })),
  services: [
    { name: "storefront", stopped: 341, passed: 6, banned: 7 },
    { name: "api", stopped: 182, passed: 0, banned: 2 },
    { name: "search", stopped: 0, passed: 18, banned: 0 },
  ],
  rules: [
    {
      name: "crowdsecurity/vpatch-env-access",
      n: 214,
      label: "Known attack: env access",
    },
    {
      name: "native_rule:942100",
      n: 139,
      label: "SQL injection (rule 942100)",
    },
    {
      name: "native_rule:930120",
      n: 88,
      label: "Reading files of the server (rule 930120)",
    },
  ],
  summary:
    "523 requests were stopped, 25% more than in the week before. Most of them were aimed at storefront. api was down for 4 minutes in all.",
  countries: [
    { country: "NL", n: 201 },
    { country: "US", n: 148 },
    { country: "SG", n: 73 },
    { country: "DE", n: 52 },
    { country: "ID", n: 21 },
  ],
  located: 547,
  hasRequests: true,
  uptime: [
    { name: "storefront", percent: 100, down: 0, since: null },
    { name: "api", percent: 99.96, down: 240, since: null },
    { name: "search", percent: 100, down: 0, since: null },
  ],
}

const findings: FuguFinding[] = [
  {
    serviceId: "search",
    service: "search",
    rules: ["native_rule:942190"],
    path: "/",
    examples: ["q=select+a+lamp+from+the+list"],
    visitors: 14,
    requests: 31,
    blocked: 0,
    lastDay: iso(TODAY).slice(0, 10),
  },
  {
    serviceId: STOREFRONT,
    service: STOREFRONT,
    rules: ["native_rule:932100", "native_rule:932160"],
    path: "/reviews",
    examples: [],
    visitors: 5,
    requests: 8,
    blocked: 8,
    lastDay: iso(TODAY - DAY).slice(0, 10),
  },
]

const statusPage: StatusPage = {
  id: "shop",
  domain: "status.example.com",
  name: "Harbor Bakery",
  services: [STOREFRONT, "api", "search"],
  groups: [{ name: "For developers", services: ["api-docs"] }],
  labels: {
    [STOREFRONT]: {
      name: "Online store",
      about: "Products, cart and checkout",
    },
    api: { name: "Order API", about: "" },
    search: { name: "Search", about: "" },
    "api-docs": { name: "API docs", about: "" },
  },
  announcements: [],
  hasLogo: false,
  subscribers: 42,
}

const provider = {
  id: "git-1",
  type: "github",
  name: "GitHub (example)",
  username: "example",
  connected: true,
  authMethod: "github_app",
  connectedAt: ago(60 * DAY),
  installationId: 1,
  accountType: "Organization",
}
const repository = {
  id: "repo-1",
  providerId: "git-1",
  name: "shop",
  fullName: "example/shop",
  defaultBranch: "main",
  isPrivate: true,
  htmlUrl: "https://github.com/example/shop",
  updatedAt: ago(DAY),
  autoDeploy: true,
  installationId: 1,
  account: "example",
  accountType: "Organization",
}

const heading = (name: string | RegExp) => (page: Page) =>
  expect(page.getByRole("heading", { name }).first()).toBeVisible()

shoot([
  {
    name: "audit-log",
    path: "/audit-logs",
    // A phone hides the column of this text, so it only has to be in the table.
    ready: (page) =>
      expect(page.getByText(/node: tokyo-1/).first()).toBeAttached(),
  },
  {
    name: "backups",
    path: "/settings#backups",
    more: [
      ["backups/snapshots", snapshots],
      [
        "settings",
        {
          s3_buckets: [
            {
              id: "b1",
              name: "Backups",
              bucket: "tako-backups",
              isDefault: true,
            },
          ],
          backup_schedule: {
            enabled: true,
            frequency: "daily",
            timeUtc: "02:00",
            retentionDays: 30,
          },
        },
      ],
    ],
    ready: (page) => expect(page.getByText(/^5 snapshots/)).toBeVisible(),
  },
  {
    name: "connect-node",
    path: "/nodes",
    more: [
      ["settings", { platform_settings: { masterGrpcHost: "203.0.113.10" } }],
    ],
    ready: async (page) => {
      await page.route("**/api/v1/nodes/enroll-token", (route) =>
        route.fulfill({
          json: {
            token: "EXAMPLE-TOKEN-WORKS-ONCE",
            ca_fingerprint: "0123456789abcdef".repeat(4),
          },
        })
      )
      await page.getByRole("button", { name: "Connect Node" }).click()
      await expect(page.getByText("EXAMPLE-TOKEN").first()).toBeVisible()
    },
  },
  {
    name: "create-service",
    path: "/projects/shop",
    more: [
      ["settings", { git_providers: [provider], synced_repos: [repository] }],
    ],
    ready: async (page) => {
      await page.getByRole("button", { name: "New Service" }).first().click()
      const dialog = page.getByRole("dialog")
      for (const [placeholder, option] of [
        ["Select GitHub account...", /^example/],
        ["Select repository...", /^shop/],
      ] as const) {
        const select = dialog.getByText(placeholder)
        // The only choice is taken by itself.
        if (!(await select.isVisible())) continue
        await select.click()
        await page.getByRole("option", { name: option }).click()
      }
      await dialog.getByPlaceholder("e.g. auth-gateway").fill("storefront")
    },
  },
  {
    name: "crons",
    path: `${PAGE}?tab=crons`,
    more: storefront([
      [
        `services/${STOREFRONT}/crons`,
        [
          cron(
            "Send order reminders",
            "0 7 * * *",
            "npm run reminders",
            TODAY - 17 * HOUR,
            TODAY + 31 * HOUR
          ),
          cron(
            "Clear old carts",
            "30 2 * * *",
            "npm run carts:clear",
            TODAY + 2.5 * HOUR - DAY,
            TODAY + 26.5 * HOUR
          ),
          cron(
            "Weekly report",
            "0 6 * * 1",
            "npm run report -- --week",
            monday + 7 * DAY + 6 * HOUR,
            monday + 14 * DAY + 6 * HOUR
          ),
        ],
      ],
    ]),
    ready: (page) => expect(page.getByText("Weekly report")).toBeVisible(),
  },
  {
    name: "deployment",
    path: `${PAGE}?tab=deployments`,
    more: storefront([
      [`services/${STOREFRONT}`, latest],
      ["services", SERVICES.map((s) => (s.id === STOREFRONT ? latest : s))],
      ["deployments?serviceId=*", deployments],
      ["deployments/dep-1", { ...deployments[0], logs: LOG }],
    ]),
    ready: async (page) => {
      await page.getByRole("button", { name: "View Output" }).click()
      await expect(page.getByText(/Cloning https/)).toBeVisible()
      await page.mouse.move(800, 300)
      await page.mouse.wheel(0, -2_000)
    },
  },
  {
    name: "domains",
    path: settings("domains"),
    more: storefront(),
    ready: (page) =>
      expect(page.getByText(/admin\.shop\.example\.com/).first()).toBeVisible(),
  },
  {
    name: "environment",
    path: settings("env"),
    more: storefront(),
    ready: heading("Environment Variables"),
  },
  {
    name: "general",
    path: settings("general"),
    more: storefront(),
    ready: (page) =>
      expect(page.getByText("Deploy Triggers", { exact: true })).toBeVisible(),
  },
  {
    name: "health-check",
    path: settings("health"),
    more: storefront(),
    ready: (page) => expect(page.getByText(/Test Health/)).toBeVisible(),
  },
  {
    name: "notifications",
    path: "/settings#notifications",
    more: [
      ["alerts", alerts],
      [
        "settings",
        {
          platform_settings: {
            notificationsEnabled: true,
            slackWebhookUrl: "https://hooks.example.com/services/deployments",
            alertWebhookUrl: "https://tools.example.com/hooks/tako",
            heartbeatUrl: "https://status.example.com/ping/tako",
          },
        },
      ],
    ],
    ready: (page) =>
      expect(page.getByText("Node disk is full").first()).toBeVisible(),
  },
  {
    name: "fugu-service",
    path: `${PAGE}?tab=fugu&section=settings`,
    more: storefront([
      [`services/${STOREFRONT}/fugu`, fugu],
      ["fugu/rules", ownRules],
      ["fugu/events*", FUGU_EVENTS.filter((e) => e.serviceId === STOREFRONT)],
    ]),
    ready: (page) =>
      expect(page.getByText("Strict", { exact: true })).toBeVisible(),
  },
  {
    name: "fugu-rules",
    path: "/fugu?tab=rules",
    more: [["fugu/rules", ownRules]],
    ready: (page) => expect(page.getByText("Old scraper")).toBeVisible(),
  },
  {
    name: "fugu-inspect",
    path: "/fugu",
    more: [["fugu/events*", [attack, ...FUGU_EVENTS.slice(3)]]],
    ready: async (page) => {
      await page.getByRole("button", { name: "Inspect" }).first().click()
      await expect(page.getByRole("dialog")).toBeVisible()
    },
  },
  {
    name: "fugu-skip-rule",
    path: `${PAGE}?tab=fugu`,
    more: storefront([
      [`services/${STOREFRONT}/fugu`, { ...fugu, exclusions: [] }],
      ["fugu/events*", [honest, ...FUGU_EVENTS.slice(0, 2)]],
    ]),
    ready: async (page) => {
      await page.getByRole("button", { name: "Not an Attack" }).first().click()
      await expect(page.getByRole("dialog")).toBeVisible()
    },
  },
  {
    name: "tako-pro-license",
    path: "/settings#tako-pro",
    more: withPro(),
    ready: (page) => expect(page.getByText("2 of 5")).toBeVisible(),
  },
  {
    name: "tako-pro-reports",
    path: "/reports",
    more: withPro([
      [
        "fugu/pro/api/reports",
        { weeks: [0, 1, 2].map(week), months: [], projects: ["Shop"] },
      ],
      ["fugu/pro/api/report?*", report],
      [
        "fugu/sources?*",
        {
          requests: 547,
          addresses: [
            { address: "192.0.2.14", asOwner: "Example Hosting", events: 186 },
            { address: "198.51.100.61", asOwner: "Example Cloud", events: 94 },
            { address: "192.0.2.77", asOwner: "Example Telecom", events: 41 },
          ],
        },
      ],
    ]),
    ready: (page) => expect(page.getByText(/^523 requests/)).toBeVisible(),
  },
  {
    name: "tako-pro-review",
    path: "/fugu?tab=review",
    more: withPro([["fugu/pro/api/review", { findings }]]),
    ready: (page) => expect(page.getByText("/reviews")).toBeVisible(),
  },
  {
    name: "tako-pro-status-page",
    path: "/status-pages/shop",
    more: withPro([
      [
        "fugu/pro/api/pages",
        { pages: [statusPage], hasLabels: true, mailError: "" },
      ],
    ]),
    ready: (page) =>
      expect(page.getByText("Online store").first()).toBeVisible(),
  },
])
