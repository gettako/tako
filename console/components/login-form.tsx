"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import {
  CheckIcon,
  CircleNotchIcon,
  CopyIcon,
  EyeIcon,
  EyeSlashIcon,
  FingerprintIcon,
  TerminalIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"
import { cn } from "cn"
import { z } from "zod"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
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
  FieldSeparator,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { copyToClipboard } from "@/lib/clipboard"
import { useZodForm } from "@/hooks/use-zod-form"

const loginSchema = z.object({
  email: z
    .string()
    .trim()
    .min(1, "Email is required.")
    .email("Enter a valid email address."),
  password: z
    .string()
    .min(1, "Password is required.")
    .min(8, "Password must be at least 8 characters."),
})

const CONTROL = "h-12 rounded-xl text-[15px] md:text-[15px]"

export function LoginForm({
  className,
  ...props
}: React.ComponentProps<"form">) {
  const router = useRouter()
  const { login, loginWithPasskey } = usePlatformData()
  const [email, setEmail] = React.useState("")
  const [password, setPassword] = React.useState("")
  const [requiresTwoFactor, setRequiresTwoFactor] = React.useState(false)
  const [totpCode, setTotpCode] = React.useState("")
  const { errors, validate, clearError } = useZodForm(loginSchema)
  const [isResetDialogOpen, setIsResetDialogOpen] = React.useState(false)
  const [isCopied, setIsCopied] = React.useState(false)
  const [isSubmitting, setIsSubmitting] = React.useState(false)
  const [formError, setFormError] = React.useState<string | null>(null)
  const [isPasskeyLoading, setIsPasskeyLoading] = React.useState(false)
  const [showPassword, setShowPassword] = React.useState(false)
  const [passkeyError, setPasskeyError] = React.useState<string | null>(null)

  const resetCommand = `tako user reset-password ${email.trim() || "<email>"}`

  const handleCopyCommand = async () => {
    if (await copyToClipboard(resetCommand)) {
      setIsCopied(true)
      setTimeout(() => setIsCopied(false), 2000)
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setFormError(null)

    if (requiresTwoFactor) {
      if (!/^\d{6}$/.test(totpCode.trim())) {
        setFormError("Enter the 6-digit authenticator code.")
        return
      }
      setIsSubmitting(true)
      try {
        const result = await login(email.trim(), password, totpCode.trim())
        if (!result.requiresTwoFactor) {
          router.push("/dashboard")
        }
      } catch (err: unknown) {
        const message =
          err instanceof Error
            ? err.message
            : "Invalid two-factor authentication code."
        setFormError(message)
      } finally {
        setIsSubmitting(false)
      }
      return
    }

    const valid = validate({ email, password })
    if (!valid) return

    setIsSubmitting(true)
    try {
      const result = await login(email.trim(), password)
      if (result.requiresTwoFactor) {
        setRequiresTwoFactor(true)
        setTotpCode("")
        return
      }
      router.push("/dashboard")
    } catch (err: unknown) {
      const message =
        err instanceof Error ? err.message : "Invalid email or password."
      setFormError(message)
    } finally {
      setIsSubmitting(false)
    }
  }

  const handlePasskeyLogin = async () => {
    setFormError(null)
    setPasskeyError(null)
    setIsPasskeyLoading(true)
    try {
      await loginWithPasskey()
      router.push("/dashboard")
    } catch (err: unknown) {
      const cancelled =
        err instanceof DOMException &&
        (err.name === "NotAllowedError" || err.name === "AbortError")
      setPasskeyError(
        cancelled
          ? "The passkey prompt was closed."
          : err instanceof Error && err.message
            ? err.message
            : "Passkey sign-in failed."
      )
    } finally {
      setIsPasskeyLoading(false)
    }
  }

  return (
    <>
      <form
        onSubmit={handleSubmit}
        noValidate
        className={cn("flex flex-col gap-6", className)}
        {...props}
      >
        <FieldGroup className="gap-4">
          <div className="flex flex-col items-center gap-1 text-center">
            <h1 className="text-2xl leading-8 font-medium">
              {requiresTwoFactor ? "Two-Factor Authentication" : "Sign in"}
            </h1>
            <p className="text-sm text-balance text-muted-foreground">
              {requiresTwoFactor
                ? "Enter the 6-digit verification code from your authenticator app"
                : "Enter your credentials to access the console"}
            </p>
          </div>

          {formError && (
            <div
              role="alert"
              className="flex items-center gap-2 border border-destructive/20 bg-destructive/10 p-3 text-xs font-medium text-destructive"
            >
              <WarningCircleIcon className="size-4 shrink-0" />
              <span>{formError}</span>
            </div>
          )}

          {requiresTwoFactor ? (
            <>
              <Field>
                <FieldLabel htmlFor="totpCode">Authenticator Code</FieldLabel>
                <Input
                  id="totpCode"
                  type="text"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  placeholder="123456"
                  maxLength={6}
                  value={totpCode}
                  onChange={(e) => {
                    setTotpCode(e.target.value.replace(/\D/g, "").slice(0, 6))
                    setFormError(null)
                  }}
                  className={cn(
                    CONTROL,
                    "text-center font-mono text-base tracking-widest"
                  )}
                  required
                />
              </Field>
              <Field className="gap-2">
                <Button
                  type="submit"
                  disabled={isSubmitting || totpCode.length !== 6}
                  className={cn(CONTROL, "w-full")}
                >
                  {isSubmitting ? (
                    <>
                      <CircleNotchIcon className="mr-2 size-4 animate-spin" />
                      Verifying...
                    </>
                  ) : (
                    "Verify and sign in"
                  )}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={isSubmitting}
                  onClick={() => {
                    setRequiresTwoFactor(false)
                    setTotpCode("")
                    setFormError(null)
                  }}
                  className="w-full text-xs text-muted-foreground"
                >
                  Back to email & password
                </Button>
              </Field>
            </>
          ) : (
            <>
              <Field data-invalid={Boolean(errors.email)}>
                <FieldLabel htmlFor="email">Email</FieldLabel>
                <Input
                  id="email"
                  type="email"
                  autoComplete="email"
                  className={cn(CONTROL, "px-4")}
                  placeholder="foo@example.com"
                  value={email}
                  onChange={(e) => {
                    setEmail(e.target.value)
                    clearError("email")
                    setFormError(null)
                  }}
                  aria-invalid={Boolean(errors.email)}
                  aria-describedby={
                    errors.email ? "login-email-error" : undefined
                  }
                  required
                />
                <FieldError id="login-email-error" className="text-xs">
                  {errors.email}
                </FieldError>
              </Field>
              <Field data-invalid={Boolean(errors.password)}>
                <div className="flex items-center">
                  <FieldLabel htmlFor="password">Password</FieldLabel>
                  <button
                    type="button"
                    onClick={() => setIsResetDialogOpen(true)}
                    className="ml-auto text-sm text-muted-foreground underline-offset-4 hover:text-foreground hover:underline focus-visible:outline-none"
                  >
                    Forgot your password?
                  </button>
                </div>
                <div className="relative">
                  <Input
                    id="password"
                    type={showPassword ? "text" : "password"}
                    autoComplete="current-password"
                    className={cn(CONTROL, "pr-12 pl-4")}
                    value={password}
                    onChange={(e) => {
                      setPassword(e.target.value)
                      clearError("password")
                      setFormError(null)
                    }}
                    aria-invalid={Boolean(errors.password)}
                    aria-describedby={
                      errors.password ? "login-password-error" : undefined
                    }
                    required
                  />
                  <button
                    type="button"
                    aria-label={
                      showPassword ? "Hide password" : "Show password"
                    }
                    onClick={() => setShowPassword((shown) => !shown)}
                    className="absolute inset-y-0 right-0 flex w-12 items-center justify-center text-muted-foreground hover:text-foreground"
                  >
                    {showPassword ? (
                      <EyeSlashIcon className="size-4" />
                    ) : (
                      <EyeIcon className="size-4" />
                    )}
                  </button>
                </div>
                <FieldError id="login-password-error" className="text-xs">
                  {errors.password}
                </FieldError>
              </Field>
              <Field>
                <Button
                  type="submit"
                  disabled={isSubmitting}
                  className={cn(CONTROL, "w-full")}
                >
                  {isSubmitting ? (
                    <>
                      <CircleNotchIcon className="mr-2 size-4 animate-spin" />
                      Signing in...
                    </>
                  ) : (
                    "Sign in"
                  )}
                </Button>
              </Field>
              <FieldSeparator className="*:data-[slot=field-separator-content]:bg-[var(--tk-panel-frame)]">
                Or continue with
              </FieldSeparator>
              <Field>
                <Button
                  variant="outline"
                  type="button"
                  onClick={handlePasskeyLogin}
                  disabled={isSubmitting || isPasskeyLoading}
                  className={cn(CONTROL, "w-full")}
                >
                  {isPasskeyLoading ? (
                    <CircleNotchIcon className="mr-2 size-4 animate-spin" />
                  ) : (
                    <FingerprintIcon className="mr-2 size-4" />
                  )}
                  Sign in with Passkey
                </Button>
                {passkeyError && (
                  <p
                    role="alert"
                    className="mt-1 text-center text-xs text-destructive"
                  >
                    {passkeyError}
                  </p>
                )}
              </Field>
            </>
          )}
        </FieldGroup>
      </form>

      {/* Password Reset Modal via Server Command */}
      <Dialog open={isResetDialogOpen} onOpenChange={setIsResetDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <TerminalIcon className="size-4 shrink-0 text-primary" />
              <span>Reset Password via Server</span>
            </DialogTitle>
            <DialogDescription className="text-left text-sm text-muted-foreground">
              Passwords are reset on the master, so you need access to that
              server.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            <p className="text-xs font-medium text-muted-foreground">
              Run the following command on your server host:
            </p>

            <div className="relative flex items-center justify-between gap-3 border border-border bg-muted/30 p-3.5 font-mono text-xs text-foreground dark:bg-muted/15">
              <span className="overflow-x-auto pr-2 font-mono text-[13px] select-all">
                {resetCommand}
              </span>
              <Button
                type="button"
                size="sm"
                variant="secondary"
                onClick={handleCopyCommand}
                className="h-8 shrink-0 gap-1.5 px-3 text-xs"
                title={isCopied ? "Command copied" : "Copy command"}
                aria-label={isCopied ? "Command copied" : "Copy command"}
              >
                {isCopied ? (
                  <>
                    <CheckIcon className="size-3.5 text-primary" />
                    <span>Copied</span>
                  </>
                ) : (
                  <>
                    <CopyIcon className="size-3.5" />
                    <span>Copy</span>
                  </>
                )}
              </Button>
            </div>

            <div className="space-y-1.5 bg-muted/60 p-3 text-xs text-muted-foreground">
              <p className="font-medium text-foreground">Instructions:</p>
              <ol className="list-inside list-decimal space-y-1">
                <li>Open an SSH session to the master.</li>
                <li>Execute the command above.</li>
                <li>Follow the console prompt to set a new password.</li>
              </ol>
            </div>
          </div>

          <DialogFooter className="mt-2">
            <DialogClose render={<Button variant="outline" size="sm" />}>
              Close
            </DialogClose>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
