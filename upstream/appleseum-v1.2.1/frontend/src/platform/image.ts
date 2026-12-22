const defaultMaxIconDim = 256

export interface EncodedIcon {
  blob: Blob
  dataUrl: string
}

async function readAsDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        resolve(reader.result)
        return
      }
      reject(new Error('invalid image'))
    }
    reader.onerror = () => reject(new Error('invalid image'))
    reader.readAsDataURL(file)
  })
}

async function decodeWithImageElement(file: File): Promise<HTMLImageElement> {
  const src = await readAsDataUrl(file)
  const img = new Image()
  await new Promise<void>((resolve, reject) => {
    img.onload = () => resolve()
    img.onerror = () => reject(new Error('invalid image'))
    img.src = src
  })
  return img
}

function drawBoundedPngCanvas(
  source: CanvasImageSource,
  width0: number,
  height0: number,
  maxDim: number,
): HTMLCanvasElement {
  const scale = Math.min(1, maxDim / Math.max(width0 || maxDim, height0 || maxDim))
  const width = Math.max(1, Math.round((width0 || maxDim) * scale))
  const height = Math.max(1, Math.round((height0 || maxDim) * scale))
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas 2d unavailable')
  ctx.drawImage(source, 0, 0, width, height)
  return canvas
}

// Encodes an image file as a bounded-dimension PNG blob and data URL (CSP blocks blob: URLs).
export async function encodeIconPng(file: File, maxDim = defaultMaxIconDim): Promise<EncodedIcon> {
  let canvas: HTMLCanvasElement
  if (typeof createImageBitmap === 'function') {
    const bitmap = await createImageBitmap(file)
    try {
      canvas = drawBoundedPngCanvas(bitmap, bitmap.width, bitmap.height, maxDim)
    } finally {
      bitmap.close()
    }
  } else {
    const img = await decodeWithImageElement(file)
    canvas = drawBoundedPngCanvas(img, img.naturalWidth, img.naturalHeight, maxDim)
  }
  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'))
  if (!blob) throw new Error('png encode failed')
  return { blob, dataUrl: canvas.toDataURL('image/png') }
}
