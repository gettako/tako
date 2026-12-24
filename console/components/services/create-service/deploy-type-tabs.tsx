import { CubeIcon, FileCodeIcon, PackageIcon } from "@phosphor-icons/react"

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
] as const

interface DeployTypeTabsProps {
  type: ServiceType
  onChange: (type: ServiceType) => void
}

export function DeployTypeTabs({ type, onChange }: DeployTypeTabsProps) {
  return (
    <div
      role="tablist"
      aria-label="Service type"
      className="grid grid-cols-3 rounded-xl bg-muted p-0.5"
    >
      {TABS.map((tab) => {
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
              "flex min-h-11 flex-col items-center justify-center gap-1 rounded-lg border px-2 text-xs font-medium transition-colors sm:min-h-9 sm:flex-row sm:gap-1.5 sm:text-xs",
              active
                ? "border-input bg-card text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground"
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
