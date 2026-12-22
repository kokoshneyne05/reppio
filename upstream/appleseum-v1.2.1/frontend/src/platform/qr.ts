import { renderSVG } from 'uqr'

export function renderQrSvgDataUrl(text: string): string {
  if (!text) return ''
  const svg = renderSVG(text, {
    ecc: 'L',
    border: 2,
    pixelSize: 8,
    whiteColor: '#ffffff',
    blackColor: '#000000',
  })
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
}
