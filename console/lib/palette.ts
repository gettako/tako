import { STORAGE_KEYS } from "@/lib/api"

/** The page and card colors of each palette, for its preview. The first one is the default, in globals.css; the others are in app/themes. */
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
  {
    id: "slate",
    name: "Slate",
    light: {
      page: "#edf0f3",
      card: "#ffffff",
      line: "#dfe3e8",
      accent: "#1d293d",
    },
    dark: {
      page: "#111a2c",
      card: "#1a2438",
      line: "#2b3750",
      accent: "#cad5e2",
    },
  },
] as const

export type PaletteId = (typeof PALETTES)[number]["id"]

/** Runs before the first paint, so a saved palette does not flash the default one. */
export const PALETTE_SCRIPT = `try{const p=localStorage.getItem("${STORAGE_KEYS.PALETTE}");if(${JSON.stringify(PALETTES.map((p) => p.id))}.includes(p))document.documentElement.dataset.palette=p}catch{}`

export function currentPalette(): PaletteId {
  const id = document.documentElement.dataset.palette
  return PALETTES.find((palette) => palette.id === id)?.id ?? PALETTES[0].id
}

export function setPalette(id: PaletteId) {
  document.documentElement.dataset.palette = id
  try {
    window.localStorage.setItem(STORAGE_KEYS.PALETTE, id)
  } catch {
    // Without storage the choice lasts until the next reload.
  }
}
