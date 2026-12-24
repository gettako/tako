"use client"

import * as React from "react"
import { usePathname, useRouter } from "next/navigation"
import { motion } from "motion/react"

import { ControlPlaneLoading } from "@/components/layout/control-plane-loading"
import { GlobalCommandPalette } from "@/components/command-palette/global-command-palette"
import { AppHeader } from "@/components/layout/app-header"
import { AppSidebar } from "@/components/layout/app-sidebar"
import { MobileBottomBar } from "@/components/layout/mobile-bottom-bar"
import { MobileNavigation } from "@/components/layout/mobile-navigation"
import { usePlatformData } from "@/context/platform-data-context"
import { useDeploymentQueue } from "@/hooks/use-deployments"
import { buildBreadcrumbs } from "@/lib/breadcrumbs"
import { cn } from "@/lib/utils"

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname()
  const router = useRouter()
  const [mobileMenuOpen, setMobileMenuOpen] = React.useState(false)
  const [isCollapsed, setIsCollapsed] = React.useState(false)
  const { nodes, projects, services, status, error } = usePlatformData()
  const { data: activeQueue = [] } = useDeploymentQueue(
    status === "authenticated"
  )

  const breadcrumbs = React.useMemo(
    () => buildBreadcrumbs(pathname, { nodes, projects, services }),
    [pathname, nodes, projects, services]
  )

  const navBadges: Record<string, string | undefined> = {
    "/projects": projects.length > 0 ? `${projects.length}` : undefined,
    "/deployments":
      activeQueue.length > 0 ? `${activeQueue.length}` : undefined,
    "/nodes": nodes.length > 0 ? `${nodes.length}` : undefined,
  }

  React.useEffect(() => {
    if (status === "unauthenticated") {
      router.replace("/login")
    }
  }, [status, router])

  if (status === "loading") {
    return <ControlPlaneLoading />
  }

  if (status === "unauthenticated") {
    return null
  }

  if (status === "error") {
    return (
      <div className="flex h-screen w-full items-center justify-center bg-background p-6">
        <div className="tk-enter max-w-md space-y-2 border border-destructive/30 bg-card p-5 text-center">
          <p className="text-sm font-semibold text-foreground">
            Master unavailable
          </p>
          <p className="text-xs text-muted-foreground">
            {error || "The Tako server did not respond."}
          </p>
        </div>
      </div>
    )
  }

  return (
    <div className="tk-frame-bg flex h-dvh w-full overflow-hidden text-foreground">
      <AppSidebar isCollapsed={isCollapsed} navBadges={navBadges} />

      <MobileNavigation
        open={mobileMenuOpen}
        onClose={() => setMobileMenuOpen(false)}
        navBadges={navBadges}
      />

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[var(--tk-strip)] lg:my-2 lg:mr-2 lg:rounded-2xl">
        <AppHeader
          breadcrumbs={breadcrumbs}
          isCollapsed={isCollapsed}
          onToggleSidebar={() => setIsCollapsed((prev) => !prev)}
        />

        {/* Page Content: Scrollable independent area with stable scrollbar gutter and smooth page transition */}
        <main className="flex-1 [scrollbar-gutter:stable] overflow-y-auto rounded-t-2xl bg-[var(--tk-page)] p-5 pb-28 sm:p-6 lg:p-8">
          <motion.div
            key={pathname}
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
            className={cn(
              "mx-auto w-full",
              pathname !== "/live" && "max-w-[1440px]"
            )}
          >
            {children}
          </motion.div>
        </main>

        <MobileBottomBar onOpenMore={() => setMobileMenuOpen(true)} />

        {/* Global ⌘K command palette */}
        <GlobalCommandPalette />
      </div>
    </div>
  )
}
