"use client"

import * as React from "react"
import {
  CheckIcon,
  CopyIcon,
  EyeIcon,
  EyeSlashIcon,
  FingerprintIcon,
  KeyIcon,
  LockIcon,
  PlusIcon,
  QrCodeIcon,
  ShieldCheckIcon,
  ShieldIcon,
  ShieldWarningIcon,
  TrashIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"
import QRCode from "qrcode"
import { z } from "zod"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { LoadError } from "@/components/ui/load-error"
import {
  SearchableSelect,
  SelectOption,
} from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import { useAddPasskey, usePasskeys, useRemovePasskey } from "@/hooks/use-auth"
import { useZodForm } from "@/hooks/use-zod-form"
import { copyToClipboard } from "@/lib/clipboard"
import { failureMessage } from "@/lib/failure"
import { cn } from "@/lib/utils"
import { setupTwoFactor, updatePassword } from "@/services/auth.service"
import type { UserPasskey } from "@/types/platform"

export const passwordSchema = z
  .object({
    currentPassword: z.string().min(1, "Current password is required."),
    newPassword: z
      .string()
      .min(10, "Password must be at least 10 characters long.")
      .regex(/[A-Z]/, "Include at least one uppercase letter.")
      .regex(/[0-9]/, "Include at least one number.")
      .regex(/[^A-Za-z0-9]/, "Include at least one special character."),
    confirmPassword: z.string().min(1, "Confirm your new password."),
  })
  .superRefine((values, context) => {
    if (values.newPassword !== values.confirmPassword) {
      context.addIssue({
        code: "custom",
        path: ["confirmPassword"],
        message: "New passwords do not match.",
      })
    }
  })

export const twoFactorSchema = z.object({
  verifyCode: z
    .string()
    .regex(/^\d{6}$/, "Enter the 6-digit authenticator code."),
})

const NO_PROOF = { password: "", code: "" }

function ProofFields(props: {
  proof: typeof NO_PROOF
  onChange: (proof: typeof NO_PROOF) => void
  withCode: boolean
}) {
  const { proof, onChange, withCode } = props
  const id = React.useId()
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${id}-password`} className="text-xs">
          Current password
        </FieldLabel>
        <Input
          id={`${id}-password`}
          type="password"
          autoComplete="current-password"
          value={proof.password}
          onChange={(e) => onChange({ ...proof, password: e.target.value })}
        />
      </Field>
      {withCode && (
        <Field>
          <FieldLabel htmlFor={`${id}-code`} className="text-xs">
            6-Digit Authenticator Code
          </FieldLabel>
          <Input
            id={`${id}-code`}
            inputMode="numeric"
            autoComplete="one-time-code"
            maxLength={6}
            value={proof.code}
            onChange={(e) =>
              onChange({ ...proof, code: e.target.value.replace(/\D/g, "") })
            }
          />
        </Field>
      )}
    </>
  )
}

export function ProfileSecurityTab() {
  const { currentUser, updateTwoFactor } = usePlatformData()
  const passkeysQuery = usePasskeys()
  const { data: passkeys = [] } = passkeysQuery
  const addPasskeyMutation = useAddPasskey()
  const removePasskeyMutation = useRemovePasskey()

  // 1. Password state
  const [currentPassword, setCurrentPassword] = React.useState("")
  const [newPassword, setNewPassword] = React.useState("")
  const [confirmPassword, setConfirmPassword] = React.useState("")
  const [showCurrentPassword, setShowCurrentPassword] = React.useState(false)
  const [showNewPassword, setShowNewPassword] = React.useState(false)
  const [passwordStatus, setPasswordStatus] = React.useState<string | null>(
    null
  )
  const {
    errors: passwordErrors,
    validate: validatePassword,
    clearError: clearPasswordError,
  } = useZodForm(passwordSchema)

  // 2. 2FA state
  const [twoFactorModalOpen, setTwoFactorModalOpen] = React.useState(false)
  const [disable2FAModalOpen, setDisable2FAModalOpen] = React.useState(false)
  const [verifyCode, setVerifyCode] = React.useState("")
  const [verifyStatus, setVerifyStatus] = React.useState<string | null>(null)
  const [twoFactorError, setTwoFactorError] = React.useState<string | null>(
    null
  )
  const [isLoadingSetup, setIsLoadingSetup] = React.useState(false)
  const [isSubmitting2FA, setIsSubmitting2FA] = React.useState(false)
  const [totpSecret, setTotpSecret] = React.useState<string>("")
  const [qrCodeUrl, setQrCodeUrl] = React.useState<string>("")
  const [disableCode, setDisableCode] = React.useState("")
  const [disablePassword, setDisablePassword] = React.useState("")
  const [disableError, setDisableError] = React.useState<string | null>(null)
  const [isDisabling2FA, setIsDisabling2FA] = React.useState(false)
  const {
    errors: twoFactorErrors,
    validate: validateTwoFactor,
    clearError: clearTwoFactorError,
  } = useZodForm(twoFactorSchema)
  const [copiedSecret, setCopiedSecret] = React.useState(false)

  // Asked for before a way to sign in is added, by both dialogs.
  const [proof, setProof] = React.useState(NO_PROOF)
  const withCode = currentUser.twoFactorEnabled
  const proofComplete =
    proof.password !== "" && (!withCode || proof.code.length === 6)

  const changeTwoFactorModal = (open: boolean) => {
    setTwoFactorModalOpen(open)
    setTwoFactorError(null)
    setQrCodeUrl("")
    setTotpSecret("")
    setProof(NO_PROOF)
  }

  const handleSetup2FA = async (e: React.FormEvent) => {
    e.preventDefault()
    if (isLoadingSetup) return
    setTwoFactorError(null)
    setIsLoadingSetup(true)
    try {
      const res = await setupTwoFactor(proof)
      setQrCodeUrl(
        await QRCode.toDataURL(res.otpauthUrl, {
          margin: 1,
          width: 320,
          color: {
            dark: "#000000",
            light: "#ffffff",
          },
        })
      )
      setTotpSecret(res.secret)
      setProof(NO_PROOF)
    } catch (err) {
      setTwoFactorError(failureMessage("set up 2FA", err))
    } finally {
      setIsLoadingSetup(false)
    }
  }

  // 3. Passkey state
  const [addPasskeyModalOpen, setAddPasskeyModalOpen] = React.useState(false)
  const [keyName, setKeyName] = React.useState("")
  const [registerError, setRegisterError] = React.useState<string | null>(null)
  const [deleteTarget, setDeleteTarget] = React.useState<UserPasskey | null>(
    null
  )

  // Password Requirements Calculation
  const hasMinLength = newPassword.length >= 10
  const hasUppercase = /[A-Z]/.test(newPassword)
  const hasNumber = /[0-9]/.test(newPassword)
  const hasSpecial = /[^A-Za-z0-9]/.test(newPassword)
  const strengthScore = [
    hasMinLength,
    hasUppercase,
    hasNumber,
    hasSpecial,
  ].filter(Boolean).length

  const [passwordError, setPasswordError] = React.useState<string | null>(null)

  const handlePasswordSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const valid = validatePassword({
      currentPassword,
      newPassword,
      confirmPassword,
    })
    if (!valid) return

    setPasswordStatus("saving")
    setPasswordError(null)
    try {
      await updatePassword(currentPassword, newPassword)
      setPasswordStatus("success")
      setCurrentPassword("")
      setNewPassword("")
      setConfirmPassword("")
      setTimeout(() => setPasswordStatus(null), 10_000)
    } catch (err) {
      setPasswordStatus(null)
      setPasswordError(
        err instanceof Error && err.message
          ? err.message
          : "Failed to change password."
      )
    }
  }

  const handleCopySecret = async () => {
    if (await copyToClipboard(totpSecret)) {
      setCopiedSecret(true)
      setTimeout(() => setCopiedSecret(false), 2000)
    }
  }

  const handleVerify2FACode = async (e: React.FormEvent) => {
    e.preventDefault()
    if (isSubmitting2FA) return
    if (!validateTwoFactor({ verifyCode })) return

    setTwoFactorError(null)
    setIsSubmitting2FA(true)
    try {
      await updateTwoFactor({ enabled: true, code: verifyCode })
      setVerifyStatus("success")
      setTimeout(() => {
        changeTwoFactorModal(false)
        setVerifyStatus(null)
        setVerifyCode("")
      }, 600)
    } catch (err) {
      setTwoFactorError(
        err instanceof Error && err.message
          ? err.message
          : "Invalid authenticator code. Please try again."
      )
    } finally {
      setIsSubmitting2FA(false)
    }
  }

  const handleDisable2FA = async () => {
    if (isDisabling2FA) return
    if (!disableCode.trim() && !disablePassword) {
      setDisableError(
        "Enter your 6-digit authenticator code or current password to disable 2FA."
      )
      return
    }

    setDisableError(null)
    setIsDisabling2FA(true)
    try {
      await updateTwoFactor({
        enabled: false,
        ...(disableCode.trim() ? { code: disableCode.trim() } : {}),
        ...(disablePassword ? { password: disablePassword } : {}),
      })
      setDisable2FAModalOpen(false)
      setDisableCode("")
      setDisablePassword("")
    } catch (err) {
      setDisableError(
        err instanceof Error && err.message
          ? err.message
          : "Verification failed. Check your TOTP code or password."
      )
    } finally {
      setIsDisabling2FA(false)
    }
  }

  const handleRegisterPasskey = async (e: React.FormEvent) => {
    e.preventDefault()
    const name = keyName.trim()
    if (name.length < 2) {
      setRegisterError("Enter a name of at least 2 characters.")
      return
    }
    setRegisterError(null)
    try {
      await addPasskeyMutation.mutateAsync({ name, ...proof })
      setProof(NO_PROOF)
      setAddPasskeyModalOpen(false)
    } catch (err) {
      const cancelled =
        err instanceof DOMException &&
        (err.name === "NotAllowedError" || err.name === "AbortError")
      setRegisterError(
        cancelled
          ? "The passkey prompt was closed."
          : err instanceof Error && err.message
            ? err.message
            : "Failed to register passkey."
      )
    }
  }

  const closeDeleteDialog = () => {
    removePasskeyMutation.reset()
    setDeleteTarget(null)
  }

  const handleDeletePasskeyConfirm = () => {
    if (deleteTarget) {
      removePasskeyMutation.mutate(deleteTarget.id, {
        onSuccess: closeDeleteDialog,
      })
    }
  }

  return (
    <div className="space-y-6">
      {/* 1. Password Change Card (Split 2 Columns) */}
      <div className="tk-enter space-y-4 border border-border bg-card p-5">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <LockIcon className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Password
              </h2>
            </div>
            <p className="mt-0.5 text-xs text-muted-foreground">
              The password you sign in with.
            </p>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          {/* Left Column: Password Update Form */}
          <form
            onSubmit={handlePasswordSubmit}
            noValidate
            className="space-y-4 lg:col-span-7"
          >
            {passwordError && (
              <div className="flex items-center gap-2 border border-destructive/20 bg-destructive/10 p-3 text-xs text-destructive">
                <WarningCircleIcon className="size-4 shrink-0" />
                <span>{passwordError}</span>
              </div>
            )}

            {passwordStatus === "success" && (
              <div className="flex items-center gap-2 border border-emerald-500/20 bg-emerald-500/10 p-3 text-xs text-emerald-500">
                <CheckIcon className="size-4 shrink-0" />
                <span>
                  Password updated.
                  {passkeys.length > 0 &&
                    " Your passkeys still sign in. Remove any you do not know."}
                </span>
              </div>
            )}

            <Field data-invalid={Boolean(passwordErrors.currentPassword)}>
              <FieldLabel htmlFor="current-password" className="text-xs">
                Current Password
              </FieldLabel>
              <div className="relative">
                <Input
                  id="current-password"
                  type={showCurrentPassword ? "text" : "password"}
                  value={currentPassword}
                  onChange={(e) => {
                    setCurrentPassword(e.target.value)
                    clearPasswordError("currentPassword")
                  }}
                  placeholder="Enter current password"
                  aria-invalid={Boolean(passwordErrors.currentPassword)}
                  aria-describedby={
                    passwordErrors.currentPassword
                      ? "current-password-error"
                      : undefined
                  }
                  className="pr-9 font-mono text-xs"
                  required
                />
                <button
                  type="button"
                  onClick={() => setShowCurrentPassword((prev) => !prev)}
                  className="absolute top-2.5 right-2.5 text-muted-foreground hover:text-foreground"
                  aria-label={
                    showCurrentPassword ? "Hide password" : "Show password"
                  }
                >
                  {showCurrentPassword ? (
                    <EyeSlashIcon className="size-3.5" />
                  ) : (
                    <EyeIcon className="size-3.5" />
                  )}
                </button>
              </div>
              <FieldError id="current-password-error" className="text-xs">
                {passwordErrors.currentPassword}
              </FieldError>
            </Field>

            <Field data-invalid={Boolean(passwordErrors.newPassword)}>
              <FieldLabel htmlFor="new-password" className="text-xs">
                New Password
              </FieldLabel>
              <div className="relative">
                <Input
                  id="new-password"
                  type={showNewPassword ? "text" : "password"}
                  value={newPassword}
                  onChange={(e) => {
                    setNewPassword(e.target.value)
                    clearPasswordError("newPassword")
                  }}
                  placeholder="Enter new strong password"
                  aria-invalid={Boolean(passwordErrors.newPassword)}
                  aria-describedby={
                    passwordErrors.newPassword
                      ? "new-password-error"
                      : undefined
                  }
                  className="pr-9 font-mono text-xs"
                  required
                />
                <button
                  type="button"
                  onClick={() => setShowNewPassword((prev) => !prev)}
                  className="absolute top-2.5 right-2.5 text-muted-foreground hover:text-foreground"
                  aria-label={
                    showNewPassword ? "Hide password" : "Show password"
                  }
                >
                  {showNewPassword ? (
                    <EyeSlashIcon className="size-3.5" />
                  ) : (
                    <EyeIcon className="size-3.5" />
                  )}
                </button>
              </div>
              <FieldError id="new-password-error" className="text-xs">
                {passwordErrors.newPassword}
              </FieldError>

              {/* Password Strength Meter */}
              {newPassword.length > 0 && (
                <div className="mt-2 space-y-1.5">
                  <div className="flex items-center justify-between font-mono text-xs">
                    <span className="text-muted-foreground">Strength:</span>
                    <span
                      className={
                        strengthScore <= 2
                          ? "font-semibold text-destructive"
                          : strengthScore === 3
                            ? "font-semibold text-amber-500"
                            : "font-semibold text-emerald-500"
                      }
                    >
                      {strengthScore <= 2
                        ? "Weak"
                        : strengthScore === 3
                          ? "Good"
                          : "Very Strong"}
                    </span>
                  </div>
                  <div className="grid h-1.5 w-full grid-cols-4 gap-1.5">
                    <div
                      className={`h-full rounded-full ${
                        strengthScore >= 1 ? "bg-destructive" : "bg-border"
                      }`}
                    />
                    <div
                      className={`h-full rounded-full ${
                        strengthScore >= 2 ? "bg-amber-500" : "bg-border"
                      }`}
                    />
                    <div
                      className={`h-full rounded-full ${
                        strengthScore >= 3 ? "bg-emerald-500" : "bg-border"
                      }`}
                    />
                    <div
                      className={`h-full rounded-full ${
                        strengthScore >= 4 ? "bg-emerald-500" : "bg-border"
                      }`}
                    />
                  </div>
                </div>
              )}
            </Field>

            <Field data-invalid={Boolean(passwordErrors.confirmPassword)}>
              <FieldLabel htmlFor="confirm-password" className="text-xs">
                Confirm New Password
              </FieldLabel>
              <Input
                id="confirm-password"
                type="password"
                value={confirmPassword}
                onChange={(e) => {
                  setConfirmPassword(e.target.value)
                  clearPasswordError("confirmPassword")
                }}
                placeholder="Confirm new password"
                aria-invalid={Boolean(passwordErrors.confirmPassword)}
                aria-describedby={
                  passwordErrors.confirmPassword
                    ? "confirm-password-error"
                    : undefined
                }
                className="font-mono text-xs"
                required
              />
              <FieldError id="confirm-password-error" className="text-xs">
                {passwordErrors.confirmPassword}
              </FieldError>
            </Field>

            <div className="pt-2">
              <Button
                type="submit"
                size="sm"
                disabled={passwordStatus === "saving"}
                className="gap-2 text-xs"
              >
                <LockIcon className="size-3.5" />
                <span>
                  {passwordStatus === "saving"
                    ? "Updating..."
                    : "Update Password"}
                </span>
              </Button>
            </div>
          </form>

          {/* Right Column: Live Security Requirements & Checklist */}
          <div className="flex flex-col justify-between space-y-4 border-t border-border pt-3 lg:col-span-5 lg:border-t-0 lg:pt-0">
            <div className="space-y-3">
              <div>
                <span className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <ShieldCheckIcon className="size-3.5 text-primary" />
                  <span>Password Requirements</span>
                </span>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  A new password must meet all of these.
                </p>
              </div>

              <ul className="space-y-2 pt-1 font-mono text-xs">
                <li className="flex items-center gap-2">
                  {hasMinLength ? (
                    <CheckIcon className="size-3.5 shrink-0 text-emerald-500" />
                  ) : (
                    <span className="mx-1 size-1.5 shrink-0 bg-muted-foreground/40" />
                  )}
                  <span
                    className={
                      hasMinLength
                        ? "font-medium text-foreground"
                        : "text-muted-foreground"
                    }
                  >
                    Minimum 10 characters
                  </span>
                </li>

                <li className="flex items-center gap-2">
                  {hasUppercase ? (
                    <CheckIcon className="size-3.5 shrink-0 text-emerald-500" />
                  ) : (
                    <span className="mx-1 size-1.5 shrink-0 bg-muted-foreground/40" />
                  )}
                  <span
                    className={
                      hasUppercase
                        ? "font-medium text-foreground"
                        : "text-muted-foreground"
                    }
                  >
                    At least one uppercase letter (A-Z)
                  </span>
                </li>

                <li className="flex items-center gap-2">
                  {hasNumber ? (
                    <CheckIcon className="size-3.5 shrink-0 text-emerald-500" />
                  ) : (
                    <span className="mx-1 size-1.5 shrink-0 bg-muted-foreground/40" />
                  )}
                  <span
                    className={
                      hasNumber
                        ? "font-medium text-foreground"
                        : "text-muted-foreground"
                    }
                  >
                    At least one number (0-9)
                  </span>
                </li>

                <li className="flex items-center gap-2">
                  {hasSpecial ? (
                    <CheckIcon className="size-3.5 shrink-0 text-emerald-500" />
                  ) : (
                    <span className="mx-1 size-1.5 shrink-0 bg-muted-foreground/40" />
                  )}
                  <span
                    className={
                      hasSpecial
                        ? "font-medium text-foreground"
                        : "text-muted-foreground"
                    }
                  >
                    At least one special character (!@#$)
                  </span>
                </li>

                {confirmPassword.length > 0 && (
                  <li className="flex items-center gap-2">
                    {newPassword === confirmPassword ? (
                      <CheckIcon className="size-3.5 shrink-0 text-emerald-500" />
                    ) : (
                      <span className="mx-1 size-1.5 shrink-0 bg-destructive" />
                    )}
                    <span
                      className={
                        newPassword === confirmPassword
                          ? "font-medium text-emerald-500"
                          : "text-destructive"
                      }
                    >
                      {newPassword === confirmPassword
                        ? "Passwords match"
                        : "Passwords do not match"}
                    </span>
                  </li>
                )}
              </ul>
            </div>

            <div className="border border-border bg-card/60 p-2.5 text-xs text-muted-foreground">
              <p className="font-medium text-foreground">Credential Security</p>
              <p className="mt-0.5 text-xs leading-relaxed">
                Changing your password signs you out on every other device.
              </p>
            </div>
          </div>
        </div>
      </div>

      {/* 2. Two-Factor Authentication (TOTP) Card */}
      <div className="tk-enter space-y-4 border border-border bg-card p-5">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <ShieldIcon className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Two-Factor Authentication (TOTP)
              </h2>
              {currentUser.twoFactorEnabled ? (
                <span className="inline-flex items-center gap-1 border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-xs font-medium text-emerald-500">
                  <ShieldCheckIcon className="size-3" />
                  <span>Active</span>
                </span>
              ) : (
                <span className="inline-flex items-center gap-1 border border-amber-500/20 bg-amber-500/10 px-2 py-0.5 font-mono text-xs font-medium text-amber-500">
                  <ShieldWarningIcon className="size-3" />
                  <span>Disabled</span>
                </span>
              )}
            </div>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Asks for a code from an app such as 1Password, Google
              Authenticator or Bitwarden when you sign in.
            </p>
          </div>

          <div className="flex items-center gap-2">
            {currentUser.twoFactorEnabled ? (
              <>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => changeTwoFactorModal(true)}
                  className="gap-1.5 text-xs"
                >
                  <QrCodeIcon className="size-3" />
                  <span>View QR / Secret</span>
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setDisable2FAModalOpen(true)}
                  className="text-xs text-destructive hover:bg-destructive/10"
                >
                  <span>Disable 2FA</span>
                </Button>
              </>
            ) : (
              <Button
                type="button"
                size="sm"
                onClick={() => changeTwoFactorModal(true)}
                className="gap-1.5 text-xs"
              >
                <ShieldCheckIcon className="size-3" />
                <span>Configure 2FA</span>
              </Button>
            )}
          </div>
        </div>

        {!currentUser.twoFactorEnabled && (
          <div className="p-8 text-center">
            <ShieldIcon
              weight="duotone"
              className="mx-auto mb-2 size-8 text-muted-foreground opacity-50"
            />
            <p className="text-xs font-medium text-foreground">
              Two-Factor Authentication is Not Enabled
            </p>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Turn it on to also ask for a code from an authenticator app.
            </p>
          </div>
        )}
      </div>

      {/* 3. Passkeys (WebAuthn) Card */}
      <div className="tk-enter space-y-4 border border-border bg-card p-5">
        <div className="flex flex-col gap-3 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <FingerprintIcon className="size-4 text-primary" />
              <h2 className="text-sm font-semibold text-foreground">
                Passkeys (WebAuthn)
              </h2>
              {passkeysQuery.data && (
                <span className="inline-flex items-center gap-1 border border-border bg-muted px-2 py-0.5 font-mono text-xs font-medium text-primary">
                  <span>{passkeys.length} Registered</span>
                </span>
              )}
            </div>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Phishing-resistant sign-in with a password manager, this device, a
              phone, or a security key. Your browser offers whichever
              authenticators you have.
            </p>
          </div>

          <Button
            type="button"
            size="sm"
            onClick={() => {
              setKeyName("")
              setRegisterError(null)
              setProof(NO_PROOF)
              setAddPasskeyModalOpen(true)
            }}
            className="gap-1.5 text-xs"
          >
            <PlusIcon className="size-3" />
            <span>Register Passkey</span>
          </Button>
        </div>

        <LoadError what="passkeys" query={passkeysQuery} />

        {/* Passkeys List */}
        {passkeysQuery.isSuccess && passkeys.length === 0 ? (
          <div className="p-8 text-center">
            <FingerprintIcon
              weight="duotone"
              className="mx-auto mb-2 size-8 text-muted-foreground opacity-50"
            />
            <p className="text-xs font-medium text-foreground">
              No Passkeys Registered
            </p>
            <p className="mt-0.5 text-xs text-muted-foreground">
              Add a passkey from your password manager, device, phone, or
              security key to sign in without a password.
            </p>
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {passkeys.map((passkey) => (
              <div
                key={passkey.id}
                className="flex items-start justify-between"
              >
                <div className="flex items-start gap-3">
                  <div className="border border-border bg-card p-2 text-primary">
                    <FingerprintIcon className="size-4" />
                  </div>
                  <div className="space-y-1">
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-semibold text-foreground">
                        {passkey.name}
                      </span>
                    </div>
                    <div className="space-y-0.5 font-mono text-xs text-muted-foreground">
                      <p>
                        Registered on {passkey.createdAt} • Used:{" "}
                        {passkey.lastUsedAt}
                      </p>
                    </div>
                  </div>
                </div>

                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  onClick={() => setDeleteTarget(passkey)}
                  className="size-7 p-0 text-muted-foreground hover:text-destructive"
                  aria-label={`Remove passkey ${passkey.name}`}
                >
                  <TrashIcon className="size-3.5" />
                </Button>
              </div>
            ))}
          </div>
        )}

        {/* Informational Security Callout */}
        <div className="flex items-start gap-3 border-t border-border pt-3">
          <ShieldCheckIcon className="mt-0.5 size-4 shrink-0 text-emerald-500" />
          <div className="text-xs leading-relaxed text-muted-foreground">
            The private key stays with your authenticator, whether that is a
            password manager, this device, a phone, or a security key. Tako only
            stores the public key and verifies each signature.
          </div>
        </div>
      </div>

      {/* 2FA Setup / QR Code Dialog */}
      <Dialog open={twoFactorModalOpen} onOpenChange={changeTwoFactorModal}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <QrCodeIcon className="size-4 shrink-0 text-primary" />
              <span>Two-Factor Authentication Setup</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              {totpSecret
                ? "Scan the QR code or manually enter the secret into your authenticator application."
                : "Confirm that it is you first."}
            </DialogDescription>
          </DialogHeader>

          {!totpSecret && (
            <form
              onSubmit={handleSetup2FA}
              noValidate
              className="space-y-4 py-2 text-xs"
            >
              <ProofFields
                proof={proof}
                onChange={setProof}
                withCode={withCode}
              />
              {twoFactorError && (
                <p role="alert" className="text-xs text-destructive">
                  {twoFactorError}
                </p>
              )}
              <DialogFooter className="pt-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => changeTwoFactorModal(false)}
                >
                  Cancel
                </Button>
                <Button
                  type="submit"
                  size="sm"
                  disabled={isLoadingSetup || !proofComplete}
                >
                  Continue
                </Button>
              </DialogFooter>
            </form>
          )}

          <div
            className={cn("space-y-4 py-2 text-xs", !totpSecret && "hidden")}
          >
            {/* Themed QR Code Display */}
            <div className="flex flex-col items-center justify-center border-t border-border pt-3">
              <div className="flex size-44 items-center justify-center border border-border bg-white p-2.5">
                {qrCodeUrl ? (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={qrCodeUrl}
                    alt="Two-Factor Authentication TOTP QR Code"
                    className="size-38 select-none"
                  />
                ) : (
                  <div className="flex size-38 items-center justify-center font-mono text-xs text-muted-foreground">
                    Generating QR...
                  </div>
                )}
              </div>
              <span className="mt-2.5 font-mono text-xs text-muted-foreground">
                Tako ({currentUser.email})
              </span>
            </div>

            {/* Secret Key Display */}
            <div className="space-y-1.5">
              <span className="block text-xs font-medium text-muted-foreground">
                Manual Entry Secret Key:
              </span>
              <div className="flex items-center justify-between border border-border bg-muted/30 px-3 py-2 font-mono text-xs">
                <span className="font-semibold tracking-widest text-foreground">
                  {isLoadingSetup ? "Loading secret..." : totpSecret || "—"}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  onClick={handleCopySecret}
                  className="size-7 p-0"
                  title={copiedSecret ? "Copied secret" : "Copy secret"}
                  aria-label={copiedSecret ? "Copied secret" : "Copy secret"}
                >
                  {copiedSecret ? (
                    <CheckIcon className="size-3.5 text-emerald-500" />
                  ) : (
                    <CopyIcon className="size-3.5" />
                  )}
                </Button>
              </div>
            </div>

            {/* Code Verification Input */}
            <form
              onSubmit={handleVerify2FACode}
              noValidate
              className="space-y-3 pt-2"
            >
              <Field data-invalid={Boolean(twoFactorErrors.verifyCode)}>
                <FieldLabel htmlFor="totp-verify-code" className="text-xs">
                  Verify 6-Digit Authenticator Code
                </FieldLabel>
                <Input
                  id="totp-verify-code"
                  value={verifyCode}
                  onChange={(e) => {
                    setVerifyCode(e.target.value.replace(/\D/g, "").slice(0, 6))
                    clearTwoFactorError("verifyCode")
                  }}
                  placeholder="123456"
                  maxLength={6}
                  aria-invalid={Boolean(twoFactorErrors.verifyCode)}
                  aria-describedby={
                    twoFactorErrors.verifyCode
                      ? "totp-verify-code-error"
                      : undefined
                  }
                  className="text-center font-mono text-base font-bold tracking-widest"
                />
                <FieldError id="totp-verify-code-error" className="text-xs">
                  {twoFactorErrors.verifyCode}
                </FieldError>
              </Field>

              {twoFactorError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-500"
                >
                  <WarningCircleIcon className="mt-0.5 size-3.5 shrink-0" />
                  <span>{twoFactorError}</span>
                </div>
              )}

              {verifyStatus === "success" && (
                <p className="flex items-center gap-1 text-xs font-medium text-emerald-500">
                  <CheckIcon className="size-3" />
                  <span>2FA is on</span>
                </p>
              )}

              <DialogFooter className="pt-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={isSubmitting2FA}
                  onClick={() => changeTwoFactorModal(false)}
                >
                  Close
                </Button>
                <Button
                  type="submit"
                  size="sm"
                  disabled={
                    isLoadingSetup ||
                    isSubmitting2FA ||
                    !totpSecret ||
                    verifyCode.length !== 6 ||
                    verifyStatus === "success"
                  }
                >
                  {isSubmitting2FA ? "Verifying..." : "Verify & Activate"}
                </Button>
              </DialogFooter>
            </form>
          </div>
        </DialogContent>
      </Dialog>

      {/* Disable 2FA Confirmation Modal */}
      <Dialog
        open={disable2FAModalOpen}
        onOpenChange={(open) => {
          setDisable2FAModalOpen(open)
          if (!open) {
            setDisableCode("")
            setDisablePassword("")
            setDisableError(null)
          }
        }}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <ShieldWarningIcon className="size-4 shrink-0" />
              <span>Disable Two-Factor Authentication?</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Confirm with a current 6-digit TOTP code or your account password
              to disable 2FA for{" "}
              <strong className="text-foreground">{currentUser.email}</strong>.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3 py-2 text-xs">
            <Field>
              <FieldLabel htmlFor="disable-totp-code" className="text-xs">
                6-Digit Authenticator Code
              </FieldLabel>
              <Input
                id="disable-totp-code"
                value={disableCode}
                onChange={(e) => {
                  setDisableCode(e.target.value.replace(/\D/g, "").slice(0, 6))
                  setDisableError(null)
                }}
                placeholder="123456"
                maxLength={6}
                className="font-mono text-xs tracking-widest"
              />
            </Field>

            <Field>
              <FieldLabel htmlFor="disable-totp-password" className="text-xs">
                Or Current Password
              </FieldLabel>
              <Input
                id="disable-totp-password"
                type="password"
                value={disablePassword}
                onChange={(e) => {
                  setDisablePassword(e.target.value)
                  setDisableError(null)
                }}
                placeholder="Enter current password"
                className="text-xs"
              />
            </Field>

            {disableError && (
              <div
                role="alert"
                className="flex items-start gap-2 border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-500"
              >
                <WarningCircleIcon className="mt-0.5 size-3.5 shrink-0" />
                <span>{disableError}</span>
              </div>
            )}
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isDisabling2FA}
              onClick={() => setDisable2FAModalOpen(false)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={isDisabling2FA}
              onClick={() => void handleDisable2FA()}
            >
              {isDisabling2FA ? "Disabling..." : "Disable 2FA"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Register Passkey Modal */}
      <Dialog open={addPasskeyModalOpen} onOpenChange={setAddPasskeyModalOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <FingerprintIcon className="size-4 shrink-0 text-primary" />
              <span>Register Passkey</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              Your browser offers the passkey managers and security keys
              available on this device.
            </DialogDescription>
          </DialogHeader>

          <form
            onSubmit={handleRegisterPasskey}
            noValidate
            className="space-y-4 py-2 text-xs"
          >
            <Field data-invalid={Boolean(registerError)}>
              <FieldLabel htmlFor="passkey-name" className="text-xs">
                Name
              </FieldLabel>
              <Input
                id="passkey-name"
                value={keyName}
                onChange={(e) => {
                  setKeyName(e.target.value)
                  setRegisterError(null)
                }}
                placeholder="Bitwarden"
                required
              />
            </Field>

            <ProofFields
              proof={proof}
              onChange={setProof}
              withCode={withCode}
            />

            {registerError && (
              <div
                role="alert"
                className="flex items-center gap-2 border border-destructive/20 bg-destructive/10 p-2.5 text-xs font-medium text-destructive"
              >
                <WarningCircleIcon className="size-3.5 shrink-0" />
                <span>{registerError}</span>
              </div>
            )}

            <DialogFooter className="pt-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setAddPasskeyModalOpen(false)}
                disabled={addPasskeyMutation.isPending}
              >
                Cancel
              </Button>
              <Button
                type="submit"
                size="sm"
                disabled={addPasskeyMutation.isPending || !proofComplete}
              >
                {addPasskeyMutation.isPending
                  ? "Waiting for passkey..."
                  : "Continue"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Delete Passkey Confirmation Dialog */}
      <Dialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && closeDeleteDialog()}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <TrashIcon className="size-4 shrink-0" />
              <span>Remove Passkey</span>
            </DialogTitle>
            <DialogDescription className="text-xs">
              After this, the passkey can no longer be used to sign in.
            </DialogDescription>
          </DialogHeader>

          <div className="py-2 text-xs text-muted-foreground">
            Are you sure you want to remove{" "}
            <strong className="text-foreground">{deleteTarget?.name}</strong>?
          </div>

          {removePasskeyMutation.error && (
            <p role="alert" className="text-xs text-destructive">
              {removePasskeyMutation.error.message}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={closeDeleteDialog}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={removePasskeyMutation.isPending}
              onClick={handleDeletePasskeyConfirm}
            >
              Remove Passkey
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
