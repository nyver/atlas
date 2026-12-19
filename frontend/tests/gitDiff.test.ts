import { describe, expect, it } from 'vitest'
import { parseUnifiedDiff } from '../src/features/git/diff'

describe('Разбор unified diff коммита', () => {
  it('распознаёт переименование без изменения содержимого', () => {
    const diff = [
      'diff --git a/1ggg/Технические требования.md b/1ggg/2/Технические требования.md',
      'similarity index 100%',
      'rename from 1ggg/Технические требования.md',
      'rename to 1ggg/2/Технические требования.md',
      '',
    ].join('\n')
    const parsed = parseUnifiedDiff(diff)
    expect(parsed.raw).toBe(false)
    expect(parsed.files).toHaveLength(1)
    expect(parsed.files[0]).toMatchObject({
      status: 'renamed',
      oldPath: '1ggg/Технические требования.md',
      path: '1ggg/2/Технические требования.md',
      similarity: 100,
      additions: 0,
      deletions: 0,
      hunks: [],
      binary: false,
    })
  })

  it('разбирает несколько hunk и считает строки с номерами', () => {
    const diff = [
      'diff --git a/note.md b/note.md',
      'index 1111111..2222222 100644',
      '--- a/note.md',
      '+++ b/note.md',
      '@@ -1,3 +1,4 @@',
      ' line1',
      '-old line',
      '+new line',
      '+extra',
      ' line3',
      '@@ -10,2 +11,2 @@',
      ' a',
      '-b',
      '+c',
      '',
    ].join('\n')
    const parsed = parseUnifiedDiff(diff)
    expect(parsed.raw).toBe(false)
    const file = parsed.files[0]!
    expect(file.status).toBe('modified')
    expect(file.path).toBe('note.md')
    expect(file.additions).toBe(3)
    expect(file.deletions).toBe(2)
    expect(file.hunks).toHaveLength(2)
    expect(file.hunks[0]?.header).toBe('@@ -1,3 +1,4 @@')
    expect(file.hunks[0]?.oldStart).toBe(1)
    expect(file.hunks[0]?.oldCount).toBe(3)
    expect(file.hunks[0]?.newStart).toBe(1)
    expect(file.hunks[0]?.newCount).toBe(4)
    expect(file.hunks[0]?.lines.slice(0, 5)).toEqual([
      { kind: 'context', oldLine: 1, newLine: 1, text: 'line1' },
      { kind: 'del', oldLine: 2, newLine: null, text: 'old line' },
      { kind: 'add', oldLine: null, newLine: 2, text: 'new line' },
      { kind: 'add', oldLine: null, newLine: 3, text: 'extra' },
      { kind: 'context', oldLine: 3, newLine: 4, text: 'line3' },
    ])
    expect(file.hunks[1]?.lines).toEqual([
      { kind: 'context', oldLine: 10, newLine: 11, text: 'a' },
      { kind: 'del', oldLine: 11, newLine: null, text: 'b' },
      { kind: 'add', oldLine: null, newLine: 12, text: 'c' },
    ])
  })

  it('распознаёт новые, удалённые, двоичные файлы и файлы с пробелами', () => {
    const diff = [
      'diff --git a/new.md b/new.md',
      'new file mode 100644',
      'index 0000000..e69de29',
      '--- /dev/null',
      '+++ b/new.md',
      '@@ -0,0 +1,2 @@',
      '+one',
      '+two',
      'diff --git a/old.md b/old.md',
      'deleted file mode 100644',
      'index e69de29..0000000',
      '--- a/old.md',
      '+++ /dev/null',
      '@@ -1,1 +0,0 @@',
      '-old',
      'diff --git a/pic.png b/pic.png',
      'index 1111111..2222222 100644',
      'Binary files a/pic.png and b/pic.png differ',
      'diff --git a/my file.md b/my file.md',
      '--- a/my file.md',
      '+++ b/my file.md',
      '@@ -1 +1 @@',
      '-before',
      '+after',
      '',
    ].join('\n')
    const parsed = parseUnifiedDiff(diff)
    expect(parsed.raw).toBe(false)
    expect(parsed.files.map(file => [file.status, file.path])).toEqual([
      ['added', 'new.md'],
      ['deleted', 'old.md'],
      ['modified', 'pic.png'],
      ['modified', 'my file.md'],
    ])
    expect(parsed.files[0]).toMatchObject({ additions: 2, deletions: 0 })
    expect(parsed.files[1]).toMatchObject({ additions: 0, deletions: 1 })
    expect(parsed.files[2]).toMatchObject({ binary: true, additions: 0, deletions: 0 })
    expect(parsed.files[3]).toMatchObject({ additions: 1, deletions: 1 })
  })

  it('возвращает raw для неразобранного diff', () => {
    expect(parseUnifiedDiff('+selected file')).toEqual({ files: [], raw: true })
    expect(parseUnifiedDiff('')).toEqual({ files: [], raw: true })
  })
})
