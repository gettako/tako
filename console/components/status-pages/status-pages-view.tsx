"use client"

import * as React from "react"
import Link from "next/link"
import {
  BrowserIcon,
  EnvelopeSimpleIcon,
  PlusIcon,
  UploadSimpleIcon,
  XIcon,
} from "@phosphor-icons/react"

import { PageHeader } from "@/components/layout/page-header"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { EmptyState } from "@/components/ui/empty-state"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useDeleteStatusPage,
  useSaveMailServer,
  useSaveStatusPage,
  useStatusPages,
  useTakoPro,
  useTestMailServer,
} from "@/hooks/use-tako-pro"
import { confirmAction } from "@/lib/confirm"
import { isAdminRole } from "@/lib/roles"
import {
  statusPageLogoUrl,
  type StatusPage,
  type StatusPageGroup,
  type StatusPages as Pages,
} from "@/services/tako-pro.service"
import { NODE_ROLE } from "@/types/platform"

const BUTTON = "max-sm:min-h-11"
const MAX_LOGO_BYTES = 256 * 1024

const count = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`

/** The public pages of Tako Pro. The menu leads here only for an admin with a license. */
export function StatusPagesView() {
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const pro = useTakoPro()
  const status = pro.data?.installed ? pro.data.status : undefined
  const query = useStatusPages(isAdmin && Boolean(status?.licenseId))
  const remove = useDeleteStatusPage()
  const [editing, setEditing] = React.useState<StatusPage | "new" | null>(null)
  const [isMailOpen, setMailOpen] = React.useState(false)
  const { data } = query
  const canEdit = Boolean(status?.pro && data)

  if (pro.data && !(isAdmin && status?.licenseId)) {
    return (
      <div className="space-y-6">
        <PageHeader title="Status pages" />
        <EmptyState
          icon={BrowserIcon}
          title="No access to status pages"
          description="They need a Tako Pro license, and only an admin can open them."
        />
      </div>
    )
  }

  const handleDelete = async (page: StatusPage) => {
    const confirmed = await confirmAction({
      title: `Delete the status page of ${page.name}?`,
      description: page.subscribers
        ? `${count(page.subscribers, "subscriber")} will be deleted too. This cannot be undone.`
        : "This cannot be undone.",
      label: "Delete Page",
      destructive: true,
    })
    if (confirmed) remove.mutate(page.id)
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Status pages"
        description="Show your clients whether their site is up, on your own domain."
        primary={{
          label: "Add Page",
          icon: PlusIcon,
          disabled: !canEdit,
          onClick: () => setEditing("new"),
        }}
        secondary={[
          {
            label: "Mail Server",
            icon: EnvelopeSimpleIcon,
            disabled: !canEdit,
            onClick: () => setMailOpen(true),
          },
        ]}
      />

      {status && !status.pro && (
        <p className="border border-border bg-card p-4 text-sm text-foreground">
          The pages are offline, because Tako Pro has ended. They come back with
          a new license in the{" "}
          <Link
            href="/settings#tako-pro"
            className="underline underline-offset-4"
          >
            settings
          </Link>
          .
        </p>
      )}
      {data?.mailError && (
        <p
          role="alert"
          className="border border-destructive/30 bg-destructive/10 p-3 text-xs wrap-anywhere text-destructive"
        >
          {data.mailError}
        </p>
      )}
      {remove.error && (
        <p role="alert" className="text-xs wrap-anywhere text-destructive">
          {remove.error.message}
        </p>
      )}

      {!data ? (
        pro.error || query.error ? (
          <LoadError what="the status pages" query={pro.error ? pro : query} />
        ) : (
          <div className="flex h-64 items-center justify-center border border-border bg-card text-xs text-muted-foreground">
            Loading status pages...
          </div>
        )
      ) : data.pages.length === 0 ? (
        <EmptyState
          icon={BrowserIcon}
          title="No status pages yet"
          description="Add one for each client who should not see the services of the others."
        />
      ) : (
        <div className="divide-y divide-border border border-border bg-card">
          {data.pages.map((page) => (
            <div
              key={page.id}
              className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 p-5"
            >
              <div className="min-w-0 flex-1 basis-52 space-y-1">
                <h2 className="text-sm font-medium wrap-anywhere text-foreground">
                  {page.name}
                </h2>
                <p className="text-xs wrap-anywhere text-muted-foreground">
                  <a
                    href={`https://${page.domain}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-foreground underline underline-offset-4"
                  >
                    {page.domain}
                  </a>
                  , {count(page.services.length, "service")},{" "}
                  {count(page.subscribers, "subscriber")}
                </p>
              </div>
              <div className="flex gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className={BUTTON}
                  disabled={!canEdit}
                  aria-label={`Edit ${page.name}`}
                  onClick={() => setEditing(page)}
                >
                  Edit
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className={`${BUTTON} text-destructive hover:text-destructive`}
                  disabled={remove.isPending}
                  aria-label={`Delete ${page.name}`}
                  onClick={() => void handleDelete(page)}
                >
                  Delete
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}
      {data && data.pages.length > 0 && !data.mail && (
        <p className="text-xs text-muted-foreground">
          Visitors can subscribe to emails once a mail server is set.
        </p>
      )}

      {editing && (
        <PageDialog
          page={editing === "new" ? undefined : editing}
          onClose={() => setEditing(null)}
        />
      )}
      {isMailOpen && data && (
        <MailDialog mail={data.mail} onClose={() => setMailOpen(false)} />
      )}
    </div>
  )
}

const readBase64 = (file: File) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(",")[1] ?? "")
    reader.onerror = () => reject(new Error("The logo could not be read"))
    reader.readAsDataURL(file)
  })

function PageDialog({
  page,
  onClose,
}: {
  page?: StatusPage
  onClose: () => void
}) {
  const { services, projects, nodes } = usePlatformData()
  const save = useSaveStatusPage()
  const [name, setName] = React.useState(page?.name ?? "")
  const [domain, setDomain] = React.useState(page?.domain ?? "")
  const [chosen, setChosen] = React.useState(page?.services ?? [])
  const [groups, setGroups] = React.useState(page?.groups ?? [])
  // Undefined keeps the stored logo, and empty removes it.
  const [logo, setLogo] = React.useState<string>()
  const [logoError, setLogoError] = React.useState("")
  const fileRef = React.useRef<HTMLInputElement>(null)
  const id = React.useId()
  const master = nodes.find((node) => node.role === NODE_ROLE.MASTER)
  const ip = master?.publicIp || master?.ipAddress
  const choices = services
    .filter((service) => !service.databaseType)
    .sort((a, b) => a.name.localeCompare(b.name))
  const known = chosen.filter((it) => choices.some(({ id }) => id === it))
  /** A service is in one group at most, and -1 takes it out of all. */
  const moveTo = (index: number, service: string) =>
    setGroups((now) =>
      now.map((group, i) => {
        const others = group.services.filter((it) => it !== service)
        return {
          ...group,
          services: i === index ? [...others, service] : others,
        }
      })
    )
  const logoSrc = logo
    ? `data:;base64,${logo}`
    : logo === undefined && page?.hasLogo
      ? statusPageLogoUrl(page.id)
      : ""

  const upload = async (file?: File) => {
    if (fileRef.current) fileRef.current.value = ""
    if (!file) return
    if (file.size > MAX_LOGO_BYTES) {
      setLogoError("The logo must be at most 256 KB")
      return
    }
    try {
      setLogo(await readBase64(file))
      setLogoError("")
    } catch (error) {
      setLogoError((error as Error).message)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate(
              {
                id: page?.id ?? "",
                name: name.trim(),
                domain: domain.trim().toLowerCase(),
                services: known,
                groups: groups.map((group) => ({
                  name: group.name.trim(),
                  services: known.filter((it) => group.services.includes(it)),
                })),
                ...(logo !== undefined && { logo }),
              },
              { onSuccess: onClose }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <BrowserIcon className="size-4 shrink-0" />
              {page ? "Edit the status page" : "Add a status page"}
            </DialogTitle>
            <DialogDescription>
              Everybody can open it. It shows the names of the services you
              choose, whether they are up, and their last 90 days.
            </DialogDescription>
          </DialogHeader>

          <Field>
            <FieldLabel htmlFor={`${id}-name`} className="text-xs">
              Your name
            </FieldLabel>
            <Input
              id={`${id}-name`}
              value={name}
              maxLength={80}
              required
              onChange={(e) => setName(e.target.value)}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor={`${id}-domain`} className="text-xs">
              Domain
            </FieldLabel>
            <Input
              id={`${id}-domain`}
              value={domain}
              placeholder="status.example.com"
              autoCapitalize="none"
              spellCheck={false}
              required
              aria-describedby={ip ? `${id}-dns` : undefined}
              onChange={(e) => setDomain(e.target.value)}
            />
            {ip && (
              <p id={`${id}-dns`} className="text-xs text-muted-foreground">
                Point an A record for it to {ip}
              </p>
            )}
          </Field>

          <div className="space-y-2">
            <h3 className="text-xs font-medium text-foreground">Logo</h3>
            <div className="flex flex-wrap items-center gap-2">
              {logoSrc && (
                // eslint-disable-next-line @next/next/no-img-element
                <img
                  src={logoSrc}
                  alt="The chosen logo"
                  className="mr-2 h-8 max-w-32 object-contain"
                />
              )}
              <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp"
                className="hidden"
                aria-label="Choose a logo"
                onChange={(e) => void upload(e.target.files?.[0])}
              />
              <Button
                type="button"
                size="sm"
                variant="outline"
                className={BUTTON}
                onClick={() => fileRef.current?.click()}
              >
                <UploadSimpleIcon />
                Upload Logo
              </Button>
              {logoSrc && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className={BUTTON}
                  onClick={() => setLogo("")}
                >
                  Remove Logo
                </Button>
              )}
            </div>
            {logoError && (
              <p role="alert" className="text-xs text-destructive">
                {logoError}
              </p>
            )}
          </div>

          <fieldset>
            <legend className="mb-2 text-xs font-medium text-foreground">
              Services
            </legend>
            {choices.length === 0 ? (
              <p className="text-sm text-foreground">
                There is no service to show yet.
              </p>
            ) : (
              <div className="max-h-48 divide-y divide-border overflow-y-auto border border-border">
                {choices.map((service) => (
                  <label
                    key={service.id}
                    className="flex min-h-10 cursor-pointer items-center gap-3 px-3 py-2 text-sm text-foreground max-sm:min-h-11"
                  >
                    <Checkbox
                      checked={chosen.includes(service.id)}
                      onChange={(e) => {
                        setChosen((now) =>
                          e.target.checked
                            ? [...now, service.id]
                            : now.filter((it) => it !== service.id)
                        )
                        if (!e.target.checked) moveTo(-1, service.id)
                      }}
                    />
                    <span className="min-w-0 flex-1 wrap-anywhere">
                      {service.name}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {
                        projects.find(({ id }) => id === service.projectId)
                          ?.name
                      }
                    </span>
                  </label>
                ))}
              </div>
            )}
          </fieldset>

          <GroupFields
            groups={groups}
            services={choices.filter(({ id }) => known.includes(id))}
            onChange={setGroups}
            onMove={moveTo}
          />

          {save.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {save.error.message}
            </p>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              className={BUTTON}
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              className={BUTTON}
              disabled={
                !name.trim() ||
                !domain.trim() ||
                known.length === 0 ||
                save.isPending
              }
            >
              {save.isPending ? "Saving..." : page ? "Save Page" : "Add Page"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** The groups of a page, and which of its services stands in which. */
function GroupFields({
  groups,
  services,
  onChange,
  onMove,
}: {
  groups: StatusPageGroup[]
  services: { id: string; name: string }[]
  onChange: (groups: StatusPageGroup[]) => void
  onMove: (index: number, service: string) => void
}) {
  const options = [
    { value: "-1", label: "No group" },
    ...groups.map(({ name }, i) => ({
      value: String(i),
      label: name.trim() || `Group ${i + 1}`,
    })),
  ]
  return (
    <fieldset className="min-w-0 space-y-2">
      <legend className="mb-2 text-xs font-medium text-foreground">
        Groups
      </legend>
      {groups.map((group, i) => (
        <div key={i} className="flex gap-2">
          <Input
            value={group.name}
            maxLength={80}
            required
            aria-label={`Name of group ${i + 1}`}
            placeholder="Websites"
            onChange={(e) =>
              onChange(
                groups.map((it, at) =>
                  at === i ? { ...it, name: e.target.value } : it
                )
              )
            }
          />
          <Button
            type="button"
            size="icon"
            variant="outline"
            title="Remove"
            aria-label={`Remove group ${i + 1}`}
            onClick={() => onChange(groups.filter((_, at) => at !== i))}
          >
            <XIcon />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        size="sm"
        variant="outline"
        className={BUTTON}
        disabled={services.length === 0}
        onClick={() => onChange([...groups, { name: "", services: [] }])}
      >
        <PlusIcon />
        Add Group
      </Button>
      {groups.length > 0 && (
        <ul className="space-y-2 pt-2">
          {services.map((service) => (
            <li
              key={service.id}
              className="grid grid-cols-2 items-center gap-3 text-sm text-foreground"
            >
              <span className="min-w-0 wrap-anywhere">{service.name}</span>
              <SearchableSelect
                size="sm"
                quiet={false}
                aria-label={`Group of ${service.name}`}
                options={options}
                value={String(
                  groups.findIndex((it) => it.services.includes(service.id))
                )}
                onChange={(value) => onMove(Number(value), service.id)}
              />
            </li>
          ))}
        </ul>
      )}
    </fieldset>
  )
}

function MailDialog({
  mail,
  onClose,
}: {
  mail: Pages["mail"]
  onClose: () => void
}) {
  const { currentUser } = usePlatformData()
  const save = useSaveMailServer()
  const test = useTestMailServer()
  const [host, setHost] = React.useState(mail?.host ?? "")
  const [port, setPort] = React.useState(String(mail?.port ?? 587))
  const [user, setUser] = React.useState(mail?.user ?? "")
  const [password, setPassword] = React.useState("")
  const [from, setFrom] = React.useState(mail?.from ?? "")
  const id = React.useId()
  const error = save.error ?? test.error

  const handleTurnOff = async () => {
    const confirmed = await confirmAction({
      title: "Turn email off?",
      description:
        "Subscribers stay on the list and get no email until you set a mail server again.",
      label: "Turn Off",
      destructive: true,
    })
    if (!confirmed) return
    save.mutate(
      { host: "", port: 0, user: "", password: "", from: "" },
      { onSuccess: onClose }
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault()
            test.reset()
            save.mutate(
              {
                host: host.trim(),
                port: Number(port),
                user: user.trim(),
                password,
                from: from.trim(),
              },
              {
                // A server that was never tried is worth little.
                onSuccess: () => test.mutate(currentUser.email),
              }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <EnvelopeSimpleIcon className="size-4 shrink-0" />
              Mail server
            </DialogTitle>
            <DialogDescription>
              Saving sends a test to {currentUser.email}.
            </DialogDescription>
          </DialogHeader>

          <div className="grid grid-cols-[1fr_6rem] gap-3">
            <Field>
              <FieldLabel htmlFor={`${id}-host`} className="text-xs">
                Server
              </FieldLabel>
              <Input
                id={`${id}-host`}
                value={host}
                placeholder="smtp.example.com"
                autoCapitalize="none"
                spellCheck={false}
                required
                onChange={(e) => setHost(e.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor={`${id}-port`} className="text-xs">
                Port
              </FieldLabel>
              <Input
                id={`${id}-port`}
                type="number"
                min={1}
                max={65535}
                value={port}
                required
                onChange={(e) => setPort(e.target.value)}
              />
            </Field>
          </div>
          <Field>
            <FieldLabel htmlFor={`${id}-user`} className="text-xs">
              User
            </FieldLabel>
            <Input
              id={`${id}-user`}
              value={user}
              autoCapitalize="none"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setUser(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-password`} className="text-xs">
              Password
            </FieldLabel>
            <Input
              id={`${id}-password`}
              type="password"
              value={password}
              autoComplete="new-password"
              placeholder={mail?.hasPassword ? "Unchanged" : undefined}
              onChange={(e) => setPassword(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-from`} className="text-xs">
              Sender
            </FieldLabel>
            <Input
              id={`${id}-from`}
              type="email"
              value={from}
              placeholder="status@example.com"
              required
              onChange={(e) => setFrom(e.target.value)}
            />
          </Field>

          {error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {error.message}
              {test.error && " The settings are saved."}
            </p>
          )}
          {test.isSuccess && (
            <output className="text-sm text-foreground">
              Saved. The test is on its way to {currentUser.email}.
            </output>
          )}
          <DialogFooter>
            {mail && (
              <Button
                type="button"
                variant="outline"
                className={`${BUTTON} text-destructive hover:text-destructive sm:mr-auto`}
                onClick={() => void handleTurnOff()}
              >
                Turn Off
              </Button>
            )}
            <Button
              type="button"
              variant="outline"
              className={BUTTON}
              onClick={onClose}
            >
              Close
            </Button>
            <Button
              type="submit"
              className={BUTTON}
              disabled={save.isPending || test.isPending}
            >
              {save.isPending || test.isPending ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
