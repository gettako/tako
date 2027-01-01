import type { ReactNode } from "react"
import { CaretDownIcon } from "@phosphor-icons/react"

import type { LayoutItem } from "@/lib/status-page-layout"
import type { Brand } from "@/lib/tako-pro"
import type { StatusPageLabel } from "@/services/tako-pro.service"

/** The names and the order as visitors get them. Only the page itself knows what is up. */
export function StatusPagePreview({
  name,
  logo,
  main,
  layout,
  labelOf,
  children,
}: {
  name: string
  logo: string
  /** Stands in for what the page has none of. */
  main: Brand
  layout: LayoutItem[]
  labelOf: (service: string) => StatusPageLabel
  /** What stands above the services. */
  children?: ReactNode
}) {
  const sections: { group?: LayoutItem; services: string[] }[] = [
    { services: [] },
  ]
  for (const item of layout) {
    if (item.kind === "group") sections.push({ group: item, services: [] })
    else sections.at(-1)?.services.push(item.id)
  }
  const shownName = name.trim() || main.name
  const shown = sections.filter(({ services }) => services.length > 0)

  return (
    <section
      aria-label="Preview"
      className="min-w-0 border border-border bg-card lg:sticky lg:top-0"
    >
      <h2 className="border-b border-border px-5 py-3.5 text-sm font-medium text-foreground">
        Preview
      </h2>
      <div className="space-y-4 p-5 text-sm wrap-anywhere text-foreground">
        {(logo || main.logo) && (
          // eslint-disable-next-line @next/next/no-img-element
          <img
            src={logo || main.logo}
            alt={logo ? shownName : main.name}
            className="h-10 max-w-48 object-contain object-left"
          />
        )}
        {shownName && !logo && !(main.logo && shownName === main.name) && (
          <p className="font-medium">{shownName}</p>
        )}
        {children}
        {shown.length === 0 && (
          <p className="text-muted-foreground">No services yet</p>
        )}
        {shown.map(({ group, services }) => {
          const rows = services.map((id) => {
            const label = labelOf(id)
            return (
              <li key={id} className="px-4 py-3">
                {label.name}
                {label.about && (
                  <p className="text-xs text-muted-foreground">{label.about}</p>
                )}
              </li>
            )
          })
          return group?.kind === "group" ? (
            <details
              // It starts again as visitors find it when the setting changes.
              key={`${group.id}-${group.folded}`}
              open={!group.folded}
              className="group border border-border"
            >
              <summary className="flex cursor-pointer list-none items-center gap-3 px-4 py-3 font-medium [&::-webkit-details-marker]:hidden">
                <span className="min-w-0 flex-1">
                  {group.name.trim() || "New group"}
                </span>
                <CaretDownIcon className="size-4 shrink-0 text-muted-foreground group-open:rotate-180" />
              </summary>
              <ul className="divide-y divide-border border-t border-border">
                {rows}
              </ul>
            </details>
          ) : (
            <ul
              key="alone"
              className="divide-y divide-border border border-border"
            >
              {rows}
            </ul>
          )
        })}
      </div>
    </section>
  )
}
