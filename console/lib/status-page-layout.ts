import type { StatusPage, StatusPageGroup } from "@/services/tako-pro.service"

/**
 * A status page as one list, from top to bottom. The services below a group are in it, up to the
 * next group, and those above the first group are in none.
 */
export type LayoutItem =
  | { kind: "service"; id: string }
  | { kind: "group"; id: string; name: string; folded: boolean }

type Layout = readonly LayoutItem[]

export function toLayout(
  page: Pick<StatusPage, "services" | "groups">
): LayoutItem[] {
  const groups = page.groups ?? []
  const grouped = new Set(groups.flatMap((group) => group.services))
  const services = (ids: string[]) =>
    ids.map((id): LayoutItem => ({ kind: "service", id }))
  return [
    ...services(page.services.filter((id) => !grouped.has(id))),
    ...groups.flatMap((group, i): LayoutItem[] => [
      {
        kind: "group",
        id: `group-${i}`,
        name: group.name,
        folded: group.folded ?? false,
      },
      ...services(group.services),
    ]),
  ]
}

export function fromLayout(layout: Layout) {
  const services: string[] = []
  const groups: StatusPageGroup[] = []
  for (const item of layout) {
    if (item.kind === "group") {
      groups.push({ name: item.name.trim(), services: [], folded: item.folded })
    } else {
      services.push(item.id)
      groups.at(-1)?.services.push(item.id)
    }
  }
  return { services, groups }
}

/** Where the item and what moves with it ends. A group takes its services along. */
function endOf(layout: Layout, index: number) {
  if (layout[index].kind === "service") return index + 1
  const next = layout.findIndex((it, i) => i > index && it.kind === "group")
  return next < 0 ? layout.length : next
}

const indexOf = (layout: Layout, id: string) =>
  layout.findIndex((it) => it.id === id)

/** The items in the order of the IDs. */
export const inOrder = (layout: Layout, ids: string[]): LayoutItem[] =>
  ids.map((id) => layout[indexOf(layout, id)])

/** The services that move along with a group. */
export function carriedBy(layout: Layout, id: string): string[] {
  const from = indexOf(layout, id)
  return layout.slice(from + 1, endOf(layout, from)).map((it) => it.id)
}

/** The nearest place a group can go to, among the others. It never lands inside another one. */
export function groupPlace(others: Layout, to: number): number {
  return others
    .flatMap((it, i) => (it.kind === "group" ? [i] : []))
    .concat(others.length)
    .reduce((best, at) => (Math.abs(at - to) < Math.abs(best - to) ? at : best))
}

/** The end of the services without a group. */
export function endOfUngrouped(layout: Layout): number {
  const first = layout.findIndex((it) => it.kind === "group")
  return first < 0 ? layout.length : first
}

export function groupOf(layout: Layout, id: string): string | null {
  const index = indexOf(layout, id)
  return (
    layout.findLast((it, i) => i < index && it.kind === "group")?.id ?? null
  )
}

export function addService(layout: Layout, id: string): LayoutItem[] {
  const at = endOfUngrouped(layout)
  return [...layout.slice(0, at), { kind: "service", id }, ...layout.slice(at)]
}

/** The services of a removed group stay on the page. */
export function removeItem(layout: Layout, id: string): LayoutItem[] {
  const from = indexOf(layout, id)
  const services = layout.slice(from + 1, endOf(layout, from))
  const rest = [
    ...layout.slice(0, from),
    ...layout.slice(from + 1 + services.length),
  ]
  rest.splice(endOfUngrouped(rest), 0, ...services)
  return rest
}
