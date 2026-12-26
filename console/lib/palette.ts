import { STORAGE_KEYS } from "@/lib/api"

/** The page and card colors of each palette, for its preview. The themes themselves are in globals.css. */
export const PALETTES = [
  {
    id: "night",
    name: "Paper and Night",
    light: {
      page: "#ffffff",
      card: "#ffffff",
      line: "#d6dde6",
      accent: "#1d293d",
    },
    dark: {
      page: "#111a2c",
      card: "#111a2c",
      line: "#2b3750",
      accent: "#f1f5f9",
    },
  },
  {
    id: "madako",
    name: "Cream and Madako",
    light: {
      page: "#f3eee9",
      card: "#ffffff",
      line: "#dccfc8",
      accent: "#4a2420",
    },
    dark: {
      page: "#2b1714",
      card: "#3a221d",
      line: "#5a3b33",
      accent: "#f4e7e1",
    },
  },
] as const

export type PaletteId = (typeof PALETTES)[number]["id"]

/** Runs before the first paint, so a saved palette does not flash the default one. */
export const PALETTE_SCRIPT = `try{if(localStorage.getItem("${STORAGE_KEYS.PALETTE}")==="madako")document.documentElement.dataset.palette="madako"}catch{}`

export function currentPalette(): PaletteId {
  return document.documentElement.dataset.palette === "madako"
    ? "madako"
    : "night"
}

export function setPalette(id: PaletteId) {
  if (id === "night") delete document.documentElement.dataset.palette
  else document.documentElement.dataset.palette = id
  try {
    window.localStorage.setItem(STORAGE_KEYS.PALETTE, id)
  } catch {
    // Without storage the choice lasts until the next reload.
  }
}
