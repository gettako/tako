"use client"

import * as React from "react"

import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"

export const NO_PROOF = { password: "", code: "" }

export function ProofFields(props: {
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
