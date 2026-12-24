"use client"

import type { ComponentType } from "react"
import {
  type Icon,
  ArchiveIcon,
  CpuIcon,
  GearIcon,
  GlobeIcon,
  HardDriveIcon,
  HeartbeatIcon,
  KeyIcon,
  NetworkIcon,
  SidebarSimpleIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { useScrollActiveTab } from "@/hooks/use-scroll-active-tab"
import { cn } from "@/lib/utils"
import { SERVICE_TYPE, type ServiceType } from "@/types/platform"
import { motion } from "motion/react"

export type SettingsSection =
  | "general"
  | "domains"
  | "specs"
  | "env"
  | "volumes"
  | "networking"
  | "health"
  | "backups"
  | "danger"

interface ServiceSettingTabItem {
  id: SettingsSection
  label: string
  description: string
  icon: Icon
}

const SERVICE_SETTINGS_TABS: ServiceSettingTabItem[] = [
  {
    id: "general",
    label: "General",
    description: "Name, registry & deploy triggers",
    icon: GearIcon,
  },
  {
    id: "domains",
    label: "Domains & Routing",
    description: "Domains, paths and HTTPS",
    icon: GlobeIcon,
  },
  {
    id: "specs",
    label: "CPU & Memory",
    description: "Limits per container and replicas",
    icon: CpuIcon,
  },
  {
    id: "env",
    label: "Environment Variables",
    description: "Key-value & runtime .env secrets",
    icon: KeyIcon,
  },
  {
    id: "volumes",
    label: "Storage & Volumes",
    description: "Persistent volumes & host bind mounts",
    icon: HardDriveIcon,
  },
  {
    id: "networking",
    label: "Networking & Ports",
    description: "Published ports",
    icon: NetworkIcon,
  },
  {
    id: "health",
    label: "Health Checks",
    description: "How Tako checks the service is up",
    icon: HeartbeatIcon,
  },
  {
    id: "backups",
    label: "Backups & S3 Storage",
    description: "Automated snapshot schedule & S3 destination",
    icon: ArchiveIcon,
  },
  {
    id: "danger",
    label: "Danger Zone",
    description: "Move or delete this service",
    icon: WarningIcon,
  },
]

/** A Compose service sets limits and replicas in its compose file. */
export function serviceSettingsTabs(serviceType: ServiceType) {
  return SERVICE_SETTINGS_TABS.filter(
    (tab) => tab.id !== "specs" || serviceType !== SERVICE_TYPE.COMPOSE
  )
}

interface ServiceSettingsTabsProps {
  serviceType: ServiceType
  activeSection: SettingsSection
  onSelect: (section: SettingsSection) => void
  isCollapsed?: boolean
  onToggleCollapse?: () => void
}

export function ServiceSettingsTabs({
  serviceType,
  activeSection,
  onSelect,
  isCollapsed = false,
  onToggleCollapse,
}: ServiceSettingsTabsProps) {
  const tabs = serviceSettingsTabs(serviceType)
  const chipsRef = useScrollActiveTab<HTMLDivElement>(activeSection)
  return (
    <aside
      className={cn(
        "w-full shrink-0 transition-[width] duration-180 ease-in-out lg:sticky lg:top-6",
        isCollapsed ? "lg:w-[68px]" : "lg:w-64"
      )}
    >
      <div
        ref={chipsRef}
        className="flex scrollbar-none gap-1.5 overflow-x-auto pb-2 lg:hidden"
      >
        {tabs.map((tab) => {
          const isActive = activeSection === tab.id
          const isDanger = tab.id === "danger"

          return (
            <button
              key={tab.id}
              type="button"
              onClick={() => onSelect(tab.id)}
              className={cn(
                "relative flex shrink-0 items-center gap-2 px-3 py-2 text-xs font-medium whitespace-nowrap transition-colors",
                isActive
                  ? isDanger
                    ? "font-semibold text-white"
                    : "font-semibold text-foreground"
                  : isDanger
                    ? "border border-destructive/40 bg-card text-destructive hover:bg-destructive/10"
                    : "border border-border bg-card text-muted-foreground hover:bg-muted hover:text-foreground"
              )}
            >
              {isActive && (
                <motion.div
                  layoutId="service-settings-mobile-indicator"
                  className={cn(
                    "absolute inset-0",
                    isDanger
                      ? "bg-destructive"
                      : "rounded-lg bg-[var(--tk-primary-tint)]"
                  )}
                  transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
                />
              )}
              <span className="relative z-10 flex items-center gap-2">
                <span>{tab.label}</span>
              </span>
            </button>
          )
        })}
      </div>

      <nav
        aria-label="Service settings sections"
        className={cn(
          "tk-enter hidden [scrollbar-width:thin] space-y-1 border border-border bg-card transition-all duration-180 lg:block lg:max-h-[calc(100vh-6rem)] lg:overflow-y-auto",
          isCollapsed ? "p-1.5" : "p-2"
        )}
      >
        <div className="flex items-center justify-between px-2 py-1.5">
          {!isCollapsed && (
            <span className="truncate tk-label text-muted-foreground">
              Service Settings
            </span>
          )}
          {onToggleCollapse && (
            <button
              type="button"
              onClick={onToggleCollapse}
              className={cn(
                "flex size-6 items-center justify-center text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
                isCollapsed && "mx-auto"
              )}
              title={isCollapsed ? "Expand sidebar" : "Collapse sidebar"}
              aria-label={isCollapsed ? "Expand sidebar" : "Collapse sidebar"}
            >
              {isCollapsed ? (
                <SidebarSimpleIcon className="size-3.5" />
              ) : (
                <SidebarSimpleIcon className="size-3.5" />
              )}
            </button>
          )}
        </div>

        {tabs.map((tab) => {
          const Icon = tab.icon
          const isActive = activeSection === tab.id
          const isDanger = tab.id === "danger"

          return (
            <button
              key={tab.id}
              type="button"
              onClick={() => onSelect(tab.id)}
              title={
                isCollapsed ? `${tab.label} — ${tab.description}` : undefined
              }
              className={cn(
                "relative flex items-center text-xs font-medium transition-colors",
                isCollapsed
                  ? "mx-auto size-9 justify-center"
                  : "w-full justify-between px-3 py-2.5 text-left",
                isActive
                  ? isDanger
                    ? "font-semibold text-white"
                    : "font-semibold text-foreground"
                  : isDanger
                    ? "text-destructive hover:bg-destructive/10"
                    : "text-muted-foreground hover:bg-muted hover:text-foreground"
              )}
            >
              {isActive && (
                <motion.div
                  layoutId="service-settings-desktop-indicator"
                  className={cn(
                    "absolute inset-0",
                    isDanger
                      ? "bg-destructive"
                      : "rounded-lg bg-[var(--tk-primary-tint)]"
                  )}
                  transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
                />
              )}
              <div
                className={cn(
                  "relative z-10 flex items-center",
                  isCollapsed ? "justify-center" : "min-w-0 gap-2.5"
                )}
              >
                <Icon
                  weight={isActive ? "duotone" : "regular"}
                  className={cn("shrink-0", isCollapsed ? "size-4" : "size-4")}
                />
                {!isCollapsed && (
                  <div className="flex min-w-0 flex-col">
                    <span className="truncate font-medium">{tab.label}</span>
                    <span
                      className={cn(
                        "truncate text-xs",
                        isActive
                          ? isDanger
                            ? "text-white/80"
                            : "text-muted-foreground"
                          : "text-muted-foreground"
                      )}
                    >
                      {tab.description}
                    </span>
                  </div>
                )}
              </div>
            </button>
          )
        })}
      </nav>
    </aside>
  )
}
