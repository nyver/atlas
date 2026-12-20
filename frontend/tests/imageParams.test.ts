/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import {
  applyImageParams, scanImageOccurrences,
} from '../src/features/editor/imageParams'

interface Fixture {
  read: {
    name: string; source: string; count: number; index: number; width: number; caption: string
    target: string; label: string; wiki: boolean
  }[]
  apply: { name: string; source: string; index: number; width: number; caption: string; expected: string }[]
}

const fixture = JSON.parse(readFileSync(new URL('../../tests/fixtures/image_params_cases.json', import.meta.url), 'utf8')) as Fixture

describe('image parameter markers', () => {
  for (const test of fixture.read) {
    it('reads ' + test.name, () => {
      const occurrences = scanImageOccurrences(test.source)
      expect(occurrences).toHaveLength(test.count)
      if (!test.count) return
      const occurrence = occurrences[test.index]!
      expect(occurrence.width).toBe(test.width)
      expect(occurrence.caption).toBe(test.caption)
      expect(occurrence.targetRaw).toBe(test.target)
      expect(occurrence.labelRaw).toBe(test.label)
      expect(occurrence.wiki).toBe(test.wiki)
    })
  }
  for (const test of fixture.apply) {
    it('applies ' + test.name, () => {
      const occurrences = scanImageOccurrences(test.source)
      const occurrence = occurrences[test.index]!
      const change = applyImageParams(test.source, occurrence, { width: test.width, caption: test.caption })
      const result = test.source.slice(0, change.start) + change.replacement + test.source.slice(change.end)
      expect(result).toBe(test.expected)
    })
  }

  it('rejects an occurrence whose marker changed after scanning', () => {
    const source = '![План](plan.png)<!--atlas-image {"width":480}-->'
    const changed = '![План](plan.png)<!--atlas-image {"width":320}-->'
    const occurrence = scanImageOccurrences(source)[0]!
    expect(() => applyImageParams(changed, occurrence, { width: 600 })).toThrow(/изменилась/)
  })

  it('rejects unsafe or fractional widths from the form', () => {
    const source = '![План](plan.png)<!--atlas-image {"width":480}-->'
    const occurrence = scanImageOccurrences(source)[0]!
    expect(() => applyImageParams(source, occurrence, { width: 0.5 })).toThrow(/Ширина/)
    expect(() => applyImageParams(source, occurrence, { width: 1201 })).toThrow(/Ширина/)
    for (const marker of [
      '<!--atlas-image {"width":0}-->',
      '<!--atlas-image {"width":480,"extra":1}-->',
      '<!--atlas-image []-->',
      '<!--atlas-image {broken}-->',
    ]) {
      const parsed = scanImageOccurrences('![План](plan.png)' + marker)[0]!
      expect(parsed.width).toBe(0)
      expect(parsed.caption).toBe('')
      expect(parsed.markerStart).toBe(-1)
    }
  })
})
