import { describe, expect, test } from "bun:test"
import { navigationGroups } from "@/config/navigation"
import { buildBreadcrumbs } from "@/lib/breadcrumbs"

describe("Dashboard Navigation & Monitoring Targets", () => {
  test("navigation items include monitor and live traffic routes", () => {
    const platformGroup = navigationGroups.find((g) => g.title === "Platform")
    const infraGroup = navigationGroups.find(
      (g) => g.title === "Infrastructure"
    )

    expect(platformGroup).toBeDefined()
    expect(infraGroup).toBeDefined()

    const liveItem = platformGroup?.items.find((i) => i.href === "/live")
    expect(liveItem).toBeDefined()
    expect(liveItem?.name).toBe("Live Traffic")

    const monitorItem = infraGroup?.items.find((i) => i.href === "/monitor")
    expect(monitorItem).toBeDefined()
    expect(monitorItem?.name).toBe("Monitoring")
  })

  test("what clients see has a group of its own", () => {
    const sharing = navigationGroups.find((g) => g.title === "Sharing")
    expect(sharing?.items.map((i) => i.name)).toEqual([
      "Reports",
      "Status Pages",
    ])
  })

  test("menu names capitalize every word, and the breadcrumb repeats them", () => {
    for (const { name, href } of navigationGroups.flatMap((g) => g.items)) {
      expect(name).toMatch(/^[A-Z]\w*( [A-Z]\w*)*$/)
      const crumbs = buildBreadcrumbs(href, {
        nodes: [],
        projects: [],
        services: [],
      })
      expect(crumbs.map((c) => c.label)).toEqual([name])
    }
  })

  test("dashboard view exports valid component function", async () => {
    const { DashboardView } =
      await import("@/components/dashboard/dashboard-view")
    expect(typeof DashboardView).toBe("function")
  })
})
