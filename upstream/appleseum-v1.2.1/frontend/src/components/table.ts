import type { PageAction } from '../api/pagination.ts'

export interface TableColumn {
  key: string
  label: string
  sortable?: boolean
  class?: string
  title?: string
}

export interface TableSelection {
  checked: boolean
  partial: boolean
  disabled?: boolean
}

export interface TablePagination {
  size: number
  total?: number
  first?: boolean
  previous?: boolean
  next?: boolean
  disabled?: boolean
  pending?: PageAction | ''
}

export interface IssueRow {
  id: string
  name: string
  icon: string
  tone: 'danger' | 'warning'
  reason: string
}
