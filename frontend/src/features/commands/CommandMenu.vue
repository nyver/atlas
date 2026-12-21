<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch, type ComponentPublicInstance } from 'vue'
import type { ActionMenuItem, ActionMenuSection } from './menus'

const props = withDefaults(defineProps<{
  menuId: string
  label: string
  menuName?: string
  title?: string
  header?: string
  headerTitle?: string
  sections: ActionMenuSection[]
  open: boolean
  iconOnly?: boolean
  buttonClass?: string
}>(), { menuName: '', title: '', header: '', headerTitle: '', iconOnly: false, buttonClass: '' })

const emit = defineEmits<{
  toggle: []
  close: []
  select: [id: string]
}>()

const trigger = useTemplateRef<HTMLButtonElement>('trigger')
const menu = useTemplateRef<HTMLDivElement>('menu')
const menuStyle = ref<Record<string, string>>({})
const activeId = ref('')
let mounted = false
let pendingFocus: 'first' | 'last' | undefined
let resizeObserver: ResizeObserver | undefined
let observedParent: Element | null = null
const itemRefs = new Map<string, HTMLButtonElement>()

const listId = computed(() => props.menuId + '-list')
const accessibleMenuName = computed(() => props.menuName || props.label)
const items = computed<ActionMenuItem[]>(() => props.sections.flatMap(section => section.items))
const activeItem = computed(() => items.value.find(item => item.id === activeId.value))

function itemDomId(id: string) {
  return props.menuId + '-item-' + id.replace(/[^a-zA-Z0-9_-]/g, '-')
}

function reasonId(item: ActionMenuItem) {
  return itemDomId(item.id) + '-reason'
}

function sectionLabelId(section: ActionMenuSection) {
  return props.menuId + '-section-' + section.id
}

function setItemRef(id: string, element: Element | ComponentPublicInstance | null) {
  if (element instanceof HTMLButtonElement) itemRefs.set(id, element)
  else itemRefs.delete(id)
}

function focusItem(id: string) {
  if (!id) return
  activeId.value = id
  const element = itemRefs.get(id)
  if (!element) return
  element.focus()
  if (typeof element.scrollIntoView === 'function') element.scrollIntoView({ block: 'nearest' })
}

function initialItem(direction: 'first' | 'last'): ActionMenuItem | undefined {
  const list = direction === 'last' ? [...items.value].reverse() : items.value
  return list.find(item => !item.disabled) ?? list[0]
}

function move(by: number) {
  const list = items.value
  if (!list.length) return
  const currentIndex = list.findIndex(item => item.id === activeId.value)
  const base = currentIndex < 0 ? (by > 0 ? -1 : 0) : currentIndex
  const next = (base + by + list.length) % list.length
  focusItem(list[next]!.id)
}

function first() {
  const item = items.value[0]
  if (item) focusItem(item.id)
}

function last() {
  const item = items.value[items.value.length - 1]
  if (item) focusItem(item.id)
}

function choose(item: ActionMenuItem, event?: Event) {
  event?.preventDefault()
  event?.stopPropagation()
  if (item.disabled) return
  trigger.value?.focus()
  emit('select', item.id)
}

function openFromTrigger(direction: 'first' | 'last') {
  if (props.open) {
    const item = initialItem(direction)
    if (item) focusItem(item.id)
    return
  }
  pendingFocus = direction
  emit('toggle')
}

function closeWithFocus() {
  trigger.value?.focus()
  emit('close')
}

function onMenuKeydown(event: KeyboardEvent) {
  if (event.isComposing) return
  switch (event.key) {
    case 'ArrowDown':
      event.preventDefault()
      event.stopPropagation()
      move(1)
      break
    case 'ArrowUp':
      event.preventDefault()
      event.stopPropagation()
      move(-1)
      break
    case 'Home':
      event.preventDefault()
      event.stopPropagation()
      first()
      break
    case 'End':
      event.preventDefault()
      event.stopPropagation()
      last()
      break
    case 'Enter':
    case ' ':
    case 'Spacebar':
      event.preventDefault()
      event.stopPropagation()
      if (event.repeat) return
      if (activeItem.value) choose(activeItem.value)
      break
    case 'Escape':
      event.preventDefault()
      event.stopPropagation()
      event.stopImmediatePropagation()
      closeWithFocus()
      break
    case 'Tab':
      // Keep the browser tab order flowing from the trigger without stealing
      // the direction the user chose.
      trigger.value?.focus()
      emit('close')
      break
  }
}

function updatePosition() {
  const button = trigger.value
  if (!button) return
  const rect = button.getBoundingClientRect()
  const viewportWidth = window.innerWidth || document.documentElement.clientWidth || 1024
  const viewportHeight = window.innerHeight || document.documentElement.clientHeight || 768
  const margin = 8
  const gap = 4
  const width = Math.min(360, Math.max(160, viewportWidth - margin * 2))
  const left = Math.min(Math.max(margin, rect.left), Math.max(margin, viewportWidth - width - margin))
  const below = viewportHeight - rect.bottom - gap - margin
  const above = rect.top - gap - margin
  const placeAbove = below < 220 && above > below
  const maxHeight = Math.max(96, Math.floor(placeAbove ? above : below))
  const style: Record<string, string> = {
    left: left + 'px',
    width: width + 'px',
    maxHeight: maxHeight + 'px',
  }
  if (placeAbove) {
    style.bottom = Math.max(margin, viewportHeight - rect.top + gap) + 'px'
    style.top = 'auto'
  } else {
    style.top = Math.max(margin, rect.bottom + gap) + 'px'
    style.bottom = 'auto'
  }
  menuStyle.value = style
}

function onPointerDown(event: PointerEvent) {
  const target = event.target
  if (!(target instanceof Node)) return
  if (menu.value?.contains(target)) return
  if (trigger.value?.contains(target)) return
  emit('close')
}

function addListeners() {
  window.addEventListener('resize', updatePosition)
  document.addEventListener('scroll', updatePosition, true)
  document.addEventListener('pointerdown', onPointerDown, true)
  if (typeof ResizeObserver !== 'undefined' && trigger.value) {
    resizeObserver = new ResizeObserver(() => updatePosition())
    resizeObserver.observe(trigger.value)
    observedParent = trigger.value.parentElement
    if (observedParent) resizeObserver.observe(observedParent)
  }
}

function removeListeners() {
  window.removeEventListener('resize', updatePosition)
  document.removeEventListener('scroll', updatePosition, true)
  document.removeEventListener('pointerdown', onPointerDown, true)
  resizeObserver?.disconnect()
  resizeObserver = undefined
  observedParent = null
}

async function handleOpen(open: boolean) {
  if (open) {
    removeListeners()
    addListeners()
    activeId.value = ''
    await nextTick()
    updatePosition()
    const item = initialItem(pendingFocus ?? 'first')
    pendingFocus = undefined
    if (item) focusItem(item.id)
  } else {
    removeListeners()
    activeId.value = ''
    pendingFocus = undefined
  }
}

watch(() => props.open, open => {
  if (mounted) void handleOpen(open)
}, { flush: 'post' })

watch(items, list => {
  if (!props.open || !list.length) return
  if (!list.some(item => item.id === activeId.value)) {
    const item = initialItem('first')
    if (item) void nextTick(() => focusItem(item.id))
  }
})

onMounted(() => {
  mounted = true
  if (props.open) void handleOpen(true)
})

onBeforeUnmount(() => {
  mounted = false
  removeListeners()
})

defineExpose({
  focusTrigger: () => trigger.value?.focus(),
  triggerElement: trigger,
})
</script>

<template>
  <button
    ref="trigger"
    type="button"
    class="ghost action-menu-trigger"
    :class="[buttonClass, { 'action-menu-trigger-icon': iconOnly, 'action-menu-trigger-open': open }]"
    :title="title || label"
    aria-haspopup="menu"
    :aria-expanded="open"
    :aria-controls="open ? listId : undefined"
    @click="emit('toggle')"
    @keydown.down.prevent="openFromTrigger('first')"
    @keydown.up.prevent="openFromTrigger('last')"
  >
    <span :class="{ 'sr-only': iconOnly }">{{ label }}</span>
    <svg v-if="iconOnly" class="action-menu-icon" viewBox="0 0 20 20" width="16" height="16" aria-hidden="true">
      <circle cx="4" cy="10" r="1.5" fill="currentColor" />
      <circle cx="10" cy="10" r="1.5" fill="currentColor" />
      <circle cx="16" cy="10" r="1.5" fill="currentColor" />
    </svg>
    <span v-else class="action-menu-chevron" aria-hidden="true">▾</span>
  </button>
  <Teleport to="body">
    <div
      v-if="open"
      :id="listId"
      ref="menu"
      class="action-menu"
      role="menu"
      :aria-label="accessibleMenuName"
      :style="menuStyle"
      @keydown="onMenuKeydown"
    >
      <div v-if="header || headerTitle" class="action-menu-header">
        <span v-if="headerTitle" class="action-menu-header-title">{{ headerTitle }}</span>
        <span v-if="header" class="action-menu-header-detail">{{ header }}</span>
      </div>
      <div
        v-for="section in sections"
        :key="section.id"
        class="action-menu-section"
        role="group"
        :aria-labelledby="section.title ? sectionLabelId(section) : undefined"
        :aria-label="section.title ? undefined : accessibleMenuName"
      >
        <div v-if="section.title" :id="sectionLabelId(section)" class="action-menu-section-title">{{ section.title }}</div>
        <button
          v-for="item in section.items"
          :id="itemDomId(item.id)"
          :key="item.id"
          :ref="element => setItemRef(item.id, element)"
          type="button"
          :role="item.role ?? 'menuitem'"
          class="action-menu-item"
          :class="{
            'action-menu-item-active': item.checked === true,
            'action-menu-item-disabled': item.disabled,
          }"
          :title="item.titleAttr ?? item.title"
          :aria-label="item.title"
          :aria-disabled="item.disabled ? 'true' : undefined"
          :aria-checked="item.role && item.role !== 'menuitem' ? !!item.checked : undefined"
          :aria-describedby="item.reason ? reasonId(item) : undefined"
          :tabindex="item.id === activeId ? 0 : -1"
          @click="choose(item, $event)"
        >
          <span class="action-menu-label">{{ item.title }}</span>
          <kbd v-if="item.shortcut" class="action-menu-shortcut">{{ item.shortcut }}</kbd>
          <span v-if="item.reason" :id="reasonId(item)" class="action-menu-reason">{{ item.reason }}</span>
        </button>
      </div>
    </div>
  </Teleport>
</template>
