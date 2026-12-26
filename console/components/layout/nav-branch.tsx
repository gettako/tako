const GAP = 4

/**
 * The line from the title of a group to its active item, with the curl of an arm in the logo. The
 * items around it have one height and a gap of 4px.
 */
export function NavBranch({
  index,
  itemHeight,
}: {
  index: number
  itemHeight: number
}) {
  if (index < 0) return null
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute top-0 left-3.5 w-2.5 rounded-bl-lg border-b-2 border-l-2 border-[var(--tk-branch)]"
      style={{ height: index * (itemHeight + GAP) + itemHeight / 2 + 1 }}
    />
  )
}
