import { Flag } from "@/components/ui/flag"
import { countryFlag, countryName } from "@/lib/adapters"
import type { FuguEvent } from "@/services/fugu.service"

/** The country and the network of an address, as far as the server knows them. */
export function SourcePlace({
  place: { country, asn, asOwner },
}: {
  place: Pick<FuguEvent, "country" | "asn" | "asOwner">
}) {
  if (!country && !asn) return null
  return (
    <p className="flex flex-wrap items-center gap-x-2 text-sm text-foreground">
      {country && (
        <>
          <Flag src={countryFlag(country)} alt="" width={18} height={12} />
          <span>{countryName(country)}</span>
        </>
      )}
      {asn && (
        <span className="wrap-anywhere text-muted-foreground">
          AS{asn} {asOwner}
        </span>
      )}
    </p>
  )
}

export function Section({
  title,
  watermark,
  children,
}: {
  title: string
  /** Shown behind the text. */
  watermark?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <section className="relative space-y-3 border-t border-border pt-4 text-sm">
      {watermark}
      <h3 className="relative font-medium text-foreground">{title}</h3>
      <dl className="relative space-y-3 sm:space-y-2">{children}</dl>
    </section>
  )
}
