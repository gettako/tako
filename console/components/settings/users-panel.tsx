"use client"

import * as React from "react"
import {
  CheckCircleIcon,
  CheckIcon,
  CopyIcon,
  EnvelopeIcon,
  PaperPlaneTiltIcon,
  ProhibitIcon,
  ShieldIcon,
  ShieldWarningIcon,
  TrashIcon,
  UserPlusIcon,
  UsersIcon,
} from "@phosphor-icons/react"
import { formatDate } from "@/lib/adapters"
import { z } from "zod"

import { MailServerDialog } from "@/components/settings/mail-server-dialog"
import { SettingsSectionHeader } from "@/components/settings/settings-section-header"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  SearchableSelect,
  SelectOption,
} from "@/components/ui/searchable-select"
import {
  useUsers,
  useUserInvites,
  useAddUserInvite,
  useRevokeUserInvite,
  useSendUserInvite,
  useUpdateUserRole,
  useDeleteUser,
} from "@/hooks/use-settings"
import { useMailServer } from "@/hooks/use-mail-server"
import { usePlatformData } from "@/context/platform-data-context"
import { useZodForm } from "@/hooks/use-zod-form"
import { copyToClipboard } from "@/lib/clipboard"
import { confirmAction } from "@/lib/confirm"
import { isAdminRole } from "@/lib/roles"
import { inviteUrl } from "@/services/settings.service"
import { failureMessage } from "@/lib/failure"
import { LoadError } from "@/components/ui/load-error"
import { UserAvatar } from "@/components/ui/user-avatar"
import { PlatformUser, PlatformUserInvite, UserRole } from "@/types/platform"

const inviteSchema = z.object({
  inviteEmail: z
    .string()
    .trim()
    .min(1, "Email address is required.")
    .email("Enter a valid email address."),
  inviteRole: z.enum(["member"]),
  inviteExpiryDays: z
    .number()
    .int()
    .refine(
      (value) => [1, 7, 30].includes(value),
      "Select a valid expiration period."
    ),
})

const TABLE_ROLE_OPTIONS: SelectOption[] = [
  {
    value: "admin",
    label: "Admin",
    description: "Full cluster administration & privileges",
  },
  {
    value: "member",
    label: "Member",
    badge: "DEV",
    description:
      "Creates and deploys services, without access to the files of a node",
  },
]

const INVITE_ROLE_OPTIONS: SelectOption[] = [
  {
    value: "member",
    label: "Member",
    badge: "DEV",
    description:
      "Creates and deploys services, without access to the files of a node",
  },
]

const INVITE_EXPIRY_OPTIONS: SelectOption[] = [
  {
    value: "1",
    label: "24 hours",
    description: "Invitation link expires in 1 day",
  },
  {
    value: "7",
    label: "7 days",
    description: "Standard expiration period (1 week)",
  },
  {
    value: "30",
    label: "30 days",
    description: "Extended link validity period (1 month)",
  },
]

export function UsersPanel() {
  const { currentUser } = usePlatformData()
  const usersQuery = useUsers()
  const { data: users = [], isPending: isUsersPending } = usersQuery
  const invitesQuery = useUserInvites()
  const { data: invites = [] } = invitesQuery
  const addUserInviteMutation = useAddUserInvite()
  const revokeUserInviteMutation = useRevokeUserInvite()
  const mail = useMailServer(isAdminRole(currentUser.role)).data
  const [isMailOpen, setMailOpen] = React.useState(false)
  const sendNewInvite = useSendUserInvite()
  const sendPendingInvite = useSendUserInvite()
  const updateUserRoleMutation = useUpdateUserRole()
  const deleteUserMutation = useDeleteUser()

  const [inviteModalOpen, setInviteModalOpen] = React.useState(false)
  const [inviteEmail, setInviteEmail] = React.useState("")
  const [inviteRole, setInviteRole] = React.useState<"member">("member")
  const [inviteExpiryDays, setInviteExpiryDays] = React.useState(7)
  const { errors, validate, clearError, setErrors } = useZodForm(inviteSchema)
  const [generatedInvite, setGeneratedInvite] =
    React.useState<PlatformUserInvite | null>(null)
  const [copiedTokenId, setCopiedTokenId] = React.useState<string | null>(null)

  const adminCount = users.filter((user) => user.role === "admin").length
  const changeRole = async (user: PlatformUser, role: UserRole) => {
    if (role === user.role) return
    const isSelf = user.id === currentUser.id
    if (
      isSelf &&
      !(await confirmAction({
        title: "Give up your admin role?",
        description:
          "You lose access to the settings and to all admin actions at once. Only another admin can make you an admin again.",
        label: "Become a Member",
        destructive: true,
      }))
    ) {
      return
    }
    updateUserRoleMutation.mutate(
      { id: user.id, role },
      // The whole console depends on the role, so it starts again.
      { onSuccess: () => isSelf && window.location.assign("/") }
    )
  }

  // Deactivate user modal state
  const [userToDelete, setUserToDelete] = React.useState<PlatformUser | null>(
    null
  )

  const revokeInvite = async (invite: PlatformUserInvite) => {
    const confirmed = await confirmAction({
      title: "Revoke this invite?",
      description: `The link for ${invite.email} stops working.`,
      label: "Revoke Invite",
      destructive: true,
    })
    if (confirmed) revokeUserInviteMutation.mutate(invite.id)
  }

  const handleOpenInvite = () => {
    setInviteEmail("")
    setInviteRole("member")
    setInviteExpiryDays(7)
    setErrors({})
    setGeneratedInvite(null)
    addUserInviteMutation.reset()
    sendNewInvite.reset()
    setInviteModalOpen(true)
  }

  const handleGenerateInvite = (e: React.FormEvent) => {
    e.preventDefault()
    if (
      !validate({
        inviteEmail,
        inviteRole,
        inviteExpiryDays,
      })
    ) {
      return
    }

    addUserInviteMutation.mutate(
      {
        email: inviteEmail.trim(),
        role: inviteRole,
        expiryDays: inviteExpiryDays,
      },
      {
        onSuccess: (invite) => {
          setGeneratedInvite(invite)
          if (mail?.host) sendNewInvite.mutate(invite)
        },
      }
    )
  }

  const closeDeleteDialog = () => {
    deleteUserMutation.reset()
    setUserToDelete(null)
  }

  const handleCopyLink = async (id: string, token: string) => {
    if (await copyToClipboard(inviteUrl(token))) {
      setCopiedTokenId(id)
      setTimeout(() => setCopiedTokenId(null), 2000)
    }
  }

  return (
    <div className="space-y-6">
      {/* 1. Team Members List Card */}
      <div className="tk-enter space-y-5 border border-border bg-card p-5 sm:p-6">
        <SettingsSectionHeader
          icon={UsersIcon}
          title="Team Members & Permissions"
          description="People who can sign in to this cluster."
          action={
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleOpenInvite}
            >
              <UserPlusIcon />
              <span>Invite Member</span>
            </Button>
          }
        />

        <LoadError what="team members" query={usersQuery} />
        {updateUserRoleMutation.error && (
          <p role="alert" className="text-xs text-destructive">
            {failureMessage("change the role", updateUserRoleMutation.error)}
          </p>
        )}

        {/* Members Table */}
        <div
          hidden={usersQuery.isError && users.length === 0}
          data-slot="panel-table"
          className="-mx-5 -mb-5 overflow-hidden rounded-b-[inherit] border-t border-border sm:-mx-6 sm:-mb-6"
        >
          <div className="overflow-x-auto">
            <table className="table-bleed w-full text-left text-xs">
              <thead className="border-b border-border tk-label text-muted-foreground">
                <tr>
                  <th className="px-4 py-3 font-semibold">User</th>
                  <th className="px-4 py-3 font-semibold">Role</th>
                  <th className="hidden px-4 py-3 font-semibold sm:table-cell">
                    2FA Security
                  </th>
                  <th className="hidden px-4 py-3 font-semibold lg:table-cell">
                    Joined Date
                  </th>
                  <th className="px-4 py-3">
                    <span className="sr-only">Actions</span>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {isUsersPending && users.length === 0 ? (
                  <tr>
                    <td
                      colSpan={5}
                      className="py-8 text-center font-mono text-xs text-muted-foreground"
                    >
                      Loading users...
                    </td>
                  </tr>
                ) : (
                  users.map((user) => {
                    const isOwner = user.role === "owner"
                    // The server refuses to demote or remove them.
                    const isLastAdmin =
                      user.role === "admin" && adminCount === 1
                    return (
                      <tr
                        key={user.id}
                        className="transition-colors hover:bg-muted/20"
                      >
                        <td
                          className="px-4 py-3 max-sm:w-full max-sm:max-w-0"
                          aria-label={`User ${user.name}`}
                        >
                          <div className="flex items-center gap-3">
                            <UserAvatar
                              id={user.id}
                              name={user.name}
                              avatarUrl={user.avatarUrl}
                              className="size-8 text-xs max-sm:hidden"
                            />
                            <div className="min-w-0">
                              <span className="block truncate font-semibold text-foreground">
                                {user.name}
                              </span>
                              <span className="block truncate font-mono text-xs text-muted-foreground">
                                {user.email}
                              </span>
                            </div>
                          </div>
                        </td>

                        <td className="px-4 py-3">
                          {isOwner ? (
                            <span className="inline-flex items-center gap-1 border border-border bg-muted px-2 py-0.5 tk-label text-primary">
                              <ShieldIcon className="size-3" />
                              Owner
                            </span>
                          ) : isLastAdmin ? (
                            <span className="text-xs text-foreground">
                              Admin
                            </span>
                          ) : (
                            <SearchableSelect
                              size="sm"
                              className="w-28 sm:w-32"
                              aria-label="Assigned role"
                              value={user.role}
                              onChange={(val) =>
                                void changeRole(user, val as UserRole)
                              }
                              options={TABLE_ROLE_OPTIONS}
                            />
                          )}
                        </td>

                        <td className="hidden px-4 py-3 sm:table-cell">
                          {user.twoFactorEnabled ? (
                            <span className="inline-flex items-center gap-1.5 font-mono text-xs text-emerald-500">
                              <span className="size-1.5 bg-emerald-500" />
                              <span>2FA active</span>
                            </span>
                          ) : (
                            <span className="inline-flex items-center gap-1.5 font-mono text-xs text-muted-foreground">
                              <span className="size-1.5 bg-muted-foreground" />
                              <span>Not configured</span>
                            </span>
                          )}
                        </td>

                        <td className="hidden px-4 py-3 font-mono text-xs text-muted-foreground lg:table-cell">
                          {formatDate(user.createdAt)}
                        </td>

                        <td className="px-4 py-3 text-right">
                          {!isOwner && !isLastAdmin && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              onClick={() => setUserToDelete(user)}
                              className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                              title="Deactivate User"
                            >
                              <TrashIcon />
                            </Button>
                          )}
                        </td>
                      </tr>
                    )
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* 2. Active Invites Table */}
      <LoadError what="invites" query={invitesQuery} />
      {invites.length > 0 && (
        <div className="tk-enter space-y-4 border border-border bg-card p-5 sm:p-6">
          <SettingsSectionHeader
            icon={EnvelopeIcon}
            title="Pending Invite Links"
            description="Single-use links that have not been accepted yet."
          />
          {revokeUserInviteMutation.error && (
            <p role="alert" className="text-xs text-destructive">
              {failureMessage(
                "revoke the invite",
                revokeUserInviteMutation.error
              )}
            </p>
          )}
          {sendPendingInvite.error && (
            <p role="alert" className="text-xs wrap-anywhere text-destructive">
              {failureMessage(
                `email the invite to ${sendPendingInvite.variables.email}`,
                sendPendingInvite.error
              )}
            </p>
          )}

          <div
            data-slot="panel-table"
            className="-mx-5 -mb-5 overflow-hidden rounded-b-[inherit] border-t border-border sm:-mx-6 sm:-mb-6"
          >
            <div className="overflow-x-auto">
              <table className="table-bleed w-full text-left text-xs">
                <thead className="border-b border-border tk-label text-muted-foreground">
                  <tr>
                    <th className="px-4 py-2.5 font-semibold">
                      Recipient Email
                    </th>
                    <th className="hidden px-4 py-2.5 font-semibold sm:table-cell">
                      Role
                    </th>
                    <th className="px-4 py-2.5 font-semibold">Expires</th>
                    <th className="px-4 py-2.5 text-right font-semibold">
                      Actions
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border font-mono text-xs">
                  {invites.map((inv) => (
                    <tr key={inv.id} className="hover:bg-muted/20">
                      <td className="px-4 py-3 font-medium wrap-anywhere text-foreground">
                        {inv.email}
                      </td>
                      <td className="hidden px-4 py-3 sm:table-cell">
                        <span className="bg-muted px-2 py-0.5 tk-label text-muted-foreground">
                          {inv.role}
                        </span>
                      </td>
                      <td className="px-4 py-3 text-xs text-muted-foreground">
                        {formatDate(inv.expiresAt)}
                      </td>
                      <td className="px-4 py-3 text-right" aria-label="Actions">
                        <div className="flex items-center justify-end gap-2 max-sm:gap-0">
                          {mail?.host && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              className="text-muted-foreground"
                              title="Send by Email"
                              aria-label="Send by Email"
                              disabled={sendPendingInvite.isPending}
                              onClick={() => sendPendingInvite.mutate(inv)}
                            >
                              <PaperPlaneTiltIcon />
                            </Button>
                          )}
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            className="text-muted-foreground"
                            onClick={() => handleCopyLink(inv.id, inv.token)}

                            title={
                              copiedTokenId === inv.id
                                ? "Copied Invite Link"
                                : "Copy Invite Link"
                            }
                            aria-label={
                              copiedTokenId === inv.id
                                ? "Copied Invite Link"
                                : "Copy Invite Link"
                            }
                          >
                            {copiedTokenId === inv.id ? (
                              <CheckIcon className="text-emerald-500" />
                            ) : (
                              <CopyIcon />
                            )}
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            title="Revoke"
                            aria-label="Revoke"
                            onClick={() => void revokeInvite(inv)}
                            className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                          >
                            <ProhibitIcon />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      )}

      {/* Invite Member Dialog */}
      <Dialog open={inviteModalOpen} onOpenChange={setInviteModalOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <UserPlusIcon className="size-4 shrink-0 text-primary" />
              <span>Invite Team Member</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Create a single-use link that lets one person join this cluster.
            </DialogDescription>
          </DialogHeader>

          {generatedInvite ? (
            <div className="space-y-4 py-2 text-xs">
              <div className="flex items-center gap-2 border border-emerald-500/30 bg-emerald-500/10 p-3 font-medium text-emerald-500">
                <CheckCircleIcon className="size-4 shrink-0" />
                <span>
                  {sendNewInvite.isPending
                    ? `Sending the invite to ${generatedInvite.email}...`
                    : sendNewInvite.isSuccess
                      ? `Invite sent to ${generatedInvite.email}.`
                      : `Invite link created for ${generatedInvite.email}.`}
                </span>
              </div>
              {sendNewInvite.error && (
                <div role="alert" className="space-y-1">
                  <p className="wrap-anywhere text-destructive">
                    {failureMessage("send the email", sendNewInvite.error)}
                  </p>
                  <p>The link works. Copy it and send it yourself.</p>
                </div>
              )}

              <div className="space-y-1.5">
                <span className="block text-xs font-medium text-muted-foreground">
                  Shareable Invite Link
                </span>
                <div className="flex gap-2">
                  <Input
                    readOnly
                    value={inviteUrl(generatedInvite.token)}
                    className="bg-muted/40 font-mono"
                  />
                  <Button
                    type="button"

                    variant="outline"
                    onClick={() => handleCopyLink("gen", generatedInvite.token)}
                    className="shrink-0"
                    title={
                      copiedTokenId === "gen"
                        ? "Copied Invite Link"
                        : "Copy Invite Link"
                    }
                    aria-label={
                      copiedTokenId === "gen"
                        ? "Copied Invite Link"
                        : "Copy Invite Link"
                    }
                  >
                    {copiedTokenId === "gen" ? (
                      <>
                        <CheckIcon className="text-emerald-500" />
                        <span>Copied</span>
                      </>
                    ) : (
                      <>
                        <CopyIcon />
                        <span>Copy</span>
                      </>
                    )}
                  </Button>
                </div>
              </div>

              <DialogFooter className="pt-2">
                <Button
                  type="button"

                  onClick={() => setInviteModalOpen(false)}
                  className="w-full"
                >
                  Done
                </Button>
              </DialogFooter>
            </div>
          ) : (
            <form
              onSubmit={handleGenerateInvite}
              noValidate
              className="space-y-4 py-2"
            >
              <FieldGroup className="gap-4">
                <Field data-invalid={Boolean(errors.inviteEmail)}>
                  <FieldLabel className="text-xs">Email address</FieldLabel>
                  <Input
                    type="email"
                    placeholder="colleague@company.com"
                    value={inviteEmail}
                    onChange={(e) => {
                      setInviteEmail(e.target.value)
                      clearError("inviteEmail")
                    }}
                    aria-invalid={Boolean(errors.inviteEmail)}
                    aria-describedby={
                      errors.inviteEmail ? "invite-email-error" : undefined
                    }
                  />
                  <FieldError id="invite-email-error" className="text-xs">
                    {errors.inviteEmail}
                  </FieldError>
                </Field>

                <div className="grid grid-cols-2 gap-3">
                  <Field data-invalid={Boolean(errors.inviteRole)}>
                    <FieldLabel className="text-xs">Assigned role</FieldLabel>
                    <SearchableSelect
                      value={inviteRole}
                      onChange={(val) => {
                        setInviteRole(val as "member")
                        clearError("inviteRole")
                      }}
                      options={INVITE_ROLE_OPTIONS}
                    />
                    <FieldError id="invite-role-error" className="text-xs">
                      {errors.inviteRole}
                    </FieldError>
                  </Field>

                  <Field data-invalid={Boolean(errors.inviteExpiryDays)}>
                    <FieldLabel className="text-xs">Link expiration</FieldLabel>
                    <SearchableSelect
                      value={String(inviteExpiryDays)}
                      onChange={(val) => {
                        setInviteExpiryDays(Number(val))
                        clearError("inviteExpiryDays")
                      }}
                      options={INVITE_EXPIRY_OPTIONS}
                    />
                    <FieldError id="invite-expiry-error" className="text-xs">
                      {errors.inviteExpiryDays}
                    </FieldError>
                  </Field>
                </div>
              </FieldGroup>

              {addUserInviteMutation.error && (
                <p role="alert" className="text-xs text-destructive">
                  {addUserInviteMutation.error.message}
                </p>
              )}

              {mail && !mail.host && (
                <p className="text-xs text-muted-foreground">
                  <button
                    type="button"
                    className="text-primary underline-offset-4 hover:underline"
                    onClick={() => {
                      setInviteModalOpen(false)
                      setMailOpen(true)
                    }}
                  >
                    Set up a mail server
                  </button>{" "}
                  to send invites by email.
                </p>
              )}

              <DialogFooter className="gap-2 pt-2 sm:gap-2.5">
                <Button
                  type="submit"

                  disabled={addUserInviteMutation.isPending}
                >
                  <span>
                    {mail?.host ? "Send Invite" : "Generate Invite Link"}
                  </span>
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>

      {isMailOpen && mail && (
        <MailServerDialog mail={mail} onClose={() => setMailOpen(false)} />
      )}

      {/* Deactivate User Confirmation Dialog */}
      <Dialog
        open={!!userToDelete}
        onOpenChange={(open) => !open && closeDeleteDialog()}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <ShieldWarningIcon className="size-4 shrink-0" />
              <span>Deactivate Team Member</span>
            </DialogTitle>
            <DialogDescription className="pt-1 text-xs leading-relaxed">
              Are you sure you want to remove{" "}
              <strong className="text-foreground">{userToDelete?.name}</strong>{" "}
              ({userToDelete?.email}) from the cluster? They will immediately
              lose access to deployments and metrics.
            </DialogDescription>
          </DialogHeader>
          {deleteUserMutation.error && (
            <p role="alert" className="text-xs text-destructive">
              {deleteUserMutation.error.message}
            </p>
          )}

          <DialogFooter className="gap-2 pt-2 sm:gap-2.5">
            <Button
              type="button"
              variant="outline"

              onClick={closeDeleteDialog}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"

              disabled={deleteUserMutation.isPending}
              onClick={() =>
                userToDelete &&
                deleteUserMutation.mutate(userToDelete.id, {
                  onSuccess: closeDeleteDialog,
                })
              }
            >
              <span>Confirm Deactivation</span>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
