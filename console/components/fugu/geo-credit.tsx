/** DB-IP asks for this link on every page that shows a country or network from its database. */
export function GeoCredit() {
  return (
    <a
      href="https://db-ip.com"
      target="_blank"
      rel="noopener noreferrer"
      className="text-xs text-muted-foreground no-underline hover:underline"
    >
      IP geolocation by DB-IP
    </a>
  )
}
