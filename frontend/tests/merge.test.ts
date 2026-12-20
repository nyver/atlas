// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import type { gitversion } from '../src/bridge'
import MergeReview from '../src/features/git/MergeReview.vue'
import {
  diagnosisCategoryLabel, formatBytes, mergeConflictCount, mergeResolvedCount, mergeSideLabel, mergeStatusLabel,
  relationLabel, transportLabel,
} from '../src/features/git/merge'

function mergePlan(overrides: Record<string, unknown> = {}) {
  return {
    id: 'plan-1', branch: 'main', remote: 'origin', target: 'refs/heads/main',
    localOid: 'a'.repeat(40), remoteOid: 'b'.repeat(40), baseOid: 'c'.repeat(40),
    files: [
      {
        id: 'f1', path: 'Очень/длинный/путь/к/документу/с/конфликтами/и/пробелами/Учебная заметка.md',
        status: 'modified', kind: 'text',
        local: { exists: true, oid: '1'.repeat(40), size: 20, text: 'локальный текст\n' },
        remote: { exists: true, oid: '2'.repeat(40), size: 19, text: 'удалённый текст\n' },
        blocks: [
          {
            id: 'b1', kind: 'lines', local: 'локальный текст\n', remote: 'удалённый текст\n', base: 'исходный\n',
            startLine: 1, choice: '',
          },
          {
            id: 'b2', kind: 'lines', local: 'второй локальный\n', remote: 'второй удалённый\n', base: 'второй исходный\n',
            startLine: 8, choice: 'local',
          },
        ],
        result: 'локальный текст\n', resultExists: true, resultKnown: true, resultBinary: false,
        resolved: false, unresolved: 1,
      },
      {
        id: 'f2', path: 'binary.bin', status: 'binary', kind: 'whole',
        local: { exists: true, oid: '3'.repeat(40), size: 2048, binary: true },
        remote: { exists: true, oid: '4'.repeat(40), size: 4096, binary: true },
        blocks: [
          { id: 'b1', kind: 'whole', local: '', remote: '', base: '', startLine: 0, choice: '' },
        ],
        result: '', resultExists: false, resultKnown: false, resultBinary: false, resolved: false, unresolved: 1,
      },
    ],
    unresolved: 2, generation: 0, blocked: false, truncated: false, message: 'Слияние ветки main с origin/main',
    ...overrides,
  } as unknown as gitversion.MergePlan
}

describe('Слияние: вспомогательные подписи', () => {
  it('форматирует статусы, стороны, размеры и диагностику', () => {
    expect(mergeStatusLabel('modify-delete')).toBe('Изменён локально, удалён удалённо')
    expect(mergeSideLabel('local')).toBe('Локально')
    expect(mergeSideLabel('remote')).toBe('Удалённо')
    expect(formatBytes(512)).toBe('512 Б')
    expect(formatBytes(2048)).toBe('2.0 КБ')
    expect(formatBytes(3 * 1024 * 1024)).toBe('3.0 МБ')
    expect(relationLabel('diverged')).toBe('Ветки разошлись')
    expect(relationLabel('equal')).toBe('Ветки совпадают')
    expect(transportLabel('https')).toBe('HTTPS')
    expect(transportLabel('ssh')).toBe('SSH')
    expect(transportLabel('local')).toBe('Локальный репозиторий')
    expect(diagnosisCategoryLabel('ssh_host_key')).toBe('Ключ хоста SSH не подтверждён')
    expect(diagnosisCategoryLabel('tls_certificate')).toBe('Ошибка сертификата TLS')
    const plan = mergePlan()
    expect(mergeConflictCount(plan)).toBe(3)
    expect(mergeResolvedCount(plan)).toBe(1)
  })
})

describe('Экран разрешения расхождения', () => {
  it('блокирует неполный выбор, отменяет подтверждение при смене решения и поддерживает длинные пути', async () => {
    const plan = mergePlan()
    const wrapper = mount(MergeReview, { props: { plan, pending: false } })
    const confirm = wrapper.get('.merge-actions .button.primary')
    expect(confirm.text()).toBe('Проверить и подтвердить слияние')
    expect(confirm.attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('Файлов: 2')
    expect(wrapper.text()).toContain('Конфликтов: 3')
    expect(wrapper.text()).toContain('Не решено: 2')
    expect(wrapper.text()).toContain('Очень/длинный/путь/к/документу/с/конфликтами/и/пробелами/Учебная заметка.md')
    expect(wrapper.find('.merge-base').text()).toContain('Исходно: исходный')

    // Selecting a side emits only IDs and side; no paths are sent to the backend.
    const radios = wrapper.findAll('.merge-block input[type="radio"]')
    expect(radios.length).toBeGreaterThanOrEqual(4)
    await radios[0].setValue(true)
    expect(wrapper.emitted('select')?.[0]).toEqual(['f1', 'b1', 'local'])

    // While any block remains unresolved the confirmation stays disabled.
    const resolved = mergePlan({
      generation: 1,
      unresolved: 0,
      files: plan.files.map((file: gitversion.MergeFile, index: number) => ({
        ...file, resolved: true, unresolved: 0,
        blocks: file.blocks.map((block: gitversion.MergeBlock) => ({ ...block, choice: block.choice || 'local' })),
        ...(index === 0 ? { result: 'локальный текст\n' } : { resultExists: true, resultKnown: true, resultBinary: true }),
      })),
    })
    await wrapper.setProps({ plan: resolved })
    expect(wrapper.get('.merge-actions .button.primary').attributes('disabled')).toBeUndefined()
    await wrapper.get('.merge-actions .button.primary').trigger('click')
    expect(wrapper.get('.merge-actions .button.primary').text()).toBe('Подтвердить локальное слияние')
    // Changing a decision (generation changes) revokes the confirmation step.
    await wrapper.setProps({ plan: mergePlan({ ...resolved, generation: 2 }) })
    expect(wrapper.get('.merge-actions .button.primary').text()).toBe('Проверить и подтвердить слияние')
    await wrapper.get('.merge-actions .button.primary').trigger('click')
    await wrapper.get('.merge-actions .button.primary').trigger('click')
    expect(wrapper.emitted('confirm')).toHaveLength(1)
  })

  it('показывает двоичные файлы без текста, переключает представления и переходит к следующему конфликту', async () => {
    const plan = mergePlan()
    const wrapper = mount(MergeReview, { props: { plan, pending: false }, attachTo: document.body })
    const statusText = wrapper.get('.merge-columns [data-column="local"] pre').text()
    expect(statusText).toBe('локальный текст')
    // Switch to a single column view for narrow windows.
    const buttons = wrapper.findAll('.merge-view-switch button')
    await buttons[3].trigger('click')
    expect(wrapper.find('.merge-columns [data-column="local"]').exists()).toBe(false)
    expect(wrapper.find('.merge-columns [data-column="remote"]').exists()).toBe(false)
    expect(wrapper.find('.merge-columns [data-column="result"]').exists()).toBe(true)
    // Next conflict moves to the binary file and describes both sides without text.
    await wrapper.get('.merge-detail-head button').trigger('click')
    expect(wrapper.text()).toContain('binary.bin')
    expect(wrapper.text()).toContain('двоичный файл · 2.0 КБ')
    expect(wrapper.text()).toContain('двоичный файл · 4.0 КБ')
    expect(wrapper.text()).not.toContain('локальный текст')
    wrapper.unmount()
  })

  it('показывает причину блокировки и не предлагает подтверждение', () => {
    const plan = mergePlan({ blocked: true, blockReason: 'Неоднозначное переименование', truncated: true })
    const wrapper = mount(MergeReview, { props: { plan, pending: false } })
    expect(wrapper.get('[role="alert"]').text()).toContain('Неоднозначное переименование')
    expect(wrapper.text()).toContain('План усечён')
    expect(wrapper.find('.button.primary').exists()).toBe(false)
    expect(wrapper.get('.merge-actions .ghost').text()).toBe('Закрыть просмотр')
  })
})
