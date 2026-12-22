import type { Filter } from './types.ts'

export function emptyFilter(overrides?: Partial<Filter>): Filter {
  return {
    query: '',
    delisted: false,
    mine: false,
    countries: [],
    categories: [],
    tags: [],
    ...overrides,
  }
}
