import { Boxes, FileCode2, Package } from "lucide-react"

import { cn } from "@/lib/utils"
import { SERVICE_TYPE, type ServiceType } from "@/types/platform"

const TABS = [
  {
    type: SERVICE_TYPE.DOCKERFILE,
    label: "Application",
    short: "Application",
    icon: FileCode2,
  },
  {
    type: SERVICE_TYPE.IMAGE,
    label: "Container Image",
    short: "Image",
    icon: Package,
  },
  {
    type: SERVICE_TYPE.COMPOSE,
    label: "Compose",
    short: "Compose",
    icon: Boxes,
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
      aria-label="Deploy type"
      className="grid grid-cols-3 gap-1 rounded-md bg-muted p-1"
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
              "flex min-h-11 flex-col items-center justify-center gap-1 rounded-sm px-2 text-[11px] font-medium transition-colors sm:min-h-9 sm:flex-row sm:gap-1.5 sm:text-xs",
              active
                ? "bg-primary text-primary-foreground"
                : "text-muted-foreground hover:bg-background hover:text-foreground"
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
