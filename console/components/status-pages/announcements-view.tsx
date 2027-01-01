"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import {
  BrowserIcon,
  ChatTextIcon,
  CheckIcon,
  MegaphoneIcon,
  PlusIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { PageHeader } from "@/components/layout/page-header"
import { StatusPagePreview } from "@/components/status-pages/status-page-preview"
import { RowActions } from "@/components/ui/actions-menu"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { EmptyState } from "@/components/ui/empty-state"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { Segmented } from "@/components/ui/segmented"
import { Textarea } from "@/components/ui/textarea"
import { usePlatformData } from "@/context/platform-data-context"
import { useMailServer } from "@/hooks/use-mail-server"
import {
  useDeleteAnnouncement,
  useHasStatusPages,
  useMainBrand,
  usePostAnnouncement,
  useStatusPages,
  useUpdateAnnouncement,
} from "@/hooks/use-tako-pro"
import {
  ANNOUNCEMENT_STATUS,
  describeMaintenance,
  describeMoment,
  isOver,
  readUtc,
} from "@/lib/announcements"
import { confirmAction } from "@/lib/confirm"
import { toLayout } from "@/lib/status-page-layout"
import { pageLogo, pageName } from "@/lib/tako-pro"
import {
  type Announcement,
  type AnnouncementStatus,
  type StatusPage,
} from "@/services/tako-pro.service"

const MAX_TEXT = 2000
const STATUSES = (Object.keys(ANNOUNCEMENT_STATUS) as AnnouncementStatus[]).map(
  (id) => ({ id, label: ANNOUNCEMENT_STATUS[id] })
)

/** What the operator tells the visitors of a status page. */
export function AnnouncementsView({ pageId }: { pageId: string }) {
  const router = useRouter()
  const query = useStatusPages(useHasStatusPages())
  const page = query.data?.pages.find(({ id }) => id === pageId)

  if (page?.announcements) {
    return <Announcements page={page} announcements={page.announcements} />
  }
  return (
    <div className="space-y-6">
      <PageHeader title="Announcements" />
      {query.error ? (
        <LoadError what="the announcements" query={query} />
      ) : query.data ? (
        <EmptyState
          icon={BrowserIcon}
          title={page ? "No announcements here" : "Status page not found"}
          description={
            page ? "They need a newer Tako Pro." : "It may have been deleted."
          }
          actionLabel={page ? "Open Settings" : "Back to Status Pages"}
          onAction={() =>
            router.push(page ? "/settings#tako-pro" : "/status-pages")
          }
        />
      ) : (
        <div className="flex h-64 items-center justify-center border border-border bg-card text-xs text-muted-foreground">
          Loading the announcements...
        </div>
      )}
    </div>
  )
}

/** In seconds. Maintenance starts and ends while the page is open. */
function useNow() {
  const [now, setNow] = React.useState(() => Date.now() / 1000)
  React.useEffect(() => {
    const timer = setInterval(() => setNow(Date.now() / 1000), 15_000)
    return () => clearInterval(timer)
  }, [])
  return now
}

function Announcements({
  page,
  announcements,
}: {
  page: StatusPage
  announcements: Announcement[]
}) {
  const { services } = usePlatformData()
  const mail = useMailServer(true).data
  const main = useMainBrand()
  const now = useNow()
  const [draft, setDraft] = React.useState<Announcement>()
  const labelOf = (id: string) => ({
    name:
      page.labels?.[id]?.name ||
      (services.find((service) => service.id === id)?.name ?? ""),
    about: page.labels?.[id]?.about ?? "",
  })
  // A service that was deleted leaves the page by itself.
  const layout = toLayout(page).filter(
    (it) => it.kind === "group" || labelOf(it.id).name
  )
  const choices = layout
    .filter((it) => it.kind === "service")
    .map(({ id }) => ({ id, name: labelOf(id).name }))
  const namesOf = (it: Announcement) =>
    choices
      .filter(({ id }) => it.services.includes(id))
      .map(({ name }) => name)
      .join(", ")
  const open = announcements.filter((it) => !isOver(it, now))
  const past = announcements.filter((it) => isOver(it, now))
  // Nobody would get it without a mail server.
  const subscribers = mail?.host ? page.subscribers : 0
  const shown = draft ? [draft, ...open] : open

  return (
    <div className="space-y-6">
      <PageHeader
        title={`Announcements of ${pageName(page, main)}`}
        primary={
          draft
            ? undefined
            : {
                label: "New Announcement",
                icon: PlusIcon,
                onClick: () => setDraft(newDraft(now)),
              }
        }
      />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <div className="min-w-0 space-y-6">
          {draft && (
            <NewAnnouncement
              pageId={page.id}
              choices={choices}
              subscribers={subscribers}
              draft={draft}
              onDraft={setDraft}
            />
          )}
          {announcements.length === 0 && !draft && (
            <EmptyState
              icon={MegaphoneIcon}
              title="No announcements yet"
              description="Tell your visitors about a problem or planned maintenance."
            />
          )}
          {[
            { title: "Now and planned", items: open },
            { title: "Past", items: past },
          ].map(
            ({ title, items }) =>
              items.length > 0 && (
                <section
                  key={title}
                  aria-label={title}
                  className="border border-border bg-card"
                >
                  <h2 className="border-b border-border px-5 py-3.5 text-sm font-medium text-foreground">
                    {title}
                  </h2>
                  <ul className="divide-y divide-border">
                    {items.map((it) => (
                      <AnnouncementItem
                        key={it.id}
                        announcement={it}
                        affected={namesOf(it)}
                        subscribers={subscribers}
                        now={now}
                      />
                    ))}
                  </ul>
                </section>
              )
          )}
        </div>
        <StatusPagePreview
          name={page.name}
          logo={pageLogo(page)}
          main={main}
          layout={layout}
          labelOf={labelOf}
        >
          {shown.map((it) => (
            <div key={it.id} className="border border-border p-4">
              <AnnouncementText
                announcement={it}
                affected={namesOf(it)}
                now={now}
              />
            </div>
          ))}
        </StatusPagePreview>
      </div>
    </div>
  )
}

const newDraft = (now: number): Announcement => ({
  id: "draft",
  title: "",
  services: [],
  updates: [{ status: "investigating", text: "", at: now }],
})

function AnnouncementText({
  announcement: { title, maintenance, updates },
  affected,
  now,
}: {
  announcement: Announcement
  affected: string
  now: number
}) {
  // The fields of a new one can still be empty.
  const when =
    maintenance && maintenance.starts < maintenance.ends
      ? describeMaintenance(maintenance, now)
      : ""
  return (
    <div className="space-y-3 text-sm wrap-anywhere text-foreground">
      <div className="space-y-0.5">
        <h3 className="font-medium">{title.trim() || "New announcement"}</h3>
        {[when, affected].map(
          (line) =>
            line && (
              <p key={line} className="text-xs text-muted-foreground">
                {line}
              </p>
            )
        )}
      </div>
      {updates.map(
        ({ status, text, at }) =>
          text && (
            <div key={`${at}-${text}`} className="space-y-0.5">
              <p className="whitespace-pre-line">
                {status && (
                  <span className="font-medium">
                    {ANNOUNCEMENT_STATUS[status]}:{" "}
                  </span>
                )}
                {text}
              </p>
              <p className="text-xs text-muted-foreground">
                {describeMoment(at)}
              </p>
            </div>
          )
      )}
    </div>
  )
}

function MailField({
  subscribers,
  checked,
  onChange,
}: {
  subscribers: number
  checked: boolean
  onChange: (checked: boolean) => void
}) {
  if (subscribers === 0) return null
  return (
    <label className="flex min-h-9 cursor-pointer items-center gap-3 text-sm text-foreground">
      <Checkbox
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
      />
      {subscribers === 1
        ? "Email the subscriber"
        : `Email the ${subscribers} subscribers`}
    </label>
  )
}

function Problem({ children }: { children?: string }) {
  if (!children) return null
  return (
    <p role="alert" className="text-xs wrap-anywhere text-destructive">
      {children}
    </p>
  )
}

function NewAnnouncement({
  pageId,
  choices,
  subscribers,
  draft,
  onDraft,
}: {
  pageId: string
  choices: { id: string; name: string }[]
  subscribers: number
  draft: Announcement
  onDraft: (draft?: Announcement) => void
}) {
  const id = React.useId()
  const post = usePostAnnouncement()
  const [starts, setStarts] = React.useState("")
  const [ends, setEnds] = React.useState("")
  const [mail, setMail] = React.useState(false)
  const [problem, setProblem] = React.useState("")
  const titleRef = React.useRef<HTMLInputElement>(null)
  const { title, services, maintenance } = draft
  const text = draft.updates[0].text

  React.useEffect(() => titleRef.current?.focus(), [])

  const setWindow = (from: string, to: string) => {
    setStarts(from)
    setEnds(to)
    onDraft({
      ...draft,
      maintenance: { starts: readUtc(from), ends: readUtc(to) },
    })
  }

  const setKind = (kind: "problem" | "maintenance") =>
    onDraft({
      ...draft,
      maintenance:
        kind === "problem"
          ? undefined
          : { starts: readUtc(starts), ends: readUtc(ends) },
      updates: [
        {
          ...draft.updates[0],
          status: kind === "problem" ? "investigating" : undefined,
        },
      ],
    })

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault()
    const why = !title.trim()
      ? "The announcement needs a title."
      : maintenance && !(maintenance.starts < maintenance.ends)
        ? "Maintenance needs a start, and an end after it."
        : maintenance && maintenance.ends <= Date.now() / 1000
          ? "The maintenance is already over."
          : !text.trim()
            ? "The announcement needs a message."
            : ""
    setProblem(why)
    if (why) return
    post.mutate(
      {
        page: pageId,
        title: title.trim(),
        services,
        ...(maintenance && { maintenance }),
        text: text.trim(),
        mail: mail && subscribers > 0,
      },
      { onSuccess: () => onDraft(undefined) }
    )
  }

  return (
    <form
      noValidate
      aria-label="New announcement"
      onSubmit={handleSubmit}
      className="space-y-5 border border-border bg-card p-5"
    >
      <Segmented
        label="Type"
        className="sm:w-fit"
        options={[
          { id: "problem", label: "Problem" },
          { id: "maintenance", label: "Planned maintenance" },
        ]}
        value={maintenance ? "maintenance" : "problem"}
        onChange={setKind}
      />
      <Field>
        <FieldLabel htmlFor={`${id}-title`} className="text-xs">
          Title
        </FieldLabel>
        <Input
          ref={titleRef}
          id={`${id}-title`}
          value={title}
          maxLength={80}
          onChange={(e) => onDraft({ ...draft, title: e.target.value })}
        />
      </Field>
      {maintenance && (
        <div className="grid gap-5 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor={`${id}-starts`} className="text-xs">
              Starts (UTC)
            </FieldLabel>
            <Input
              id={`${id}-starts`}
              type="datetime-local"
              value={starts}
              onChange={(e) => setWindow(e.target.value, ends)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-ends`} className="text-xs">
              Ends (UTC)
            </FieldLabel>
            <Input
              id={`${id}-ends`}
              type="datetime-local"
              value={ends}
              min={starts || undefined}
              onChange={(e) => setWindow(starts, e.target.value)}
            />
          </Field>
        </div>
      )}
      <Field>
        <FieldLabel htmlFor={`${id}-text`} className="text-xs">
          Message
        </FieldLabel>
        <Textarea
          id={`${id}-text`}
          value={text}
          maxLength={MAX_TEXT}
          onChange={(e) =>
            onDraft({
              ...draft,
              updates: [{ ...draft.updates[0], text: e.target.value }],
            })
          }
        />
      </Field>
      <fieldset>
        <legend className="text-xs font-medium text-foreground">
          Affected services
        </legend>
        <div className="mt-2 flex flex-wrap gap-x-6">
          {choices.map((choice) => (
            <label
              key={choice.id}
              className="flex min-h-9 min-w-0 cursor-pointer items-center gap-3 text-sm wrap-anywhere text-foreground"
            >
              <Checkbox
                checked={services.includes(choice.id)}
                onChange={(e) =>
                  onDraft({
                    ...draft,
                    services: e.target.checked
                      ? [...services, choice.id]
                      : services.filter((it) => it !== choice.id),
                  })
                }
              />
              {choice.name}
            </label>
          ))}
        </div>
      </fieldset>
      <MailField subscribers={subscribers} checked={mail} onChange={setMail} />
      <Problem>{problem || post.error?.message}</Problem>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={post.isPending}>
          <MegaphoneIcon />
          {post.isPending ? "Posting..." : "Post Announcement"}
        </Button>
        <Button
          type="button"
          variant="outline"
          onClick={() => onDraft(undefined)}
        >
          Cancel
        </Button>
      </div>
    </form>
  )
}

function AnnouncementItem({
  announcement: it,
  affected,
  subscribers,
  now,
}: {
  announcement: Announcement
  affected: string
  subscribers: number
  now: number
}) {
  const [form, setForm] = React.useState<"update" | "end">()
  const remove = useDeleteAnnouncement()
  const canEnd = Boolean(
    it.maintenance && it.maintenance.starts <= now && !isOver(it, now)
  )

  const handleDelete = async () => {
    const confirmed = await confirmAction({
      title: `Delete ${it.title}?`,
      description: "It leaves the page with all its updates.",
      label: "Delete Announcement",
      destructive: true,
    })
    if (confirmed) remove.mutate(it.id)
  }

  return (
    <li className="space-y-4 p-5">
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0 flex-1">
          <AnnouncementText announcement={it} affected={affected} now={now} />
        </div>
        <div className="flex shrink-0 sm:gap-1.5">
          <RowActions
            name={it.title}
            actions={[
              ...(isOver(it, now)
                ? []
                : [
                    {
                      label: "Add Update",
                      icon: ChatTextIcon,
                      onClick: () => setForm("update"),
                    },
                  ]),
              ...(canEnd
                ? [
                    {
                      label: "End Maintenance",
                      icon: CheckIcon,
                      onClick: () => setForm("end"),
                    },
                  ]
                : []),
              {
                label: "Delete",
                icon: TrashIcon,
                destructive: true,
                disabled: remove.isPending,
                onClick: () => void handleDelete(),
              },
            ]}
          />
        </div>
      </div>
      <Problem>{remove.error?.message}</Problem>
      {form && !isOver(it, now) && (
        <UpdateForm
          key={form}
          announcement={it}
          isEnd={form === "end"}
          subscribers={subscribers}
          onClose={() => setForm(undefined)}
        />
      )}
    </li>
  )
}

function UpdateForm({
  announcement,
  isEnd,
  subscribers,
  onClose,
}: {
  announcement: Announcement
  isEnd: boolean
  subscribers: number
  onClose: () => void
}) {
  const id = React.useId()
  const update = useUpdateAnnouncement()
  const [status, setStatus] = React.useState(announcement.updates[0]?.status)
  const [text, setText] = React.useState("")
  const [mail, setMail] = React.useState(false)
  const [problem, setProblem] = React.useState("")
  const textRef = React.useRef<HTMLTextAreaElement>(null)

  React.useEffect(() => textRef.current?.focus(), [])

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault()
    setProblem(text.trim() ? "" : "The update needs a message.")
    if (!text.trim()) return
    update.mutate(
      {
        id: announcement.id,
        ...(status && { status }),
        text: text.trim(),
        end: isEnd,
        mail: mail && subscribers > 0,
      },
      { onSuccess: onClose }
    )
  }

  return (
    <form
      noValidate
      aria-label={`Update of ${announcement.title}`}
      onSubmit={handleSubmit}
      className="space-y-4"
    >
      {status && (
        <Segmented
          label="Status"
          className="sm:w-fit"
          options={STATUSES}
          value={status}
          onChange={setStatus}
        />
      )}
      <Field>
        <FieldLabel htmlFor={`${id}-text`} className="text-xs">
          Message
        </FieldLabel>
        <Textarea
          ref={textRef}
          id={`${id}-text`}
          value={text}
          maxLength={MAX_TEXT}
          onChange={(e) => setText(e.target.value)}
        />
      </Field>
      <MailField subscribers={subscribers} checked={mail} onChange={setMail} />
      <Problem>{problem || update.error?.message}</Problem>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="sm" disabled={update.isPending}>
          {update.isPending
            ? "Posting..."
            : isEnd
              ? "End Maintenance"
              : "Post Update"}
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={onClose}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
