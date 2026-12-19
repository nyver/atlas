import { describe, expect, it, vi } from 'vitest'
import type { vault } from '../src/bridge'
import { createDropController, dropInvalidReason, joinDropPath } from '../src/features/explorer/treeDrag'

const node = (id: string, path: string, kind = 'directory'): vault.Node => ({
  id, name: path.split('/').at(-1) ?? path, path, kind, readOnly: false,
}) as vault.Node

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

const previewResult = (source: vault.Node, target: vault.Node, linkCount: number): vault.MovePreview => ({
  nodeId: source.id, targetDirId: target.id, linkCount,
}) as vault.MovePreview

describe('Перетаскивание в дереве', () => {
  it('проверяет допустимость цели и занятое имя локально', () => {
    const folder = node('d1', 'Папка')
    const file = node('f1', 'Дерево/a.md', 'note')
    const target = node('d2', 'Цель')
    const occupied = new Set(['цель/папка'])
    expect(dropInvalidReason(folder, target, occupied)).toBe('occupied')
    expect(dropInvalidReason(folder, node('d3', 'Папка/sub'), new Set())).toBe('own-subtree')
    expect(dropInvalidReason(file, node('d4', 'Дерево'), new Set())).toBe('same-parent')
    expect(dropInvalidReason(file, node('f2', 'Цель/other.md', 'note'), new Set())).toBe('not-directory')
    expect(dropInvalidReason(file, target, new Set())).toBe('')
    expect(joinDropPath('.', 'Заметка.md')).toBe('Заметка.md')
    expect(joinDropPath('Цель', 'Заметка.md')).toBe('Цель/Заметка.md')
  })

  it('показывает предпросмотр ссылок и выполняет перемещение при сбросе', async () => {
    const folder = node('d1', 'Папка')
    const target = node('d2', 'Цель')
    const preview = vi.fn(async (source: vault.Node, destination: vault.Node) => previewResult(source, destination, 3))
    const move = vi.fn(async () => true)
    const drop = createDropController({
      preview, move, invalidReason: () => '', describeError: error => String(error),
    })
    drop.start(folder)
    await drop.hover(target)
    expect(drop.state.status).toBe('valid')
    expect(drop.state.targetId).toBe('d2')
    expect(drop.state.targetPath).toBe('Цель')
    expect(drop.state.linkCount).toBe(3)
    expect(preview).toHaveBeenCalledTimes(1)
    expect(await drop.drop(target)).toBe(true)
    expect(move).toHaveBeenCalledWith(folder, 'd2')
  })

  it('помечает недопустимую цель и не перемещает объект при сбросе', async () => {
    const folder = node('d1', 'Папка')
    const child = node('d2', 'Папка/sub')
    const preview = vi.fn()
    const move = vi.fn(async () => true)
    const drop = createDropController({
      preview,
      move,
      invalidReason: (source, target) => dropInvalidReason(source, target, new Set()),
      describeError: error => String(error),
    })
    drop.start(folder)
    await drop.hover(child)
    expect(drop.state.status).toBe('invalid')
    expect(drop.state.reason).toBe('own-subtree')
    expect(preview).not.toHaveBeenCalled()
    expect(await drop.drop(child)).toBe(false)
    expect(move).not.toHaveBeenCalled()
  })

  it('отменяет устаревший предпросмотр при смене цели', async () => {
    const folder = node('d1', 'Папка')
    const targetA = node('d2', 'Цель')
    const targetB = node('d3', 'Архив')
    const first = deferred<vault.MovePreview>()
    const second = deferred<vault.MovePreview>()
    const signals: AbortSignal[] = []
    const preview = vi.fn((source: vault.Node, target: vault.Node, signal: AbortSignal) => {
      signals.push(signal)
      return target.id === 'd2' ? first.promise : second.promise
    })
    const drop = createDropController({
      preview, move: vi.fn(async () => true), invalidReason: () => '', describeError: error => String(error),
    })
    drop.start(folder)
    const hoverA = drop.hover(targetA)
    const hoverB = drop.hover(targetB)
    expect(preview).toHaveBeenCalledTimes(2)
    expect(signals[0].aborted).toBe(true)
    expect(signals[1].aborted).toBe(false)
    second.resolve(previewResult(folder, targetB, 2))
    await hoverB
    expect(drop.state.targetId).toBe('d3')
    expect(drop.state.linkCount).toBe(2)
    first.resolve(previewResult(folder, targetA, 99))
    await hoverA
    expect(drop.state.targetId).toBe('d3')
    expect(drop.state.linkCount).toBe(2)
  })

  it('Escape отменяет жест и игнорирует поздний ответ предпросмотра', async () => {
    const folder = node('d1', 'Папка')
    const target = node('d2', 'Цель')
    const pending = deferred<vault.MovePreview>()
    let signal: AbortSignal | undefined
    const preview = vi.fn((_source: vault.Node, _target: vault.Node, current: AbortSignal) => {
      signal = current
      return pending.promise
    })
    const move = vi.fn(async () => true)
    const drop = createDropController({
      preview, move, invalidReason: () => '', describeError: error => String(error),
    })
    drop.start(folder)
    const hovered = drop.hover(target)
    expect(drop.state.status).toBe('loading')
    drop.cancel()
    expect(drop.state.sourceId).toBe('')
    expect(drop.state.status).toBe('idle')
    expect(signal?.aborted).toBe(true)
    pending.resolve(previewResult(folder, target, 5))
    await hovered
    expect(drop.state.status).toBe('idle')
    expect(move).not.toHaveBeenCalled()
  })

  it('дедуплицирует повторный запрос предпросмотра для той же цели', async () => {
    const folder = node('d1', 'Папка')
    const target = node('d2', 'Цель')
    const pending = deferred<vault.MovePreview>()
    const preview = vi.fn(() => pending.promise)
    const drop = createDropController({
      preview, move: vi.fn(async () => true), invalidReason: () => '', describeError: error => String(error),
    })
    drop.start(folder)
    const first = drop.hover(target)
    const second = drop.hover(target)
    expect(preview).toHaveBeenCalledTimes(1)
    pending.resolve(previewResult(folder, target, 1))
    await Promise.all([first, second])
    expect(drop.state.status).toBe('valid')
    expect(drop.state.linkCount).toBe(1)
  })

  it('превращает отказ предпросмотра в недопустимую цель', async () => {
    const folder = node('d1', 'Папка')
    const target = node('d2', 'Цель')
    const preview = vi.fn(async () => { throw new Error('Имя занято') })
    const move = vi.fn(async () => true)
    const drop = createDropController({
      preview, move, invalidReason: () => '', describeError: error => (error instanceof Error ? error.message : ''),
    })
    drop.start(folder)
    await drop.hover(target)
    expect(drop.state.status).toBe('invalid')
    expect(drop.state.reason).toBe('preview')
    expect(drop.state.message).toBe('Имя занято')
    expect(await drop.drop(target)).toBe(false)
    expect(move).not.toHaveBeenCalled()
  })
})
