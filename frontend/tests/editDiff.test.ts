import { describe, expect, it } from 'vitest'
import { diffLines } from '../src/features/assistant/editDiff'

describe('Разбор построчного diff', () => {
  it('классифицирует строки unified diff', () => {
    const diff = '--- a/Заметки/А.md\n+++ b/Заметки/А.md\n@@ -1,3 +1,3 @@\n контекст\n-старая строка\n+новая строка\n'
    expect(diffLines(diff)).toEqual([
      { kind: 'header', text: '--- a/Заметки/А.md' },
      { kind: 'header', text: '+++ b/Заметки/А.md' },
      { kind: 'hunk', text: '@@ -1,3 +1,3 @@' },
      { kind: 'ctx', text: ' контекст' },
      { kind: 'del', text: '-старая строка' },
      { kind: 'add', text: '+новая строка' },
    ])
  })

  it('пустой diff не даёт строк', () => {
    expect(diffLines('')).toEqual([])
  })
})
