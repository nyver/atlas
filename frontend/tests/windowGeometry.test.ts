import { describe, expect, it } from 'vitest'
import { defaultWindowGeometry, normalizeWindowGeometry } from '../src/features/workspace/windowGeometry'

describe('Восстановление геометрии отдельного окна', () => {
  it('переносит окно на основную область, если монитор отключён', () => {
    const primary = { x: 0, y: 0, width: 1920, height: 1080, primary: true }
    const moved = normalizeWindowGeometry({ x: 2200, y: 120, width: 900, height: 700 }, [primary])
    expect(moved.x).toBeGreaterThanOrEqual(0)
    expect(moved.y).toBeGreaterThanOrEqual(0)
    expect(moved.x + moved.width).toBeLessThanOrEqual(1920)
    expect(moved.y + moved.height).toBeLessThanOrEqual(1080)
    expect(moved.width).toBe(900)
    expect(moved.height).toBe(700)
  })

  it('сохраняет окно на доступном втором мониторе и подрезает частично видимое', () => {
    const screens = [
      { x: 0, y: 0, width: 1920, height: 1080, primary: true },
      { x: 1920, y: 0, width: 2560, height: 1440 },
    ]
    const kept = normalizeWindowGeometry({ x: 2100, y: 100, width: 1000, height: 800 }, screens)
    expect(kept).toMatchObject({ x: 2100, y: 100, width: 1000, height: 800 })
    const clamped = normalizeWindowGeometry({ x: 2800, y: 100, width: 1500, height: 1300 }, screens)
    expect(clamped.x + clamped.width).toBeLessThanOrEqual(4480)
    expect(clamped.y + clamped.height).toBeLessThanOrEqual(1440)
  })

  it('подстраивает размер под другой масштаб и логические размеры экрана', () => {
    const scaled = [{ x: 0, y: 0, width: 1024, height: 640, scale: 1.5, primary: true }]
    const fitted = normalizeWindowGeometry({ x: 300, y: 200, width: 1600, height: 1000 }, scaled)
    expect(fitted.width).toBeLessThanOrEqual(1024)
    expect(fitted.height).toBeLessThanOrEqual(640)
    expect(fitted.x).toBeGreaterThanOrEqual(0)
    expect(fitted.y).toBeGreaterThanOrEqual(0)
    expect(fitted.x + fitted.width).toBeLessThanOrEqual(1024)
    expect(fitted.y + fitted.height).toBeLessThanOrEqual(640)
  })

  it('исправляет некорректные размеры и строит геометрию по умолчанию', () => {
    const screen = [{ x: 0, y: 0, width: 1366, height: 768, primary: true }]
    expect(normalizeWindowGeometry({ x: -99999, y: 99999, width: 10, height: -5 }, screen))
      .toMatchObject({ x: 40, y: 40, width: 320, height: 200 })
    const fallback = defaultWindowGeometry(screen)
    expect(fallback.width).toBeLessThanOrEqual(1286)
    expect(fallback.height).toBeLessThanOrEqual(688)
    expect(fallback.x + fallback.width).toBeLessThanOrEqual(1366)
    expect(fallback.y + fallback.height).toBeLessThanOrEqual(768)
  })
})
