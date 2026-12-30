"use client"

import * as React from "react"

export const PAGE_SIZE = 50

/** The page of a list. It starts at 1 again when `list` names another list. */
export function usePageNumber(list = ""): [number, (page: number) => void] {
  const [page, setPage] = React.useState(1)
  const [shown, setShown] = React.useState(list)
  if (list !== shown) {
    setShown(list)
    setPage(1)
  }
  return [list === shown ? page : 1, setPage]
}

/** Reads one entry more than a page shows, which tells whether an older page exists. */
export async function readPage<T>(
  page: number,
  read: (limit: number, offset: number) => Promise<T[]>
): Promise<{ items: T[]; hasOlder: boolean }> {
  const items = await read(PAGE_SIZE + 1, (page - 1) * PAGE_SIZE)
  return {
    items: items.slice(0, PAGE_SIZE),
    hasOlder: items.length > PAGE_SIZE,
  }
}
