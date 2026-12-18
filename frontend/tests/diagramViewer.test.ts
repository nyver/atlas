import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useDiagramViewerStore, ZOOM_MAX, ZOOM_MIN } from '../src/features/preview/diagramViewer'
import type { PreviewPicture } from '../src/features/preview/diagramCache'

vi.mock('../src/bridge', () => ({
  explanation: (reason: unknown) => reason instanceof Error ? reason.message : 'Операцию не удалось завершить.',
}))

const picture = (width: number, height: number): PreviewPicture => ({ url: 'data:image/png;base64,AAAA', width, height })

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

async function flush() {
  await Promise.resolve()
  await Promise.resolve()
  await Promise.resolve()
}

describe('Полноэкранный просмотрщик диаграмм', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('принимает только проверенный payload с data:-изображением', () => {
    const store = useDiagramViewerStore()
    for (const payload of [
      null, 'диаграмма', {}, { label: 'Схема', picture: undefined },
      { label: 'Схема', picture: { url: 'https://example.test/x.png', width: 10, height: 10 } },
      { label: 'Схема', picture: { url: 'data:image/png;base64,AAAA', width: 0, height: 10 } },
      { label: 'Схема', picture: { url: 'data:image/png;base64,AAAA', width: 10.5, height: 10 } },
      { label: 'Схема', picture: picture(10, 10), rerender: 'не функция' },
    ]) {
      store.open(payload)
      expect(store.view).toBeUndefined()
    }
    store.open({ label: 'Схема', picture: picture(800, 600) })
    expect(store.view?.label).toBe('Схема')
    expect(store.view?.picture.width).toBe(800)
  })

  it('подгоняет диаграмму под окно без искажения пропорций и центрирует', () => {
    const store = useDiagramViewerStore()
    store.open({ label: 'Схема', picture: picture(800, 600) })
    store.fit(400, 500)
    expect(store.zoom).toBeCloseTo(0.5)
    expect(store.tx).toBeCloseTo(0)
    expect(store.ty).toBeCloseTo(100)
    store.actualSize(400, 500)
    expect(store.zoom).toBe(1)
    expect(store.tx).toBeCloseTo(-200)
    expect(store.ty).toBeCloseTo(-50)
  })

  it('сохраняет точку под курсором при зуме и ограничивает масштаб', () => {
    const store = useDiagramViewerStore()
    store.open({ label: 'Схема', picture: picture(800, 600) })
    store.fit(1000, 800)
    const cx = 300
    const cy = 200
    const contentX = (cx - store.tx) / store.zoom
    const contentY = (cy - store.ty) / store.zoom
    store.zoomAt(1.25, cx, cy)
    expect(store.tx + store.zoom * contentX).toBeCloseTo(cx)
    expect(store.ty + store.zoom * contentY).toBeCloseTo(cy)
    for (let i = 0; i < 40; i++) store.zoomAt(1.25, cx, cy)
    expect(store.zoom).toBe(ZOOM_MAX)
    for (let i = 0; i < 60; i++) store.zoomAt(0.8, cx, cy)
    expect(store.zoom).toBe(ZOOM_MIN)
    const txBefore = store.tx
    const tyBefore = store.ty
    store.pan(15, -20)
    expect(store.tx).toBeCloseTo(txBefore + 15)
    expect(store.ty).toBeCloseTo(tyBefore - 20)
  })

  it('сбрасывает масштаб и положение при каждом открытии', () => {
    const store = useDiagramViewerStore()
    store.open({ label: 'A', picture: picture(800, 600) })
    store.fit(400, 500)
    store.zoomAt(1.25, 100, 100)
    store.pan(30, 40)
    store.close()
    expect(store.view).toBeUndefined()
    expect(store.zoom).toBe(1)
    expect(store.tx).toBe(0)
    expect(store.ty).toBe(0)
    store.open({ label: 'B', picture: picture(1600, 400) })
    expect(store.zoom).toBe(1)
    expect(store.tx).toBe(0)
    expect(store.ty).toBe(0)
    store.fit(400, 500)
    expect(store.zoom).toBeCloseTo(0.25)
    expect(store.ty).toBeCloseTo(200)
  })

  it('перерендеривает с дебаунсом и отбрасывает устаревший ответ при зуме во время рендера', async () => {
    const store = useDiagramViewerStore()
    const first = deferred<PreviewPicture>()
    const second = deferred<PreviewPicture>()
    const rerender = vi.fn()
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise)
    store.open({ label: 'Схема', picture: picture(800, 600), rerender })
    store.fit(800, 600)
    store.zoomAt(1.25, 0, 0)
    vi.advanceTimersByTime(299)
    expect(rerender).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(rerender).toHaveBeenCalledTimes(1)
    expect(rerender.mock.calls[0][0]).toBeCloseTo(1.25)
    store.zoomAt(1.25, 0, 0)
    vi.advanceTimersByTime(300)
    expect(rerender).toHaveBeenCalledTimes(2)
    expect(rerender.mock.calls[1][0]).toBeCloseTo(1.5625)
    expect((rerender.mock.calls[0][1] as AbortSignal).aborted).toBe(true)
    const txBefore = store.tx
    first.resolve(picture(1000, 750))
    await flush()
    expect(store.view?.picture.width).toBe(800)
    second.resolve(picture(1250, 938))
    await flush()
    expect(store.view?.picture.width).toBe(1250)
    expect(store.zoom).toBeCloseTo(1)
    expect(store.tx).toBe(txBefore)
    expect(store.rendering).toBe(false)
    expect(store.renderIssue).toBe('')
  })

  it('сбой перерендера сохраняет картинку и позволяет повторить', async () => {
    const store = useDiagramViewerStore()
    const rerender = vi.fn()
      .mockImplementationOnce(() => Promise.reject(new Error('Движок недоступен.')))
      .mockImplementationOnce(() => Promise.resolve(picture(1600, 1200)))
    store.open({ label: 'Схема', picture: picture(800, 600), rerender })
    store.fit(800, 600)
    store.zoomAt(2, 0, 0)
    vi.advanceTimersByTime(300)
    await flush()
    expect(store.view?.picture.width).toBe(800)
    expect(store.zoom).toBe(2)
    expect(store.renderIssue).toBe('Движок недоступен.')
    expect(store.rendering).toBe(false)
    store.retry()
    await flush()
    expect(store.view?.picture.width).toBe(1600)
    expect(store.zoom).toBeCloseTo(1)
    expect(store.renderIssue).toBe('')
  })

  it('закрытие отменяет задачу и отбрасывает запоздалый результат', async () => {
    const store = useDiagramViewerStore()
    const pending = deferred<PreviewPicture>()
    const rerender = vi.fn().mockImplementation(() => pending.promise)
    store.open({ label: 'Схема', picture: picture(800, 600), rerender })
    store.fit(800, 600)
    store.zoomAt(2, 0, 0)
    vi.advanceTimersByTime(300)
    const signal = rerender.mock.calls[0][1] as AbortSignal
    expect(signal.aborted).toBe(false)
    store.close()
    expect(signal.aborted).toBe(true)
    pending.resolve(picture(1600, 1200))
    await flush()
    expect(store.view).toBeUndefined()
    expect(store.rendering).toBe(false)
  })

  it('понижение масштаба не запускает перерендер', () => {
    const store = useDiagramViewerStore()
    const rerender = vi.fn()
    store.open({ label: 'Схема', picture: picture(800, 600), rerender })
    store.fit(800, 600)
    store.zoomAt(0.8, 0, 0)
    store.zoomAt(0.8, 0, 0)
    vi.advanceTimersByTime(600)
    expect(rerender).not.toHaveBeenCalled()
  })
})