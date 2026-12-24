"use client"

import * as React from "react"

import { ProfileActivityTab } from "@/components/profile/profile-activity-tab"
import { ProfileGeneralTab } from "@/components/profile/profile-general-tab"
import { ProfileHeader } from "@/components/profile/profile-header"
import { ProfileSecurityTab } from "@/components/profile/profile-security-tab"
import { ProfileSessionsTab } from "@/components/profile/profile-sessions-tab"
import { TabBar } from "@/components/ui/tab-bar"
import { siteConfig } from "@/config/site"
import { usePlatformData } from "@/context/platform-data-context"
import { useSessions } from "@/hooks/use-auth"
import { useUrlParam } from "@/hooks/use-url-param"
import { motion } from "motion/react"

export type ProfileTab = "general" | "security" | "sessions" | "activity"

export const PROFILE_TABS: ProfileTab[] = [
  "general",
  "security",
  "sessions",
  "activity",
]

const badge = (content: string | number) => (
  <span className="bg-muted px-1.5 py-0.5 font-mono text-xs">{content}</span>
)

export function ProfileView() {
  const { currentUser } = usePlatformData()
  const { data: sessions = [] } = useSessions()
  const [activeTab, setActiveTab] = useUrlParam("tab", PROFILE_TABS)

  React.useEffect(() => {
    const tabTitles: Record<ProfileTab, string> = {
      general: "Profile",
      security: "Security · Profile",
      sessions: "Sessions · Profile",
      activity: "Activity Log · Profile",
    }
    const titlePrefix = tabTitles[activeTab] || "Profile"
    document.title = `${titlePrefix} | ${siteConfig.name}`
  }, [activeTab])

  return (
    <div className="space-y-6">
      {/* 1. Header with Operator Credentials */}
      <ProfileHeader />

      {/* 2. Responsive Tab Navigation */}
      <TabBar
        label="Profile Sections"
        value={activeTab}
        onChange={setActiveTab}
        tabs={[
          { id: "general", label: "General Profile" },
          {
            id: "security",
            label: "Security & Credentials",
            extra: currentUser.twoFactorEnabled && badge("2FA Active"),
          },
          {
            id: "sessions",
            label: "Active Sessions",
            extra: badge(sessions.length),
          },
          { id: "activity", label: "Audit Activity" },
        ]}
      />

      {/* 3. Tab Content View */}
      <motion.div
        key={activeTab}
        initial={{ opacity: 0, y: 4 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: [0.2, 0, 0, 1] }}
        className="min-h-[420px]"
      >
        {activeTab === "general" && <ProfileGeneralTab />}
        {activeTab === "security" && <ProfileSecurityTab />}
        {activeTab === "sessions" && <ProfileSessionsTab />}
        {activeTab === "activity" && <ProfileActivityTab />}
      </motion.div>
    </div>
  )
}
