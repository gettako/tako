"use client"

import * as React from "react"
import { PageHeader } from "@/components/layout/page-header"
import { motion } from "motion/react"

import { BackupsPanel } from "@/components/settings/backups-panel"
import { DomainPanel } from "@/components/settings/domain-panel"
import { GitPanel } from "@/components/settings/git-panel"
import { NotificationsPanel } from "@/components/settings/notifications-panel"
import { OverviewPanel } from "@/components/settings/overview-panel"
import { RegistriesPanel } from "@/components/settings/registries-panel"
import { S3StorageSection } from "@/components/settings/s3-storage-section"
import {
  SETTINGS_SECTION,
  SettingsNav,
  SettingsSection,
} from "@/components/settings/settings-nav"
import { TakoProPanel } from "@/components/settings/tako-pro-panel"
import { UsersPanel } from "@/components/settings/users-panel"
import { LoadError } from "@/components/ui/load-error"
import { siteConfig } from "@/config/site"
import { usePlatformData } from "@/context/platform-data-context"
import { cn } from "@/lib/utils"
import { S3BucketConfig } from "@/types/platform"

const VALID_SECTIONS = Object.values(SETTINGS_SECTION)

/** Their forms start from the stored settings, so they wait for them. */
const SECTIONS_WITH_STORED_FORM: SettingsSection[] = [
  SETTINGS_SECTION.STORAGE,
  SETTINGS_SECTION.BACKUPS,
  SETTINGS_SECTION.DOMAIN,
  SETTINGS_SECTION.NOTIFICATIONS,
]

function getSectionFromLocation(): SettingsSection | null {
  if (typeof window === "undefined") return null
  const hash = window.location.hash.replace(/^#/, "").toLowerCase()
  if (VALID_SECTIONS.includes(hash as SettingsSection)) {
    return hash as SettingsSection
  }
  const params = new URLSearchParams(window.location.search)
  const tab = params.get("tab")?.toLowerCase()
  if (tab && VALID_SECTIONS.includes(tab as SettingsSection)) {
    return tab as SettingsSection
  }
  // GitHub comes back to plain /settings after an install.
  if (params.has("installation_id")) return SETTINGS_SECTION.GIT
  return null
}

export function SettingsView() {
  const { settings, settingsQuery, updateSettings, invites, registries } =
    usePlatformData()

  const [activeSection, setActiveSection] = React.useState<SettingsSection>(
    () => getSectionFromLocation() || SETTINGS_SECTION.OVERVIEW
  )

  const [isNavCollapsed, setIsNavCollapsed] = React.useState(false)

  // Sync with browser URL hash & history navigation
  React.useEffect(() => {
    const handleLocationChange = () => {
      const fromUrl = getSectionFromLocation()
      if (fromUrl) {
        setActiveSection(fromUrl)
      }
    }

    handleLocationChange()

    window.addEventListener("hashchange", handleLocationChange)
    window.addEventListener("popstate", handleLocationChange)
    return () => {
      window.removeEventListener("hashchange", handleLocationChange)
      window.removeEventListener("popstate", handleLocationChange)
    }
  }, [])

  const handleSectionChange = React.useCallback((section: SettingsSection) => {
    setActiveSection(section)
    if (typeof window !== "undefined") {
      const url = new URL(window.location.href)
      url.hash = section === SETTINGS_SECTION.OVERVIEW ? "" : section
      url.searchParams.delete("tab")
      window.history.pushState(null, "", url.toString())
    }
  }, [])

  React.useEffect(() => {
    const sectionTitles: Record<SettingsSection, string> = {
      [SETTINGS_SECTION.OVERVIEW]: "Overview",
      [SETTINGS_SECTION.USERS]: "Users & access",
      [SETTINGS_SECTION.REGISTRIES]: "Registries",
      [SETTINGS_SECTION.STORAGE]: "S3 storage",
      [SETTINGS_SECTION.GIT]: "Git providers",
      [SETTINGS_SECTION.BACKUPS]: "Backups",
      [SETTINGS_SECTION.DOMAIN]: "Domains",
      [SETTINGS_SECTION.NOTIFICATIONS]: "Notifications",
      [SETTINGS_SECTION.PRO]: "Tako Pro",
    }
    const sectionName = sectionTitles[activeSection]
    const titlePrefix =
      activeSection === SETTINGS_SECTION.OVERVIEW
        ? "Settings"
        : `${sectionName} · Settings`
    document.title = `${titlePrefix} | ${siteConfig.name}`
  }, [activeSection])

  const s3Buckets = settings.s3Buckets ?? []

  const handleBucketsChange = React.useCallback(
    async (newBuckets: S3BucketConfig[]) => {
      const defaultB = newBuckets.find((b) => b.isDefault) || newBuckets[0]
      await updateSettings({
        s3Buckets: newBuckets,
        ...(defaultB
          ? {
              s3Endpoint: defaultB.endpoint,
              s3Bucket: defaultB.bucket,
              s3Region: defaultB.region,
              s3AccessKey: defaultB.accessKey,
              s3SecretKey: defaultB.secretKey,
              s3ForcePathStyle: defaultB.forcePathStyle,
              s3RetentionDays: defaultB.retentionDays,
            }
          : {}),
      })
    },
    [updateSettings]
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title="Settings"
        description="Team, storage buckets, Git, TLS domains and agent settings."
      />

      {/* Main Settings Layout: Sub-Nav Sidebar + Active Panel */}
      <div className="flex flex-col gap-6 lg:flex-row lg:items-start lg:gap-6">
        {/* Left Column: Vertical Navigation Tabs with smooth width transition */}
        <aside
          className={cn(
            "w-full shrink-0 transition-[width] duration-180 ease-in-out lg:sticky lg:top-6",
            isNavCollapsed ? "lg:w-[68px]" : "lg:w-64"
          )}
        >
          <SettingsNav
            activeSection={activeSection}
            onSectionChange={handleSectionChange}
            pendingInvitesCount={invites.length}
            bucketsCount={s3Buckets.length}
            registriesCount={registries.length}
            isCollapsed={isNavCollapsed}
            onToggleCollapse={() => setIsNavCollapsed(!isNavCollapsed)}
          />
        </aside>

        {/* Right Column: Tab Content */}
        <main className="min-w-0 flex-1">
          <motion.div
            key={activeSection}
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
          >
            {activeSection === SETTINGS_SECTION.OVERVIEW && (
              <OverviewPanel onNavigateToTab={handleSectionChange} />
            )}

            {activeSection === SETTINGS_SECTION.USERS && <UsersPanel />}

            {activeSection === SETTINGS_SECTION.REGISTRIES && (
              <RegistriesPanel />
            )}

            {activeSection === SETTINGS_SECTION.GIT && <GitPanel />}

            {activeSection === SETTINGS_SECTION.PRO && <TakoProPanel />}

            {SECTIONS_WITH_STORED_FORM.includes(activeSection) &&
              !settingsQuery.data &&
              (settingsQuery.error ? (
                <LoadError what="the settings" query={settingsQuery} />
              ) : (
                <p className="text-xs text-muted-foreground">Loading...</p>
              ))}

            {settingsQuery.data && (
              <>
                {activeSection === SETTINGS_SECTION.STORAGE && (
                  <S3StorageSection
                    buckets={s3Buckets}
                    onBucketsChange={handleBucketsChange}
                  />
                )}

                {activeSection === SETTINGS_SECTION.BACKUPS && <BackupsPanel />}

                {activeSection === SETTINGS_SECTION.DOMAIN && <DomainPanel />}

                {activeSection === SETTINGS_SECTION.NOTIFICATIONS && (
                  <NotificationsPanel />
                )}
              </>
            )}
          </motion.div>
        </main>
      </div>
    </div>
  )
}
