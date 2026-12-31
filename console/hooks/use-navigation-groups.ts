"use client"

import type { NavigationGroup } from "@/config/navigation"
import { useFuguInUse } from "@/hooks/use-fugu"
import { useHasStatusPages } from "@/hooks/use-tako-pro"

/** Leaves out what this cluster has no use for. */
export function useNavigationGroups(
  groups: NavigationGroup[]
): NavigationGroup[] {
  const fugu = useFuguInUse()
  const pro = useHasStatusPages()
  return groups.map((group) => ({
    ...group,
    items: group.items.filter(
      (item) => (fugu || !item.onlyWithFugu) && (pro || !item.onlyWithPro)
    ),
  }))
}
