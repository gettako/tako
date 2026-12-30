"use client"

import {
  type Icon,
  ArchiveIcon,
  CpuIcon,
  GearIcon,
  HeartbeatIcon,
  KeyIcon,
  NetworkIcon,
  SidebarSimpleIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { SearchableSelect } from "@/components/ui/searchable-select"
import { cn } from "@/lib/utils"
import { SERVICE_TYPE, type ServiceType } from "@/types/platform"
import { motion } from "motion/react"

export type SettingsSection =
  | "general"
  | "domains"
  | "specs"
  | "env"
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
    label: "Domains & ports",
    description: "Domain routes and published ports",
    icon: NetworkIcon,
  },
  {
    id: "specs",
    label: "CPU & memory",
    description: "Limits per container and replicas",
    icon: CpuIcon,
  },
  {
    id: "env",
    label: "Environment & volumes",
    description: "Variables, persistent volumes and bind mounts",
    icon: KeyIcon,
  },
  {
    id: "health",
    label: "Health checks",
    description: "How Tako checks the service is up",
    icon: HeartbeatIcon,
  },
  {
    id: "backups",
    label: "Backups & S3 storage",
    description: "Automated snapshot schedule & S3 destination",
    icon: ArchiveIcon,
  },
  {
    id: "danger",
    label: "Danger zone",
    description: "Move or delete this service",
    icon: WarningIcon,
  },
]

const EXTERNAL_TABS: SettingsSection[] = ["general", "domains", "danger"]

/** A Compose service sets limits and replicas in its compose file. */
export function serviceSettingsTabs(serviceType: ServiceType) {
  if (serviceType === SERVICE_TYPE.EXTERNAL) {
    return SERVICE_SETTINGS_TABS.filter((tab) =>
      EXTERNAL_TABS.includes(tab.id)
    ).map((tab) =>
      tab.id === "general"
        ? { ...tab, description: "Name, address and node" }
        : tab.id === "domains"
          ? { ...tab, label: "Domains", description: "Domain routes" }
          : tab
    )
  }
  return SERVICE_SETTINGS_TABS.filter(
    (tab) => tab.id !== "specs" || serviceType !== SERVICE_TYPE.COMPOSE
  )
}

interface ServiceSettingsTabsProps {
  serviceType: ServiceType
  isDatabase: boolean
  activeSection: SettingsSection
  onSelect: (section: SettingsSection) => void
  isCollapsed?: boolean
  onToggleCollapse?: () => void
}

export function ServiceSettingsTabs({
  serviceType,
  isDatabase,
  activeSection,
  onSelect,
  isCollapsed = false,
  onToggleCollapse,
}: ServiceSettingsTabsProps) {
  const tabs = serviceSettingsTabs(serviceType).map((tab) =>
    isDatabase && tab.id === "domains"
      ? { ...tab, label: "Ports", description: "Published ports" }
      : tab
  )
  return (
    <aside
      className={cn(
        "w-full shrink-0 transition-[width] duration-180 ease-in-out lg:sticky lg:top-6",
        isCollapsed ? "lg:w-[68px]" : "lg:w-64"
      )}
    >
      <SearchableSelect
        className="lg:hidden"
        quiet
        aria-label="Service settings section"
        value={activeSection}
        onChange={(id) => onSelect(id as SettingsSection)}
        options={tabs.map((tab) => ({
          value: tab.id,
          label: tab.label,
          icon: tab.icon,
        }))}
      />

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
              Service settings
            </span>
          )}
          {onToggleCollapse && (
            <button
              type="button"
              onClick={onToggleCollapse}
              className={cn(
                "flex size-8 items-center justify-center text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
                isCollapsed && "mx-auto"
              )}
              title={isCollapsed ? "Expand Sidebar" : "Collapse Sidebar"}
              aria-label={isCollapsed ? "Expand Sidebar" : "Collapse Sidebar"}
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
                    ? "font-semibold text-destructive"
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
                      ? "rounded-md bg-destructive/10"
                      : "rounded-md bg-muted"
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
                            ? "text-destructive/80"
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
