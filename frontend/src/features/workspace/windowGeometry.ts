export interface WindowGeometry {
  x: number
  y: number
  width: number
  height: number
  maximized?: boolean
}

export interface ScreenArea {
  x?: number
  y?: number
  width: number
  height: number
  primary?: boolean
  current?: boolean
  scale?: number
}

const MIN_WIDTH = 320
const MIN_HEIGHT = 200
const MIN_VISIBLE_WIDTH = 80
const MIN_VISIBLE_HEIGHT = 60

function finiteInt(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? Math.round(value) : fallback
}

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value))
}

export function sanitizeWindowGeometry(input: Partial<WindowGeometry> | undefined, fallback?: ScreenArea): WindowGeometry {
  const fallbackWidth = fallback && fallback.width >= MIN_WIDTH ? Math.min(960, fallback.width) : 960
  const fallbackHeight = fallback && fallback.height >= MIN_HEIGHT ? Math.min(760, fallback.height) : 760
  const width = clamp(finiteInt(input?.width, fallbackWidth), MIN_WIDTH, 16384)
  const height = clamp(finiteInt(input?.height, fallbackHeight), MIN_HEIGHT, 16384)
  return {
    x: clamp(finiteInt(input?.x, 0), -32768, 32768),
    y: clamp(finiteInt(input?.y, 0), -32768, 32768),
    width,
    height,
    maximized: input?.maximized === true,
  }
}

export function normalizeWindowGeometry(
  input: Partial<WindowGeometry> | undefined,
  screens: readonly ScreenArea[] = [],
): WindowGeometry {
  const validScreens: (ScreenArea & { x: number; y: number; width: number; height: number })[] = []
  for (const screen of screens) {
    const width = finiteInt(screen.width, 0)
    const height = finiteInt(screen.height, 0)
    if (width < MIN_WIDTH || height < MIN_HEIGHT) continue
    validScreens.push({
      ...screen,
      x: finiteInt(screen.x, 0), y: finiteInt(screen.y, 0),
      width, height,
    })
  }
  let geometry = sanitizeWindowGeometry(input, validScreens.find(screen => screen.primary) ?? validScreens[0])
  if (!validScreens.length) {
    return { ...geometry, x: Math.max(0, geometry.x), y: Math.max(0, geometry.y) }
  }
  let target: ScreenArea & { x: number; y: number; width: number; height: number } | undefined
  let bestArea = 0
  for (const screen of validScreens) {
    const overlapWidth = Math.min(geometry.x + geometry.width, screen.x + screen.width) - Math.max(geometry.x, screen.x)
    const overlapHeight = Math.min(geometry.y + geometry.height, screen.y + screen.height) - Math.max(geometry.y, screen.y)
    if (overlapWidth >= MIN_VISIBLE_WIDTH && overlapHeight >= MIN_VISIBLE_HEIGHT) {
      const area = overlapWidth * overlapHeight
      if (!target || area > bestArea) {
        target = screen
        bestArea = area
      }
    }
  }
  if (!target) {
    // The monitor that held the window is gone or the geometry is invalid:
    // move the visible part onto the primary/current available monitor.
    target = validScreens.find(screen => screen.primary) ?? validScreens.find(screen => screen.current) ?? validScreens[0]!
    geometry = {
      ...geometry,
      x: target.x + Math.min(40, Math.max(0, target.width - MIN_WIDTH)),
      y: target.y + Math.min(40, Math.max(0, target.height - MIN_HEIGHT)),
    }
  }
  geometry = {
    ...geometry,
    width: Math.min(Math.max(MIN_WIDTH, geometry.width), Math.max(MIN_WIDTH, target.width)),
    height: Math.min(Math.max(MIN_HEIGHT, geometry.height), Math.max(MIN_HEIGHT, target.height)),
  }
  geometry.x = clamp(geometry.x, target.x, target.x + Math.max(0, target.width - geometry.width))
  geometry.y = clamp(geometry.y, target.y, target.y + Math.max(0, target.height - geometry.height))
  return geometry
}

export function defaultWindowGeometry(screens: readonly ScreenArea[] = []): WindowGeometry {
  const valid = screens.filter(screen => screen.width >= MIN_WIDTH && screen.height >= MIN_HEIGHT)
  const target = valid.find(screen => screen.primary) ?? valid.find(screen => screen.current) ?? valid[0]
  if (!target) return { x: 80, y: 80, width: 960, height: 760 }
  const x = finiteInt(target.x, 0)
  const y = finiteInt(target.y, 0)
  const width = Math.max(MIN_WIDTH, Math.min(960, Math.round(target.width) - 80))
  const height = Math.max(MIN_HEIGHT, Math.min(760, Math.round(target.height) - 80))
  return normalizeWindowGeometry({ x: x + 40, y: y + 40, width, height }, screens)
}
