/**
 * DB-IP asks for this link on every page that shows a country or network from its database. Once is
 * enough, so the dialogs of a page leave it to the page.
 */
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
