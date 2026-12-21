/** Largest square that fits the image, centred. */
export function squareCrop(width: number, height: number) {
  const size = Math.min(width, height)
  return {
    sx: Math.floor((width - size) / 2),
    sy: Math.floor((height - size) / 2),
    size,
  }
}

/** A stable hue from a user id, so a person keeps the same colour everywhere. */
export function avatarHue(id: string): number {
  let hash = 0
  for (let i = 0; i < id.length; i++) {
    hash = (hash * 31 + id.charCodeAt(i)) >>> 0
  }
  return hash % 360
}

export const AVATAR_SIZE = 256

/** Crops the centre square, scales it to 256x256 and encodes it as JPEG, in the browser. */
export async function imageToAvatarBlob(file: File): Promise<Blob> {
  const bitmap = await createImageBitmap(file)
  try {
    const { sx, sy, size } = squareCrop(bitmap.width, bitmap.height)
    const canvas = document.createElement("canvas")
    canvas.width = AVATAR_SIZE
    canvas.height = AVATAR_SIZE
    const ctx = canvas.getContext("2d")
    if (!ctx) throw new Error("Your browser cannot process images")
    ctx.fillStyle = "#fff"
    ctx.fillRect(0, 0, AVATAR_SIZE, AVATAR_SIZE)
    ctx.drawImage(bitmap, sx, sy, size, size, 0, 0, AVATAR_SIZE, AVATAR_SIZE)
    const blob = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob(resolve, "image/jpeg", 0.85)
    )
    if (!blob) throw new Error("Could not encode the image")
    return blob
  } finally {
    bitmap.close()
  }
}
