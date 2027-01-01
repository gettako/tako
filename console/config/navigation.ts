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
  /** Only shown while the reports of Tako Pro can be opened. */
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
        commandLabel: "Dashboard Overview",
      },
      {
        name: "Projects",
        href: "/projects",
        icon: FolderIcon,
        commandLabel: "Projects & Services",
      },
      {
        name: "Deployments",
        href: "/deployments",
        icon: RocketLaunchIcon,
        commandLabel: "Deployment Queue & History",
      },
      {
        name: "Live Traffic",
        href: "/live",
        icon: BroadcastIcon,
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
        commandLabel: "Cluster Nodes",
      },
      {
        name: "Monitoring",
        href: "/monitor",
        icon: PulseIcon,
        commandLabel: "Cluster Monitoring",
      },
      {
        name: "Fugu WAF",
        href: "/fugu",
        icon: ShieldCheckIcon,
        commandLabel: "Fugu WAF: Caught Requests",
        onlyWithFugu: true,
      },
    ],
  },
  {
    title: "Sharing",
    items: [
      {
        name: "Reports",
        href: "/reports",
        icon: ChartBarIcon,
        commandLabel: "Uptime and Fugu Reports",
        onlyReports: true,
      },
      {
        name: "Status Pages",
        href: "/status-pages",
        icon: BrowserIcon,
        onlyWithPro: true,
      },
    ],
  },
  {
    title: "System",
    items: [
      {
        name: "Audit Log",
        href: "/audit-logs",
        icon: ScrollIcon,
      },
      {
        name: "Settings",
        href: "/settings",
        icon: GearIcon,
        commandLabel: "Cluster Settings",
      },
      {
        name: "Profile",
        href: "/profile",
        icon: UserIcon,
        commandLabel: "User Profile & Security",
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
