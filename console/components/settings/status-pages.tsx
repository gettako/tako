"use client"

import * as React from "react"
import {
  BroadcastIcon,
  EnvelopeSimpleIcon,
  PlusIcon,
  UploadSimpleIcon,
} from "@phosphor-icons/react"

import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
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
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import { usePlatformData } from "@/context/platform-data-context"
import {
  useDeleteStatusPage,
  useSaveMailServer,
  useSaveStatusPage,
  useStatusPages,
  useTestMailServer,
} from "@/hooks/use-tako-pro"
import { confirmAction } from "@/lib/confirm"
import {
  statusPageLogoUrl,
  type StatusPage,
  type StatusPages as Pages,
} from "@/services/tako-pro.service"
import { NODE_ROLE } from "@/types/platform"

const BUTTON = "max-sm:min-h-11"
const MAX_LOGO_BYTES = 256 * 1024

const count = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`

export function StatusPages({ pro }: { pro: boolean }) {
  const query = useStatusPages()
  const remove = useDeleteStatusPage()
  const [editing, setEditing] = React.useState<StatusPage | "new" | null>(null)
  const [isMailOpen, setMailOpen] = React.useState(false)
  const { data } = query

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
    <section className="border border-border bg-card p-5 sm:p-6">
      <SettingsSectionHeader
        title="Status pages"
        action={
          <Button
            type="button"
            size="sm"
            className={BUTTON}
            disabled={!pro || !data}
            onClick={() => setEditing("new")}
          >
            <PlusIcon />
            Add Page
          </Button>
        }
      />
      {!data ? (
        <div className="pt-4">
          {query.error ? (
            <LoadError what="the status pages" query={query} />
          ) : (
            <p className="text-xs text-muted-foreground">Loading...</p>
          )}
        </div>
      ) : (
        <div className="divide-y divide-border">
          {data.pages.length === 0 && (
            <p className="py-4 text-sm text-foreground">
              Show your clients whether their site is up, on your own domain.
            </p>
          )}
          {data.pages.map((page) => (
            <div
              key={page.id}
              className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 py-4"
            >
              <div className="min-w-0 flex-1 basis-52 space-y-1">
                <h3 className="text-sm font-medium wrap-anywhere text-foreground">
                  {page.name}
                </h3>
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
                  disabled={!pro}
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
          {remove.error && (
            <p role="alert" className="py-4 text-xs text-destructive">
              {remove.error.message}
            </p>
          )}
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 pt-4">
            <div className="min-w-0 flex-1 basis-52 space-y-1 text-sm wrap-anywhere text-foreground">
              <p>
                {data.mail
                  ? `Subscribers get email from ${data.mail.from}`
                  : "Visitors can subscribe once a mail server is set"}
              </p>
              {data.mailError && (
                <p role="alert" className="text-xs text-destructive">
                  {data.mailError}
                </p>
              )}
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className={BUTTON}
              disabled={!pro}
              onClick={() => setMailOpen(true)}
            >
              Mail Server
            </Button>
          </div>
        </div>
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
    </section>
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
                ...(logo !== undefined && { logo }),
              },
              { onSuccess: onClose }
            )
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <BroadcastIcon className="size-4 shrink-0" />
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
                      onChange={(e) =>
                        setChosen((now) =>
                          e.target.checked
                            ? [...now, service.id]
                            : now.filter((it) => it !== service.id)
                        )
                      }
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
