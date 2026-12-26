"use client"

import type { NavigationGroup } from "@/config/navigation"
import { useFuguInUse } from "@/hooks/use-fugu"

/** Leaves out what this cluster has no use for. */
export function useNavigationGroups(
  groups: NavigationGroup[]
): NavigationGroup[] {
  const fugu = useFuguInUse()
  if (fugu) return groups
  return groups.map((group) => ({
    ...group,
    items: group.items.filter((item) => !item.onlyWithFugu),
  }))
}
