import { describe, expect, it } from 'vitest'
import { formatCommitMessage } from '../src/features/git/commitMessage'

const at = new Date(2026, 11, 18, 18, 29, 5)

describe('Шаблон сообщения коммита', () => {
  it('подставляет дату и время по умолчанию', () => {
    expect(formatCommitMessage('{date} {time}', at)).toBe('2026-12-18 18:29:05')
  })

  it('поддерживает file, path и экранирование скобок', () => {
    expect(formatCommitMessage('{file} — {date}', at, 'Папка/Заметка.md')).toBe('Заметка.md — 2026-12-18')
    expect(formatCommitMessage('{path}', at, 'Папка/Заметка.md')).toBe('Папка/Заметка.md')
    expect(formatCommitMessage('{{{date}}}', at)).toBe('{2026-12-18}')
    expect(formatCommitMessage('{{file}}', at, 'Папка/Заметка.md')).toBe('{file}')
  })

  it('обрабатывает путь без выбранного файла и обратные слеши', () => {
    expect(formatCommitMessage('{file} - {date}', at)).toBe(' - 2026-12-18')
    expect(formatCommitMessage('{path}', at, 'Папка\\Заметка.md')).toBe('Папка/Заметка.md')
  })

  it('возвращает дату и время при недопустимом или пустом шаблоне', () => {
    expect(formatCommitMessage('{bad}', at)).toBe('2026-12-18 18:29:05')
    expect(formatCommitMessage('{date', at)).toBe('2026-12-18 18:29:05')
    expect(formatCommitMessage('   ', at)).toBe('2026-12-18 18:29:05')
  })
})
