import { useSearchParams } from "next/navigation"

/**
 * A tab kept in the address, so that reload, shared links, Back and Forward keep it. The first of
 * `values` is the default: it leaves no parameter, and unknown values fall back to it. Choosing a
 * value drops the `nested` parameter, which belonged to the tab before.
 */
export function useUrlParam<T extends string>(
  name: string,
  values: readonly T[],
  nested?: string
) {
  // Unlike a popstate listener this also follows links inside the console.
  const param = useSearchParams().get(name)?.toLowerCase()
  const value = values.find((v) => v === param) ?? values[0]

  const select = (next: T) => {
    const url = new URL(window.location.href)
    if (next === values[0]) url.searchParams.delete(name)
    else url.searchParams.set(name, next)
    if (nested) url.searchParams.delete(nested)
    if (url.href !== window.location.href) {
      window.history.pushState(null, "", url)
    }
  }

  return [value, select] as const
}
