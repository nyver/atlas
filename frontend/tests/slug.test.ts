import { describe, expect, it } from 'vitest'
import { slug } from '../src/features/preview/markdown'

describe('Якоря заголовков', () => {
  it('нормализует кириллицу, пробелы и пунктуацию', () => {
    expect(slug('Привет, мир!')).toBe('привет-мир')
    expect(slug('  Раздел  2  ')).toBe('раздел-2')
    expect(slug('API_v2 — обзор')).toBe('api_v2-обзор')
    expect(slug('Точка.с-запятой: (тест)')).toBe('точкас-запятой-тест')
  })
})
