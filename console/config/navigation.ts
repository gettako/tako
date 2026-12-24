import type { Route } from "next"
import {
  type Icon,
  BroadcastIcon,
  FolderIcon,
  GearIcon,
  HardDrivesIcon,
  PulseIcon,
  RocketLaunchIcon,
  ScrollIcon,
  SquaresFourIcon,
  UserIcon,
} from "@phosphor-icons/react"

export interface NavigationItem {
  name: string
  href: Route
  icon: Icon
  commandLabel?: string
  inSidebar?: boolean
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
        commandLabel: "Live Telemetry Traffic",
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
    ],
  },
  {
    title: "System",
    items: [
      {
        name: "Logs",
        href: "/audit-logs",
        icon: ScrollIcon,
        commandLabel: "Audit Logs",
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
