// @vitest-environment happy-dom
import { beforeEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import ImageParamsDialog from '../src/features/editor/ImageParamsDialog.vue'

describe('ImageParamsDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
  })

  it('проверяет границы 1–1200, сохраняет ввод и применяет сброс', async () => {
    const previous = document.createElement('button')
    document.body.appendChild(previous)
    previous.focus()
    const wrapper = mount(ImageParamsDialog, {
      attachTo: document.body, props: { initialWidth: 480, initialCaption: 'План' },
    })
    await flushPromises()
    await nextTick()
    const width = wrapper.find('[aria-label="Ширина, px"]')
    const caption = wrapper.find('[aria-label="Подпись"]')
    for (const invalid of ['0', '480.5', '1201', '-1', 'abc']) {
      await width.setValue(invalid)
      await wrapper.find('form').trigger('submit')
      expect(wrapper.find('[role="alert"]').text()).toContain('от 1 до 1200')
      expect((width.element as HTMLInputElement).value).toBe(invalid)
      expect(wrapper.emitted('apply')).toBeUndefined()
    }
    await width.setValue('600')
    await caption.setValue('Этаж <1>')
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('apply')?.at(-1)).toEqual([{ width: 600, caption: 'Этаж <1>' }])

    const reset = wrapper.findAll('button').find(button => button.text() === 'Сбросить')
    await reset!.trigger('click')
    expect((width.element as HTMLInputElement).value).toBe('')
    expect((caption.element as HTMLInputElement).value).toBe('')
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('apply')?.at(-1)).toEqual([{ width: undefined, caption: '' }])

    await wrapper.find('dialog').trigger('cancel')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
    expect(document.activeElement).toBe(previous)
  })

  it('показывает конфликт буфера и не сбрасывает введённые значения', async () => {
    const wrapper = mount(ImageParamsDialog, {
      attachTo: document.body, props: { initialWidth: 480, initialCaption: 'План', error: 'Буфер изменился.' },
    })
    await flushPromises()
    await wrapper.find('[aria-label="Ширина, px"]').setValue('320')
    await wrapper.find('[aria-label="Подпись"]').setValue('Новая')
    expect(wrapper.find('[role="alert"]').text()).toBe('Буфер изменился.')
    expect((wrapper.find('[aria-label="Ширина, px"]').element as HTMLInputElement).value).toBe('320')
    expect((wrapper.find('[aria-label="Подпись"]').element as HTMLInputElement).value).toBe('Новая')
    wrapper.unmount()
  })

  it('показывает ширину и подпись в предпросмотре как простой текст', async () => {
    const { markdownDocument } = await import('../src/features/preview/markdown')
    const source = '![План](plan.png)<!--atlas-image {"width":480,"caption":"<b>Этаж 1</b>"}-->'
    const output = markdownDocument(source).html
    expect(output).toContain('data-width="480"')
    expect(output).toContain('data-caption="&lt;b&gt;Этаж 1&lt;/b&gt;"')
    expect(output).not.toContain('atlas-image')
    expect(markdownDocument('![[Фото.png|320]]').html).toContain('data-width="320"')
    expect(markdownDocument('![Старый](plan.png)').html).not.toContain('data-caption')
    expect(markdownDocument('![План](plan.png)<!-- чужой -->').html).toContain('&lt;!-- чужой --&gt;')
  })
})
