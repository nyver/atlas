import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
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

createApp(App).use(createPinia()).mount('#app')
