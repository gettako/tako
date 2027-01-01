"use client"

import * as React from "react"
import Link from "next/link"
import { useRouter, useSearchParams } from "next/navigation"
import {
  CheckCircleIcon,
  CircleNotchIcon,
  UserPlusIcon,
  WarningCircleIcon,
} from "@phosphor-icons/react"
import { z } from "zod"

import { Button } from "@/components/ui/button"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { TakoLogo } from "@/components/ui/tako-logo"
import { apiPost } from "@/lib/api"
import { newPasswordSchema } from "@/lib/validation"
import { useZodForm } from "@/hooks/use-zod-form"

const acceptInviteSchema = z.object({
  token: z.string().trim().min(1, "Invitation token is required."),
  name: z.string().trim().min(2, "Name must be at least 2 characters."),
  email: z
    .string()
    .trim()
    .min(1, "Email is required.")
    .email("Enter a valid email address."),
  password: newPasswordSchema,
})

function getHashToken(): string | null {
  if (typeof window === "undefined") return null
  return new URLSearchParams(window.location.hash.slice(1)).get("token")
}

function InviteFormContent() {
  const router = useRouter()
  // Older links have the token in the query, which the access log keeps. (#665)
  const queryToken = useSearchParams().get("token") || ""

  const [token, setToken] = React.useState(() => getHashToken() || queryToken)
  const [name, setName] = React.useState("")
  const [email, setEmail] = React.useState("")
  const [password, setPassword] = React.useState("")
  const [isSubmitting, setIsSubmitting] = React.useState(false)
  const [errorMsg, setErrorMsg] = React.useState<string | null>(null)
  const [isSuccess, setIsSuccess] = React.useState(false)

  const { errors, validate, clearError } = useZodForm(acceptInviteSchema)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErrorMsg(null)

    const valid = validate({ token, name, email, password })
    if (!valid) return

    setIsSubmitting(true)
    try {
      await apiPost("/auth/invite/accept", {
        token: token.trim(),
        name: name.trim(),
        email: email.trim(),
        password,
      })

      setIsSuccess(true)
      setTimeout(() => {
        router.push("/dashboard")
      }, 1000)
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : "Failed to accept invitation"
      setErrorMsg(msg)
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-12 sm:px-6 lg:px-8">
      <div className="w-full max-w-md space-y-6">
        <div className="flex flex-col items-center space-y-2 text-center">
          <div className="flex size-12 items-center justify-center text-primary">
            <TakoLogo className="size-9" />
          </div>
          <h1 className="text-xl leading-7 font-bold text-foreground">
            Accept invitation
          </h1>
          <p className="text-sm text-muted-foreground">
            Join this Tako cluster.
          </p>
        </div>

        <div className="tk-enter border border-border bg-card p-6">
          {isSuccess ? (
            <div className="flex flex-col items-center space-y-3 py-4 text-center">
              <CheckCircleIcon className="size-10 animate-in text-emerald-500 duration-240 slide-in-from-bottom-1" />
              <p className="text-sm font-semibold text-foreground">
                Invitation accepted
              </p>
              <p className="text-xs text-muted-foreground">
                Redirecting to your cluster dashboard...
              </p>
            </div>
          ) : (
            <form onSubmit={handleSubmit} noValidate className="space-y-4">
              {errorMsg && (
                <div className="flex items-center gap-2 border border-destructive/20 bg-destructive/10 p-3 text-xs font-medium text-destructive">
                  <WarningCircleIcon className="size-4 shrink-0" />
                  <span>{errorMsg}</span>
                </div>
              )}

              <FieldGroup className="gap-3.5">
                <Field data-invalid={Boolean(errors.token)}>
                  <FieldLabel htmlFor="token">Invite token</FieldLabel>
                  <Input
                    id="token"
                    type="text"
                    value={token}
                    onChange={(e) => {
                      setToken(e.target.value)
                      clearError("token")
                      setErrorMsg(null)
                    }}
                    placeholder="tok_..."
                    required
                  />
                  <FieldError className="text-xs">{errors.token}</FieldError>
                </Field>

                <Field data-invalid={Boolean(errors.name)}>
                  <FieldLabel htmlFor="name">Full name</FieldLabel>
                  <Input
                    id="name"
                    type="text"
                    value={name}
                    onChange={(e) => {
                      setName(e.target.value)
                      clearError("name")
                      setErrorMsg(null)
                    }}
                    placeholder="Alex Rivera"
                    required
                  />
                  <FieldError className="text-xs">{errors.name}</FieldError>
                </Field>

                <Field data-invalid={Boolean(errors.email)}>
                  <FieldLabel htmlFor="email">Email address</FieldLabel>
                  <Input
                    id="email"
                    type="email"
                    value={email}
                    onChange={(e) => {
                      setEmail(e.target.value)
                      clearError("email")
                      setErrorMsg(null)
                    }}
                    placeholder="you@example.com"
                    required
                  />
                  <FieldError className="text-xs">{errors.email}</FieldError>
                </Field>

                <Field data-invalid={Boolean(errors.password)}>
                  <FieldLabel htmlFor="password">Password</FieldLabel>
                  <Input
                    id="password"
                    type="password"
                    value={password}
                    onChange={(e) => {
                      setPassword(e.target.value)
                      clearError("password")
                      setErrorMsg(null)
                    }}
                    placeholder="At least 10 characters"
                    required
                  />
                  <FieldError className="text-xs">{errors.password}</FieldError>
                </Field>

                <Button
                  type="submit"
                  disabled={isSubmitting}
                  className="mt-2 w-full"
                >
                  {isSubmitting ? (
                    <>
                      <CircleNotchIcon className="animate-spin" />
                      <span>Creating Account...</span>
                    </>
                  ) : (
                    <>
                      <UserPlusIcon />
                      <span>Accept Invitation</span>
                    </>
                  )}
                </Button>
              </FieldGroup>
            </form>
          )}
        </div>

        <div className="text-center text-xs text-muted-foreground">
          Already registered?{" "}
          <Link
            href="/login"
            className="font-medium text-primary underline-offset-4 hover:underline"
          >
            Sign In to Existing Account
          </Link>
        </div>
      </div>
    </div>
  )
}

export default function InvitePage() {
  return (
    <React.Suspense
      fallback={
        <div className="flex h-screen items-center justify-center text-xs text-muted-foreground">
          Loading invitation...
        </div>
      }
    >
      <InviteFormContent />
    </React.Suspense>
  )
}
