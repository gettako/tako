import type { Route } from "next"
import {
  type Icon,
  BroadcastIcon,
  BrowserIcon,
  ChartBarIcon,
  FolderIcon,
  GearIcon,
  HardDrivesIcon,
  PulseIcon,
  RocketLaunchIcon,
  ScrollIcon,
  ShieldCheckIcon,
  SquaresFourIcon,
  UserIcon,
} from "@phosphor-icons/react"

export interface NavigationItem {
  name: string
  href: Route
  icon: Icon
  commandLabel?: string
  inSidebar?: boolean
  /** Only shown while Fugu is in use. */
  onlyWithFugu?: boolean
  /** Only shown to an admin while there is a license of Tako Pro. */
  onlyWithPro?: boolean
  /** Only shown with reports of Tako Pro and without Fugu, whose page has a tab for them. */
  onlyReports?: boolean
}

export interface NavigationGroup {
  title: string
  items: NavigationItem[]
}

export const navigationGroups: NavigationGroup[] = [
  {
    title: "Platform",
    items: [
      {
        name: "Dashboard",
        href: "/dashboard",
        icon: SquaresFourIcon,
        commandLabel: "Dashboard overview",
      },
      {
        name: "Projects",
        href: "/projects",
        icon: FolderIcon,
        commandLabel: "Projects & services",
      },
      {
        name: "Deployments",
        href: "/deployments",
        icon: RocketLaunchIcon,
        commandLabel: "Deployment queue & history",
      },
      {
        name: "Live traffic",
        href: "/live",
        icon: BroadcastIcon,
        commandLabel: "Live traffic",
        inSidebar: false,
      },
    ],
  },
  {
    title: "Infrastructure",
    items: [
      {
        name: "Nodes",
        href: "/nodes",
        icon: HardDrivesIcon,
        commandLabel: "Cluster nodes",
      },
      {
        name: "Monitoring",
        href: "/monitor",
        icon: PulseIcon,
        commandLabel: "Cluster monitoring",
      },
      {
        name: "Fugu WAF",
        href: "/fugu",
        icon: ShieldCheckIcon,
        commandLabel: "Fugu WAF: caught requests",
        onlyWithFugu: true,
      },
      {
        name: "Reports",
        href: "/reports",
        icon: ChartBarIcon,
        commandLabel: "Uptime reports",
        onlyReports: true,
      },
      {
        name: "Status pages",
        href: "/status-pages",
        icon: BrowserIcon,
        commandLabel: "Public status pages",
        onlyWithPro: true,
      },
    ],
  },
  {
    title: "System",
    items: [
      {
        name: "Audit log",
        href: "/audit-logs",
        icon: ScrollIcon,
        commandLabel: "Audit log",
      },
      {
        name: "Settings",
        href: "/settings",
        icon: GearIcon,
        commandLabel: "Cluster settings",
      },
      {
        name: "Profile",
        href: "/profile",
        icon: UserIcon,
        commandLabel: "User profile & security",
        inSidebar: false,
      },
    ],
  },
]

export const sidebarNavigationGroups: NavigationGroup[] = navigationGroups
  .map((group) => ({
    ...group,
    items: group.items.filter((item) => item.inSidebar !== false),
  }))
  .filter((group) => group.items.length > 0)
