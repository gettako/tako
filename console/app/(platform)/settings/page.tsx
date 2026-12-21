import type { Metadata } from "next"

import { SettingsView } from "@/components/settings/settings-view"

export const metadata: Metadata = {
  title: "Settings",
  description:
    "Operators, storage buckets, Git, TLS domains and agent settings.",
}

export default function SettingsPage() {
  return <SettingsView />
}
