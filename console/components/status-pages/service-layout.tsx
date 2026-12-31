"use client"

import * as React from "react"
import { Popover } from "@base-ui/react/popover"
import {
  FolderPlusIcon,
  MagnifyingGlassIcon,
  PencilSimpleIcon,
  PlusIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { RowActions } from "@/components/ui/actions-menu"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  SortableGroup,
  SortableHandle,
  SortableItem,
} from "@/components/ui/sortable"
import {
  addService,
  carriedBy,
  groupOf,
  groupPlace,
  inOrder,
  removeItem,
  type LayoutItem,
} from "@/lib/status-page-layout"
import { cn } from "@/lib/utils"
import type { StatusPageLabel } from "@/services/tako-pro.service"

interface Choice {
  id: string
  name: string
  project: string
}

/** The services and groups of a status page, to sort by pointer and by keyboard. */
export function ServiceLayout({
  choices,
  layout,
  onLayout,
  labels,
  onLabel,
  labelOf,
}: {
  choices: Choice[]
  layout: LayoutItem[]
  onLayout: (layout: LayoutItem[]) => void
  /** Missing when this Tako Pro cannot store them. */
  labels?: Record<string, StatusPageLabel>
  onLabel: (service: string, label: StatusPageLabel) => void
  labelOf: (service: string) => StatusPageLabel
}) {
  const [editing, setEditing] = React.useState("")
  const listRef = React.useRef<HTMLDivElement>(null)
  const groups = layout.filter((it) => it.kind === "group")
  const titleOf = (item: LayoutItem) =>
    item.kind === "group"
      ? item.name.trim() || "New group"
      : labelOf(item.id).name

  React.useEffect(() => {
    if (editing) listRef.current?.querySelector("input")?.focus()
  }, [editing])

  const positionOf = (items: LayoutItem[], item: LayoutItem) => {
    const own = groupOf(items, item.id)
    const peers = items.filter(
      (it) =>
        it.kind === item.kind &&
        (it.kind === "group" || groupOf(items, it.id) === own)
    )
    const group = groups.find(({ id }) => id === own)
    const position = `Position ${peers.indexOf(item) + 1} of ${peers.length}`
    return item.kind === "service" && group
      ? `${position} in ${titleOf(group)}`
      : position
  }

  const addGroup = () => {
    const id = crypto.getRandomValues(new Uint32Array(1))[0].toString(36)
    onLayout([...layout, { kind: "group", id, name: "", folded: false }])
    setEditing(id)
  }

  return (
    <section
      aria-label="Services"
      className="min-w-0 border border-border bg-card"
    >
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-5 py-3">
        <h2 className="flex-1 text-sm font-medium text-foreground">Services</h2>
        <Button type="button" size="sm" variant="outline" onClick={addGroup}>
          <FolderPlusIcon />
          Add Group
        </Button>
        <ServicePicker choices={choices} layout={layout} onLayout={onLayout} />
      </div>
      {layout.length === 0 && (
        <p className="px-5 py-10 text-center text-sm text-muted-foreground">
          {choices.length === 0
            ? "There is no service to show yet"
            : "No services yet"}
        </p>
      )}
      <div ref={listRef}>
        <SortableGroup
          ids={layout.map((it) => it.id)}
          className="py-2"
          carry={(ids, id) => carriedBy(inOrder(layout, ids), id)}
          snap={(others, id, to) =>
            groups.some((group) => group.id === id)
              ? groupPlace(inOrder(layout, others), to)
              : to
          }
          onChange={(ids) => onLayout(inOrder(layout, ids))}
        >
          {(itemId, i, ids) => {
            const items = inOrder(layout, ids)
            const item = items[i]
            const isGroup = item.kind === "group"
            const title = titleOf(item)
            const service = choices.find(({ id }) => id === item.id)
            const canEdit = isGroup || labels !== undefined
            return (
              <SortableItem
                key={itemId}
                id={itemId}
                className={cn(
                  "px-3 py-1.5",
                  isGroup && i > 0 && "mt-2 border-t border-border pt-3.5",
                  !isGroup && groupOf(items, itemId) !== null && "pl-8"
                )}
              >
                <div className="flex items-center gap-2">
                  <SortableHandle
                    name={title}
                    position={positionOf(items, item)}
                  />
                  <div className="min-w-0 flex-1 text-sm wrap-anywhere text-foreground">
                    <span className="font-medium">{title}</span>
                    {service && service.name !== title && (
                      <span className="block text-xs text-muted-foreground">
                        {service.name}
                      </span>
                    )}
                    {isGroup && item.folded && (
                      <span className="block text-xs text-muted-foreground">
                        Folded
                      </span>
                    )}
                  </div>
                  <div className="flex shrink-0 sm:gap-1.5">
                    <RowActions
                      name={title}
                      actions={[
                        ...(canEdit
                          ? [
                              {
                                label: "Edit",
                                icon: PencilSimpleIcon,
                                onClick: () =>
                                  setEditing(editing === itemId ? "" : itemId),
                              },
                            ]
                          : []),
                        {
                          label: isGroup ? "Delete" : "Remove",
                          icon: TrashIcon,
                          destructive: true,
                          onClick: () => onLayout(removeItem(layout, itemId)),
                        },
                      ]}
                    />
                  </div>
                </div>
                {canEdit && editing === item.id && (
                  <div className="space-y-3 pt-2 pb-3 sm:pr-3 sm:pl-10">
                    {isGroup ? (
                      <GroupFields
                        group={item}
                        canFold={labels !== undefined}
                        onChange={(group) =>
                          onLayout(
                            layout.map((it) => (it.id === item.id ? group : it))
                          )
                        }
                      />
                    ) : (
                      <LabelFields
                        placeholder={service?.name ?? ""}
                        label={labels?.[item.id] ?? { name: "", about: "" }}
                        onChange={(label) => onLabel(item.id, label)}
                      />
                    )}
                  </div>
                )}
              </SortableItem>
            )
          }}
        </SortableGroup>
      </div>
    </section>
  )
}

function LabelFields({
  placeholder,
  label,
  onChange,
}: {
  placeholder: string
  label: StatusPageLabel
  onChange: (label: StatusPageLabel) => void
}) {
  const id = React.useId()
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${id}-name`} className="text-xs">
          Label
        </FieldLabel>
        <Input
          id={`${id}-name`}
          value={label.name}
          maxLength={80}
          placeholder={placeholder}
          onChange={(e) => onChange({ ...label, name: e.target.value })}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor={`${id}-about`} className="text-xs">
          Description
        </FieldLabel>
        <Input
          id={`${id}-about`}
          value={label.about}
          maxLength={160}
          onChange={(e) => onChange({ ...label, about: e.target.value })}
        />
      </Field>
    </>
  )
}

type Group = Extract<LayoutItem, { kind: "group" }>

function GroupFields({
  group,
  canFold,
  onChange,
}: {
  group: Group
  canFold: boolean
  onChange: (group: Group) => void
}) {
  const id = React.useId()
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${id}-name`} className="text-xs">
          Name of the group
        </FieldLabel>
        <Input
          id={`${id}-name`}
          value={group.name}
          maxLength={80}
          onChange={(e) => onChange({ ...group, name: e.target.value })}
        />
      </Field>
      {canFold && (
        <label className="flex min-h-9 cursor-pointer items-center gap-3 text-sm text-foreground">
          <Checkbox
            checked={group.folded}
            onChange={(e) => onChange({ ...group, folded: e.target.checked })}
          />
          Folded until a visitor opens it
        </label>
      )}
    </>
  )
}

function ServicePicker({
  choices,
  layout,
  onLayout,
}: {
  choices: Choice[]
  layout: LayoutItem[]
  onLayout: (layout: LayoutItem[]) => void
}) {
  const [search, setSearch] = React.useState("")
  const wanted = search.trim().toLowerCase()
  const found = choices.filter(({ name, project }) =>
    `${name} ${project}`.toLowerCase().includes(wanted)
  )
  return (
    <Popover.Root onOpenChange={(open) => !open && setSearch("")}>
      <Popover.Trigger
        render={
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={choices.length === 0}
          />
        }
      >
        <PlusIcon />
        Add Services
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner
          align="end"
          sideOffset={4}
          collisionPadding={12}
          className="z-50"
        >
          <Popover.Popup
            aria-label="Add services"
            className="w-80 max-w-[calc(100vw-1.5rem)] rounded-xl border border-border bg-popover p-2 text-popover-foreground shadow-lg outline-none"
          >
            <div className="relative">
              <MagnifyingGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                size="sm"
                type="search"
                placeholder="Search..."
                aria-label="Search services"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="border-border pl-8"
              />
            </div>
            <div className="mt-1 max-h-64 overflow-y-auto">
              {found.map(({ id, name, project }) => (
                <label
                  key={id}
                  className="flex min-h-10 cursor-pointer items-center gap-3 px-2 py-1.5 text-sm max-sm:min-h-11"
                >
                  <Checkbox
                    checked={layout.some((it) => it.id === id)}
                    onChange={(e) =>
                      onLayout(
                        e.target.checked
                          ? addService(layout, id)
                          : removeItem(layout, id)
                      )
                    }
                  />
                  <span className="min-w-0 flex-1 wrap-anywhere">{name}</span>
                  <span className="text-xs text-muted-foreground">
                    {project}
                  </span>
                </label>
              ))}
              {found.length === 0 && (
                <p className="px-2 py-3 text-xs text-muted-foreground">
                  No service matches
                </p>
              )}
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}
