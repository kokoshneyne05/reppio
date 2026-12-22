import type { TagColor } from './types.ts'

export const storeTagColors: readonly TagColor[] = [
  'blue',
  'purple',
  'green',
  'amber',
  'red',
  'gray',
]

export function normalizeTagColor(color?: string): TagColor {
  return storeTagColors.includes(color as TagColor) ? (color as TagColor) : 'blue'
}

export function tagColorClass(color?: string): string {
  return `tag-${normalizeTagColor(color)}`
}
