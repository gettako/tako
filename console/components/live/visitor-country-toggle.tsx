"use client"

import { Globe } from "lucide-react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { usePlatformData } from "@/context/platform-data-context"
import {
  getVisitorCountryStatus,
  setVisitorCountry,
} from "@/services/monitoring.service"
import { cn } from "@/lib/utils"
import { USER_ROLE } from "@/types/platform"

export const visitorCountryKey = ["visitor-country"] as const

export function useVisitorCountryStatus() {
  return useQuery({
    queryKey: visitorCountryKey,
    queryFn: getVisitorCountryStatus,
    staleTime: 30_000,
  })
}

/**
 * Switches the origin of requests on the map from "the node" to "the visitor's
 * country". Off by default. Hidden when the server has no country database.
 */
export function VisitorCountryToggle() {
  const { currentUser } = usePlatformData()
  const queryClient = useQueryClient()
  const status = useVisitorCountryStatus()
  const mutation = useMutation({
    mutationFn: setVisitorCountry,
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: visitorCountryKey }),
  })

  const canChange =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER
  if (!status.data?.available || !canChange) return null
  const on = status.data.enabled

  return (
    <Button
      size="sm"
      variant={on ? "secondary" : "outline"}
      aria-pressed={on}
      disabled={mutation.isPending}
      onClick={() => mutation.mutate(!on)}
      className={cn(
        "h-8 gap-1 px-2 text-xs font-medium sm:px-2.5",
        on && "border-primary/50 bg-primary/10 font-semibold text-primary"
      )}
      title={
        on
          ? "Visitor countries are shown. Click to turn off."
          : "Show the country each request came from. Looked up on the server from a local database; addresses are not stored."
      }
    >
      <Globe className="size-3.5" />
      <span className="hidden md:inline">Visitor countries</span>
    </Button>
  )
}
