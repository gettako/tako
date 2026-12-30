"use client"

import * as React from "react"
import {
  CaretDownIcon,
  CubeIcon,
  FileCodeIcon,
  GlobeIcon,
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
  size?: "sm" | "default"
}

export function CreateServiceDropdown({
  onSelectType,
  className,
  size = "default",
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
    <div className={cn("relative inline-flex gap-px", className)} ref={menuRef}>
      {/* Primary Split Button */}
      <Button
        type="button"
        size={size}
        onClick={() => handleSelect(SERVICE_TYPE.DOCKERFILE)}
        className="rounded-r-none"
      >
        <PlusIcon />
        <span>New Service</span>
      </Button>

      {/* Dropdown Chevron Toggle */}
      <Button
        type="button"
        size={size}
        onClick={() => setIsOpen((prev) => !prev)}
        className="rounded-l-none"
        aria-label="Select service type"
        aria-expanded={isOpen}
        aria-haspopup="true"
      >
        <CaretDownIcon
          className={cn(
            "transition-transform duration-120",
            isOpen && "rotate-180"
          )}
        />
      </Button>

      {/* Floating Dropdown Menu */}
      {isOpen && (
        <div
          role="menu"
          aria-orientation="vertical"
          className="absolute top-full -right-12 z-50 mt-1 w-80 animate-in rounded-xl border border-border bg-popover p-1 text-popover-foreground shadow-lg fade-in-50 slide-in-from-bottom-1 sm:right-0"
        >
          <div className="px-2 py-1 tk-label text-muted-foreground">
            Service type
          </div>

          {/* Option 1: Application (Dockerfile / Repo) */}
          <button
            type="button"
            role="menuitem"
            onClick={() => handleSelect(SERVICE_TYPE.DOCKERFILE)}
            className="flex w-full items-start gap-3 p-2 text-left transition-colors hover:bg-muted/60 focus:bg-muted/60 focus:outline-none"
          >
            <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-border bg-muted text-primary">
              <FileCodeIcon className="size-4" />
            </div>
            <div className="flex-1">
              <div className="flex items-center justify-between">
                <span className="text-sm font-semibold text-foreground">
                  Application
                </span>
                <span className="bg-muted px-1.5 py-0.5 font-mono text-xs font-medium text-muted-foreground">
                  Single container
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
            <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-border bg-muted text-primary">
              <PackageIcon className="size-4" />
            </div>
            <div className="flex-1">
              <div className="flex items-center justify-between">
                <span className="text-sm font-semibold text-foreground">
                  Container image
                </span>
                <span className="bg-muted px-1.5 py-0.5 font-mono text-xs font-medium text-muted-foreground">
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
              <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-border bg-muted text-primary">
                <CubeIcon className="size-4" />
              </div>
              <div className="flex-1">
                <div className="flex items-center justify-between">
                  <span className="text-sm font-semibold text-foreground">
                    Docker Compose
                  </span>
                  <span className="bg-muted px-1.5 py-0.5 font-mono text-xs font-medium text-muted-foreground">
                    Compose stack
                  </span>
                </div>
                <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
                  Run several containers, networks and volumes from one Compose
                  file.
                </p>
              </div>
            </button>
          )}

          {/* Option 4: External */}
          {isAdminRole(currentUser.role) && (
            <button
              type="button"
              role="menuitem"
              onClick={() => handleSelect(SERVICE_TYPE.EXTERNAL)}
              className="mt-0.5 flex w-full items-start gap-3 p-2 text-left transition-colors hover:bg-muted/60 focus:bg-muted/60 focus:outline-none"
            >
              <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center border border-border bg-muted text-primary">
                <GlobeIcon className="size-4" />
              </div>
              <div className="flex-1">
                <div className="flex items-center justify-between">
                  <span className="text-sm font-semibold text-foreground">
                    External service
                  </span>
                  <span className="bg-muted px-1.5 py-0.5 font-mono text-xs font-medium text-muted-foreground">
                    Outside Tako
                  </span>
                </div>
                <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
                  Send a domain to something that Tako does not run, such as a
                  hosting panel or another server.
                </p>
              </div>
            </button>
          )}
        </div>
      )}
    </div>
  )
}
