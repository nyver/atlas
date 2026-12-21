import { nextTick, onBeforeUnmount, ref, type Ref } from 'vue'
import type { app } from '../../bridge'
import type { Tab } from './store'

interface Modal {
  title: string
  message: string
  primary: string
  alternative?: string
  field?: string
  tabs?: Tab[]
  forget?: app.ForgetPreview
}

type Choice = 'cancel' | 'primary' | 'alternative'

export function useWorkspaceDialog(dialog: Readonly<Ref<HTMLDialogElement | null>>) {
  const name = ref('')
  const modal = ref<Modal>()
  const selected = ref<string[]>([])
  let complete: ((action: Choice) => void) | undefined
  let returnFocus: HTMLElement | null = null

  async function ask(options: Modal): Promise<Choice> {
    if (complete) return 'cancel'
    returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    modal.value = options
    name.value = ''
    selected.value = options.tabs?.map(tab => tab.key) ?? []
    const result = new Promise<Choice>(resolve => { complete = resolve })
    await nextTick()
    if (modal.value && dialog.value) {
      dialog.value.showModal()
      if (options.forget) dialog.value.querySelector<HTMLButtonElement>('.dialog-actions button')?.focus()
    } else {
      answer('cancel')
    }
    return result
  }

  function answer(action: Choice) {
    const finish = complete
    if (!finish) return
    complete = undefined
    dialog.value?.close()
    modal.value = undefined
    returnFocus?.focus()
    returnFocus = null
    finish(action)
  }

  onBeforeUnmount(() => answer('cancel'))
  return { modal, name, selected, ask, answer }
}
