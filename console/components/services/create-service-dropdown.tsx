"use client"

import * as React from "react"
import {
  CaretDownIcon,
  CubeIcon,
  FileCodeIcon,
  PackageIcon,
  PlusIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { isAdminRole } from "@/lib/roles"
import { SERVICE_TYPE, type ServiceType } from "@/types/platform"
import { cn } from "@/lib/utils"

interface CreateServiceDropdownProps {
  onSelectType: (type: ServiceType) => void
  className?: string
  size?: "sm" | "md"
}

export function CreateServiceDropdown({
  onSelectType,
  className,
  size = "md",
}: CreateServiceDropdownProps) {
  const { currentUser } = usePlatformData()
  const [isOpen, setIsOpen] = React.useState(false)
  const menuRef = React.useRef<HTMLDivElement>(null)

  // Close dropdown on outside click or Escape key
  React.useEffect(() => {
    function handleClickOutside(event: MouseEvent) {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) {
        setIsOpen(false)
      }
    }
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") {
        setIsOpen(false)
      }
    }

    if (isOpen) {
      document.addEventListener("mousedown", handleClickOutside)
      document.addEventListener("keydown", handleKeyDown)
    }
    return () => {
      document.removeEventListener("mousedown", handleClickOutside)
      document.removeEventListener("keydown", handleKeyDown)
    }
  }, [isOpen])

  const handleSelect = (type: ServiceType) => {
    setIsOpen(false)
    onSelectType(type)
  }

  return (
    <div className={cn("relative inline-flex", className)} ref={menuRef}>
      {/* Primary Split Button */}
      <Button
        type="button"
        size={size}
        onClick={() => handleSelect(SERVICE_TYPE.DOCKERFILE)}
        className="gap-1.5 text-xs font-medium"
      >
        <PlusIcon className="size-3.5" />
        <span>New Service</span>
      </Button>

      {/* Dropdown Chevron Toggle */}
      <Button
        type="button"
        size={size}
        onClick={() => setIsOpen((prev) => !prev)}
        className="border-l border-primary-foreground/20 px-2 text-xs"
        aria-label="Select service type"
        aria-expanded={isOpen}
        aria-haspopup="true"
      >
        <CaretDownIcon
          className={cn(
            "size-3.5 transition-transform duration-120",
            isOpen && "rotate-180"
          )}
        />
      </Button>

      {/* Floating Dropdown Menu */}
      {isOpen && (
        <div
          role="menu"
          aria-orientation="vertical"
          className="absolute top-full right-0 z-50 mt-1 w-80 animate-in rounded-xl border border-border bg-popover p-1 text-popover-foreground shadow-lg fade-in-50 slide-in-from-bottom-1"
        >
          <div className="px-2 py-1 tk-label text-muted-foreground">
            Service Type
          </div>

          {/* Option 1: Application (Dockerfile / Repo) */}
          <button
            type="button"
            role="menuitem"
            onClick={() => handleSelect(SERVICE_TYPE.DOCKERFILE)}
            className="flex w-full items-start gap-3 p-2 text-left transition-colors hover:bg-muted/60 focus:bg-muted/60 focus:outline-none"
          >
            <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-primary/20 bg-primary/10 text-primary">
              <FileCodeIcon className="size-4" />
            </div>
            <div className="flex-1">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-foreground">
                  Application
                </span>
                <span className="bg-primary/10 px-1.5 py-0.5 font-mono text-xs font-medium text-primary">
                  Single Container
                </span>
              </div>
              <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
                Built from the Dockerfile of a GitHub repository or public Git
                URL, on the target node.
              </p>
            </div>
          </button>

          {/* Option 2: Container Image */}
          <button
            type="button"
            role="menuitem"
            onClick={() => handleSelect(SERVICE_TYPE.IMAGE)}
            className="mt-0.5 flex w-full items-start gap-3 p-2 text-left transition-colors hover:bg-muted/60 focus:bg-muted/60 focus:outline-none"
          >
            <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-sky-500/20 bg-sky-500/10 text-sky-500">
              <PackageIcon className="size-4" />
            </div>
            <div className="flex-1">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-foreground">
                  Container Image
                </span>
                <span className="bg-sky-500/10 px-1.5 py-0.5 font-mono text-xs font-medium text-sky-600 dark:text-sky-400">
                  Pre-built OCI
                </span>
              </div>
              <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
                Run any pre-built Docker or OCI image directly from a registry
                without a Git build step.
              </p>
            </div>
          </button>

          {/* Option 3: Docker Compose */}
          {isAdminRole(currentUser.role) && (
            <button
              type="button"
              role="menuitem"
              onClick={() => handleSelect(SERVICE_TYPE.COMPOSE)}
              className="mt-0.5 flex w-full items-start gap-3 p-2 text-left transition-colors hover:bg-muted/60 focus:bg-muted/60 focus:outline-none"
            >
              <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-emerald-500/20 bg-emerald-500/10 text-emerald-500">
                <CubeIcon className="size-4" />
              </div>
              <div className="flex-1">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-foreground">
                    Docker Compose
                  </span>
                  <span className="bg-emerald-500/10 px-1.5 py-0.5 font-mono text-xs font-medium text-emerald-600 dark:text-emerald-400">
                    Compose Stack
                  </span>
                </div>
                <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
                  Run several containers, networks and volumes from one Compose
                  file.
                </p>
              </div>
            </button>
          )}
        </div>
      )}
    </div>
  )
}
