import { createApp, type Component } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import EditorWindow from './features/editor/EditorWindow.vue'
import { editorWindowInfo } from './bridge/editorWindow'
import './style.css'

function carriesFiles(event: DragEvent) {
  const transfer = event.dataTransfer
  if (!transfer) return false
  if (transfer.files?.length) return true
  return Array.from(transfer.types ?? []).some(type => type.toLowerCase() === 'files')
}

// External file drops must never navigate the privileged WebView. Capture
// phase cancels the browser default before any element handler runs while
// still letting the editor process the same DOM File objects.
window.addEventListener('dragover', event => {
  if (carriesFiles(event)) event.preventDefault()
}, true)
window.addEventListener('drop', event => {
  if (carriesFiles(event)) event.preventDefault()
}, true)

async function bootstrap() {
  let root: Component = App
  try {
    const info = await editorWindowInfo()
    if (info.windowId && info.documentId) root = EditorWindow
  } catch {
    // The main application window does not bind the narrow editor window facade.
  }
  createApp(root).use(createPinia()).mount('#app')
}

void bootstrap()
