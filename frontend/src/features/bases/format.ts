export interface BaseValue {
  kind: string
  text?: string
  items?: BaseValue[]
  code?: string
  message?: string
}

export interface BaseLiteral { kind: string; text: string }
export interface BaseCondition { field: string; op: string; value: BaseLiteral }
export interface BaseColumnDefinition { field?: string; formula?: string; name?: string; label?: string }
export interface BaseOrder { key: string; desc?: boolean }
export interface BaseTotal { func: string; key?: string; star?: boolean }
export interface BaseView { type: string; field?: string }
export interface BaseDefinition {
  from: string
  where?: BaseCondition[]
  select: BaseColumnDefinition[]
  groupBy?: string
  orderBy?: BaseOrder[]
  totals?: BaseTotal[]
  view: BaseView
}
export interface BaseOutputRow {
  fileId?: string
  path: string
  title: string
  revision: string
  values: BaseValue[]
  group?: BaseValue
}
export interface BaseColumnMeta {
  key: string
  label: string
  computed: boolean
  editable: boolean
}
export interface BaseDiagnostic { path: string; key?: string; code: string; message: string }
export interface BaseTotalResult {
  func: string
  key?: string
  star?: boolean
  value: BaseValue
  partial?: boolean
  skipped?: number
}
export interface BaseGroup {
  value: BaseValue
  key: string
  rows: BaseOutputRow[]
  count: number
  totals?: BaseTotalResult[]
  hasMore?: boolean
  nextOffset?: number
}
export interface BaseKanbanColumn {
  key: string
  value: BaseValue
  title: string
  rows: BaseOutputRow[]
  count: number
  hasMore?: boolean
  nextOffset?: number
  nextCursor?: string
}
export interface BaseCalendarDay { date: string; rows: BaseOutputRow[] }
export interface BaseCalendarNoDate { row: BaseOutputRow; value: BaseValue; invalid?: boolean; reason?: string }
export interface BaseCalendarPage {
  month: string
  days: BaseCalendarDay[]
  hasMore?: boolean
  nextOffset?: number
  monthCount: number
  noDate: BaseCalendarNoDate[]
  noDateCount: number
  noDateHasMore?: boolean
  noDateNextOffset?: number
  noDateComplete?: boolean
  nextCursor?: string
  noDateNextCursor?: string
}
export interface BasePageResponse {
  view: BaseView
  columns: BaseColumnMeta[]
  rows: BaseOutputRow[]
  groups?: BaseGroup[]
  totals?: BaseTotalResult[]
  diagnostics: BaseDiagnostic[]
  issueCount: number
  totalRows: number
  hasMore?: boolean
  nextOffset?: number
  nextCursor?: string
  kanban?: BaseKanbanColumn[]
  calendar?: BaseCalendarPage
  target?: string
  cursorKind?: string
  generation: number
  partial: boolean
}
export interface BaseParseResponse {
  definition: BaseDefinition
  text: string
  columns: BaseColumnMeta[]
  view: BaseView
}
export interface BaseSaveReceipt {
  fileId: string
  revision: string
  editSeq?: number
  indexState?: string
  path?: string
  autoCommit?: { status: string; oid?: string; staged?: boolean }
}

export type BaseValueAlias = BaseValue
export type BaseRow = BaseOutputRow
export type BaseColumn = BaseColumnMeta

export function valueText(value: BaseValue | undefined): string {
  if (!value) return ''
  switch (value.kind) {
    case 'null':
    case '':
      return ''
    case 'error':
      return value.message || value.code || 'Ошибка значения'
    case 'list':
      return (value.items ?? []).map(item => valueText(item)).join(', ')
    default:
      return value.text ?? ''
  }
}

export function scalarText(value: BaseValue | undefined): string {
  if (!value || value.kind === 'null' || value.kind === 'list' || value.kind === 'error') return ''
  return value.text ?? ''
}

export function isErrorValue(value: BaseValue | undefined): boolean {
  return value?.kind === 'error'
}

export function isScalarValue(value: BaseValue | undefined): boolean {
  if (!value) return false
  return ['string', 'number', 'boolean', 'date'].includes(value.kind)
}

export function canEditCell(column: BaseColumn | undefined, value: BaseValue | undefined, row: BaseRow): boolean {
  if (!column || !column.editable || column.computed) return false
  if (!row.fileId) return false
  if (!value || value.kind === 'null') return true
  return isScalarValue(value)
}

export function editableKind(value: BaseValue | undefined): 'string' | 'number' | 'boolean' | 'date' {
  if (value && ['string', 'number', 'boolean', 'date'].includes(value.kind)) {
    return value.kind as 'string' | 'number' | 'boolean' | 'date'
  }
  return 'string'
}

export function validateCellValue(kind: string, value: string): string {
  switch (kind) {
    case 'number': {
      const text = value.trim()
      if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(text)) {
        return 'Введите конечное число, например 42000.'
      }
      return ''
    }
    case 'boolean':
      return /^(?:true|false)$/i.test(value.trim()) ? '' : 'Введите true или false.'
    case 'date': {
      const text = value.trim()
      const match = text.match(/^(\d{4})-(\d{2})-(\d{2})$/)
      if (!match) return 'Введите дату в формате ГГГГ-ММ-ДД.'
      const year = Number(match[1])
      const month = Number(match[2])
      const day = Number(match[3])
      if (year < 1 || year > 9999 || month < 1 || month > 12) return 'Введите корректную календарную дату.'
      const date = new Date(Date.UTC(year, month - 1, day))
      if (date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) {
        return 'Введите корректную календарную дату.'
      }
      return ''
    }
    default:
      return ''
  }
}

export function formatTotalLabel(total: { func: string; key?: string; star?: boolean }): string {
  return total.func + '(' + (total.star ? '*' : (total.key ?? '')) + ')'
}

export function formatGroupLabel(value: BaseValue | undefined): string {
  if (!value || value.kind === 'null' || value.kind === '' || value.kind === 'error') return 'Без значения'
  const text = valueText(value)
  return text === '' ? 'Без значения' : text
}

export function errorDescription(code: string | undefined): string {
  switch (code) {
    case 'INVALID_DATE': return 'Некорректная дата'
    case 'NOT_DATE': return 'Не дата'
    case 'SOURCE_ERROR': return 'Ошибка исходного значения'
    case 'unsupported_object': return 'Вложенный объект не поддерживается'
    case 'unsupported_type': return 'Тип значения не поддерживается'
    case 'non_finite_number': return 'Бесконечное число не поддерживается'
    case 'DIVISION_BY_ZERO': return 'Деление на ноль'
    case 'MISSING_VALUE': return 'Значение отсутствует'
    case 'NOT_NUMBER': return 'Значение не число'
    case 'NUMBER_LIMIT': return 'Число слишком велико'
    default: return code || 'Некорректное значение'
  }
}

export function validMonth(month: string): boolean {
  return /^\d{4}-(0[1-9]|1[0-2])$/.test(month)
}

export function addMonth(month: string, delta: number): string {
  if (!validMonth(month)) return month
  const year = Number(month.slice(0, 4))
  const monthNumber = Number(month.slice(5, 7))
  const total = year * 12 + (monthNumber - 1) + delta
  const nextYear = Math.floor(total / 12)
  const nextMonth = total - nextYear * 12 + 1
  return String(nextYear).padStart(4, '0') + '-' + String(nextMonth).padStart(2, '0')
}

const monthNames = ['Январь', 'Февраль', 'Март', 'Апрель', 'Май', 'Июнь', 'Июль', 'Август', 'Сентябрь', 'Октябрь', 'Ноябрь', 'Декабрь']

export function monthLabel(month: string): string {
  if (!validMonth(month)) return month || 'Календарь'
  return monthNames[Number(month.slice(5, 7)) - 1] + ' ' + month.slice(0, 4)
}

export function monthDays(month: string): { date: string; day: number; leading: number }[] {
  if (!validMonth(month)) return []
  const year = Number(month.slice(0, 4))
  const monthNumber = Number(month.slice(5, 7))
  const first = new Date(Date.UTC(year, monthNumber - 1, 1))
  const leading = (first.getUTCDay() + 6) % 7
  const total = new Date(Date.UTC(year, monthNumber, 0)).getUTCDate()
  const result: { date: string; day: number; leading: number }[] = []
  for (let day = 1; day <= total; day++) {
    result.push({
      date: month + '-' + String(day).padStart(2, '0'),
      day,
      leading: day === 1 ? leading : 0,
    })
  }
  return result
}
