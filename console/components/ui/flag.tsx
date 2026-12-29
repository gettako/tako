import Image from "next/image"
import { GlobeIcon } from "@phosphor-icons/react"

import { UNKNOWN_FLAG } from "@/lib/adapters"
import { cn } from "@/lib/utils"

interface FlagProps {
  src: string
  alt: string
  width: number
  height: number
  className?: string
  title?: string
}

export function Flag({ src, alt, width, height, className, title }: FlagProps) {
  if (src === UNKNOWN_FLAG) {
    return (
      <GlobeIcon
        aria-hidden="true"
        className={cn("w-auto shrink-0 text-muted-foreground", className)}
      />
    )
  }
  return (
    <Image
      src={src}
      alt={alt}
      title={title ?? alt}
      width={width}
      height={height}
      unoptimized
      className={cn("w-auto shrink-0", className)}
      style={{ maxHeight: height ? `${height}px` : undefined }}
    />
  )
}
