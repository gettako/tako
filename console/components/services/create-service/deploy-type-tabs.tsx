import {
  CubeIcon,
  FileCodeIcon,
  GlobeIcon,
  PackageIcon,
} from "@phosphor-icons/react"

import { usePlatformData } from "@/context/platform-data-context"
import { isAdminRole } from "@/lib/roles"
import { cn } from "@/lib/utils"
import { SERVICE_TYPE, type ServiceType } from "@/types/platform"

const TABS = [
  {
    type: SERVICE_TYPE.DOCKERFILE,
    label: "Application",
    short: "Application",
    icon: FileCodeIcon,
  },
  {
    type: SERVICE_TYPE.IMAGE,
    label: "Container Image",
    short: "Image",
    icon: PackageIcon,
  },
  {
    type: SERVICE_TYPE.COMPOSE,
    label: "Compose",
    short: "Compose",
    icon: CubeIcon,
  },
  {
    type: SERVICE_TYPE.EXTERNAL,
    label: "External",
    short: "External",
    icon: GlobeIcon,
  },
] as const

interface DeployTypeTabsProps {
  type: ServiceType
  onChange: (type: ServiceType) => void
}

export function DeployTypeTabs({ type, onChange }: DeployTypeTabsProps) {
  const { currentUser } = usePlatformData()
  const tabs = isAdminRole(currentUser.role)
    ? TABS
    : TABS.filter(
        ({ type }) =>
          type !== SERVICE_TYPE.COMPOSE && type !== SERVICE_TYPE.EXTERNAL
      )

  return (
    <div
      role="tablist"
      aria-label="Service type"
      className="grid auto-cols-fr grid-flow-col rounded-xl bg-muted p-0.5"
    >
      {tabs.map((tab) => {
        const active = tab.type === type
        return (
          <button
            key={tab.type}
            type="button"
            role="tab"
            aria-selected={active}
            aria-label={tab.label}
            onClick={() => onChange(tab.type)}
            className={cn(
              "flex min-h-11 flex-col items-center justify-center gap-1 px-2 text-xs font-medium transition-colors sm:min-h-9 sm:flex-row sm:gap-1.5 sm:text-xs",
              active
                ? "tk-chip text-foreground"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            <tab.icon className="size-3.5 shrink-0" />
            <span className="sm:hidden">{tab.short}</span>
            <span className="hidden sm:inline">{tab.label}</span>
          </button>
        )
      })}
    </div>
  )
}
