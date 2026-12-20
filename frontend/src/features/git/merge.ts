import type { gitversion } from '../../bridge'

export function mergeStatusLabel(status: string): string {
  switch (status) {
    case 'modified': return 'Изменён'
    case 'added': return 'Добавлен'
    case 'deleted': return 'Удалён'
    case 'add-add': return 'Добавлен в обеих версиях'
    case 'modify-delete': return 'Изменён локально, удалён удалённо'
    case 'delete-modify': return 'Удалён локально, изменён удалённо'
    case 'binary': return 'Двоичный конфликт'
    default: return status
  }
}

export function mergeSideLabel(side: string): string {
  if (side === 'local') return 'Локально'
  if (side === 'remote') return 'Удалённо'
  return side
}

export function formatBytes(size: number): string {
  if (!Number.isFinite(size) || size < 0) return '0 Б'
  if (size < 1024) return `${Math.trunc(size)} Б`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} КБ`
  return `${(size / (1024 * 1024)).toFixed(1)} МБ`
}

export function mergeConflictCount(plan: Pick<gitversion.MergePlan, 'files'>): number {
  return plan.files.reduce((total, file) => total + file.blocks.length, 0)
}

export function mergeResolvedCount(plan: Pick<gitversion.MergePlan, 'files'>): number {
  return plan.files.reduce((total, file) => total + file.blocks.filter(block => block.choice !== '').length, 0)
}

export function relationLabel(relation: string): string {
  switch (relation) {
    case 'equal': return 'Ветки совпадают'
    case 'ahead': return 'Локальная ветка опережает удалённую'
    case 'behind': return 'Удалённая ветка опережает локальную'
    case 'diverged': return 'Ветки разошлись'
    default: return relation
  }
}

export function diagnosisCategoryLabel(category: string): string {
  switch (category) {
    case 'ok': return 'Доступ подтверждён'
    case 'tls_certificate': return 'Ошибка сертификата TLS'
    case 'tls_hostname': return 'Не совпадает имя хоста'
    case 'ssh_host_key': return 'Ключ хоста SSH не подтверждён'
    case 'credentials': return 'Учётные данные отклонены'
    case 'access': return 'Нет доступа'
    case 'network': return 'Сеть недоступна'
    case 'timeout': return 'Тайм-аут'
    case 'unknown': return 'Причина не определена'
    default: return category
  }
}

export function transportLabel(transport: string): string {
  switch (transport) {
    case 'https': return 'HTTPS'
    case 'http': return 'HTTP'
    case 'ssh': return 'SSH'
    case 'local': return 'Локальный репозиторий'
    case 'git': return 'git://'
    case 'unknown': return 'Неизвестный транспорт'
    default: return transport
  }
}
