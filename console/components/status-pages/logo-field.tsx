"use client"

import * as React from "react"
import { UploadSimpleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"

const MAX_BYTES = 256 * 1024

const readBase64 = (file: File) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(",")[1] ?? "")
    reader.onerror = () => reject(new Error("The logo could not be read"))
    reader.readAsDataURL(file)
  })

/** What to show for a logo: the new one, or the stored one unless it is removed. */
export const logoSource = (chosen: string | undefined, stored: string) =>
  chosen ? `data:;base64,${chosen}` : chosen === undefined ? stored : ""

/** Chooses a logo in base64. An empty text removes it. */
export function LogoField({
  src,
  fallback = "",
  onChange,
}: {
  src: string
  /** The logo of the main brand, which shows without an own one. */
  fallback?: string
  onChange: (logo: string) => void
}) {
  const [error, setError] = React.useState("")
  const fileRef = React.useRef<HTMLInputElement>(null)
  const shown = src || fallback

  const upload = async (file?: File) => {
    if (fileRef.current) fileRef.current.value = ""
    if (!file) return
    if (file.size > MAX_BYTES) {
      setError("The logo must be at most 256 KB")
      return
    }
    try {
      onChange(await readBase64(file))
      setError("")
    } catch (error) {
      setError((error as Error).message)
    }
  }

  return (
    <div className="space-y-2">
      <p className="text-xs font-medium text-foreground">Logo</p>
      <div className="flex flex-wrap items-center gap-2">
        {shown && (
          // eslint-disable-next-line @next/next/no-img-element
          <img
            src={shown}
            alt={src ? "The chosen logo" : "The logo of the main brand"}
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
          onClick={() => fileRef.current?.click()}
        >
          <UploadSimpleIcon />
          Upload Logo
        </Button>
        {src && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => onChange("")}
          >
            Remove Logo
          </Button>
        )}
      </div>
      {!src && fallback && (
        <p className="text-xs text-muted-foreground">From the main brand</p>
      )}
      {error && (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      )}
    </div>
  )
}
