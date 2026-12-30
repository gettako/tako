import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { cn } from "@/lib/utils"

export function AttackLabel({
  label,
  className,
}: {
  label: string | undefined
  className?: string
}) {
  if (!label) return null
  if (/^CVE-\d+-\d+$/.test(label)) {
    return (
      <a
        className={cn(
          "underline underline-offset-4 hover:text-primary",
          className
        )}
        href={`https://www.cve.org/CVERecord?id=${label}`}
        target="_blank"
        rel="noopener noreferrer"
      >
        {label}
      </a>
    )
  }
  if (label === "Virtual patch") {
    return (
      <Tooltip>
        <TooltipTrigger
          type="button"
          className={cn(
            "cursor-help text-left underline decoration-dotted underline-offset-4",
            className
          )}
        >
          {label}
        </TooltipTrigger>
        <TooltipContent>
          A rule for a known vulnerability in a specific application.
        </TooltipContent>
      </Tooltip>
    )
  }
  return <span className={className}>{label}</span>
}
