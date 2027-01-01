"use client"

import * as React from "react"
import Link from "next/link"
import { XIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import { useTakoPro } from "@/hooks/use-tako-pro"
import { STORAGE_KEYS } from "@/lib/api"
import { isAdminRole } from "@/lib/roles"

/** Tells an admin without Tako Pro about its reports, until they close the line. */
export function ReportHint() {
  const isAdmin = isAdminRole(usePlatformData().currentUser.role)
  const pro = useTakoPro().data
  const [isClosed, setIsClosed] = React.useState(
    () =>
      typeof window !== "undefined" &&
      window.localStorage.getItem(STORAGE_KEYS.REPORT_HINT) === "hidden"
  )
  if (!isAdmin || !pro?.available || pro.installed || isClosed) return null

  return (
    <div className="flex items-center justify-between gap-3 text-xs text-muted-foreground">
      <p>
        Need this as a report for a client?{" "}
        <Link
          href="/settings#tako-pro"
          className="tk-hit whitespace-nowrap text-foreground underline underline-offset-4"
        >
          Tako Pro
        </Link>{" "}
        makes one every week and month.
      </p>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="max-sm:size-11"
        title="Hide"
        aria-label="Hide the line about reports"
        onClick={() => {
          window.localStorage.setItem(STORAGE_KEYS.REPORT_HINT, "hidden")
          setIsClosed(true)
        }}
      >
        <XIcon />
      </Button>
    </div>
  )
}
