export type InsertKind = 'heading' | 'task' | 'quote' | 'table' | 'code' | 'toc'

export interface InsertCommand {
  id: InsertKind
  title: string
  keywords: string
}

export const INSERT_COMMANDS: readonly InsertCommand[] = [
  { id: 'heading', title: 'Заголовок', keywords: 'заголовок heading h1 title' },
  { id: 'task', title: 'Список задач', keywords: 'список задач task todo чекбокс checkbox' },
  { id: 'quote', title: 'Цитата', keywords: 'цитата quote blockquote' },
  { id: 'table', title: 'Таблица', keywords: 'таблица table' },
  { id: 'code', title: 'Блок кода', keywords: 'блок кода code fence' },
  { id: 'toc', title: 'Оглавление', keywords: 'оглавление содержание toc' },
]

function normalize(value: string) {
  return value.toLocaleLowerCase('ru-RU').replace(/ё/g, 'е')
}

export function filterInsertCommands(query: string): InsertCommand[] {
  const needle = normalize(query.trim())
  if (!needle) return [...INSERT_COMMANDS]
  return INSERT_COMMANDS.filter(command =>
    normalize([command.id, command.title, command.keywords].join(' ')).includes(needle))
}
