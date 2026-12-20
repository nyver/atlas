<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import type { app } from '../../bridge'

const props = defineProps<{ nodes: app.OverviewNode[]; edges: app.OverviewEdge[]; spotlight: string; centerId?: string }>()
const emit = defineEmits<{ open: [fileId: string] }>()
const canvas = useTemplateRef('canvas')
const hovered = ref('')
const highlighted = computed(() => hovered.value || props.spotlight)
const activeNode = computed(() => props.nodes.find(node => node.fileId === highlighted.value))
type Point = { x: number; y: number }
let origin: Point = { x: 0, y: 0 }
let scale = 1
let fitScale = 1
let frame = 0
let observer: ResizeObserver | undefined
let drag: { id: number; start: Point; origin: Point; moved: boolean } | undefined

const layout = computed(() => {
  const adjacency = new Map<string, Set<string>>()
  for (const node of props.nodes) adjacency.set(node.fileId, new Set())
  for (const edge of props.edges) {
    adjacency.get(edge.fromId)?.add(edge.toId)
    adjacency.get(edge.toId)?.add(edge.fromId)
  }
  const components: string[][] = []
  const visited = new Set<string>()
  for (const node of props.nodes) {
    if (visited.has(node.fileId)) continue
    const component = [node.fileId]
    visited.add(node.fileId)
    for (const id of component) {
      for (const other of adjacency.get(id) ?? []) {
        if (visited.has(other)) continue
        visited.add(other)
        component.push(other)
      }
    }
    components.push(component)
  }
  components.sort((left, right) => right.length - left.length)

  const positions = new Map<string, Point>()
  const radii = components.map(component => component.length === 1 ? 0 : Math.max(50, Math.sqrt(component.length) * 35))
  const targetWidth = Math.max(300, Math.sqrt(radii.reduce((sum, radius) => sum + (2 * radius + 96) ** 2, 0)) * 1.4)
  let x = 0
  let y = 0
  let rowHeight = 0
  let width = 0
  components.forEach((component, i) => {
    const radius = radii[i]
    const size = radius * 2 + 96
    if (x > 0 && x + size > targetWidth) {
      x = 0
      y += rowHeight
      rowHeight = 0
    }
    component.forEach((id, j) => {
      const angle = j * Math.PI * 2 / component.length - Math.PI / 2
      positions.set(id, { x: x + size / 2 + Math.cos(angle) * radius, y: y + size / 2 + Math.sin(angle) * radius })
    })
    x += size
    width = Math.max(width, x)
    rowHeight = Math.max(rowHeight, size)
  })
  return { positions, width: Math.max(1, width), height: Math.max(1, y + rowHeight) }
})

function paintSoon() {
  if (!frame) frame = requestAnimationFrame(paint)
}

function fit() {
  const element = canvas.value
  if (!element) return
  const { width, height } = layout.value
  fitScale = Math.min(1.6, element.clientWidth / width, element.clientHeight / height) || 1
  scale = fitScale
  origin = { x: (element.clientWidth - width * scale) / 2, y: (element.clientHeight - height * scale) / 2 }
  paintSoon()
}

function screen(point: Point): Point {
  return { x: origin.x + point.x * scale, y: origin.y + point.y * scale }
}

function arrow(ctx: CanvasRenderingContext2D, a: Point, b: Point, active: boolean) {
  const length = Math.hypot(b.x - a.x, b.y - a.y)
  if (length < 16) return
  const dx = (b.x - a.x) / length
  const dy = (b.y - a.y) / length
  const x = b.x - dx * 8 - dy * 2.5
  const y = b.y - dy * 8 + dx * 2.5
  ctx.strokeStyle = ctx.fillStyle = active ? '#5447bd' : '#8795ad'
  ctx.lineWidth = active ? 2 : 1
  ctx.beginPath()
  ctx.moveTo(a.x + dx * 7 - dy * 2.5, a.y + dy * 7 + dx * 2.5)
  ctx.lineTo(x, y)
  ctx.stroke()
  ctx.beginPath()
  ctx.moveTo(x, y)
  ctx.lineTo(x - dx * 6 - dy * 3, y - dy * 6 + dx * 3)
  ctx.lineTo(x - dx * 6 + dy * 3, y - dy * 6 - dx * 3)
  ctx.closePath()
  ctx.fill()
}

function paint() {
  frame = 0
  const element = canvas.value
  const ctx = element?.getContext('2d')
  if (!ctx || !element) return
  const density = Math.min(devicePixelRatio, 2)
  const width = Math.round(element.clientWidth * density)
  const height = Math.round(element.clientHeight * density)
  if (element.width !== width || element.height !== height) {
    element.width = width
    element.height = height
  }
  ctx.setTransform(density, 0, 0, density, 0, 0)
  ctx.clearRect(0, 0, element.clientWidth, element.clientHeight)
  const { positions } = layout.value
  for (const edge of props.edges) {
    const from = positions.get(edge.fromId)
    const to = positions.get(edge.toId)
    if (from && to) arrow(ctx, screen(from), screen(to), edge.fromId === highlighted.value || edge.toId === highlighted.value)
  }
  ctx.font = '12px Segoe UI, sans-serif'
  const showLabels = props.nodes.length <= 40 && scale >= 0.6
  for (const node of props.nodes) {
    const position = positions.get(node.fileId)
    if (!position) continue
    const { x, y } = screen(position)
    const active = node.fileId === highlighted.value
    const center = node.fileId === props.centerId
    if (center) {
      ctx.strokeStyle = '#5447bd'
      ctx.lineWidth = 2
      ctx.beginPath()
      ctx.arc(x, y, 10, 0, Math.PI * 2)
      ctx.stroke()
    }
    ctx.fillStyle = active ? '#5447bd' : center ? '#b7791f' : '#526484'
    ctx.beginPath()
    ctx.arc(x, y, active || center ? 7 : 5, 0, Math.PI * 2)
    ctx.fill()
    if (showLabels || active || center) {
      ctx.fillStyle = '#242b3d'
      const label = node.title || node.path
      ctx.fillText(label.length > 32 ? label.slice(0, 31) + '…' : label, x + 12, y + 4)
    }
  }
}

function at(event: PointerEvent | WheelEvent): Point {
  const box = canvas.value?.getBoundingClientRect()
  return { x: event.clientX - (box?.left ?? 0), y: event.clientY - (box?.top ?? 0) }
}

function pick(point: Point): string {
  let found = ''
  let distance = 12
  for (const [id, position] of layout.value.positions) {
    const node = screen(position)
    const gap = Math.hypot(point.x - node.x, point.y - node.y)
    if (gap < distance) {
      distance = gap
      found = id
    }
  }
  return found
}

function zoom(by: number, anchor?: Point) {
  const point = anchor ?? { x: (canvas.value?.clientWidth ?? 0) / 2, y: (canvas.value?.clientHeight ?? 0) / 2 }
  const next = Math.max(fitScale * 0.35, Math.min(6, scale * by))
  origin = { x: point.x + (origin.x - point.x) * next / scale, y: point.y + (origin.y - point.y) * next / scale }
  scale = next
  paintSoon()
}

function down(event: PointerEvent) {
  if (event.button !== 0 || drag) return
  canvas.value?.setPointerCapture(event.pointerId)
  drag = { id: event.pointerId, start: at(event), origin, moved: false }
}

function move(event: PointerEvent) {
  const point = at(event)
  if (!drag) {
    hovered.value = pick(point)
    return
  }
  if (drag.id !== event.pointerId) return
  const dx = point.x - drag.start.x
  const dy = point.y - drag.start.y
  if (Math.hypot(dx, dy) > 4) drag.moved = true
  if (drag.moved) {
    origin = { x: drag.origin.x + dx, y: drag.origin.y + dy }
    hovered.value = ''
    paintSoon()
  }
}

function up(event: PointerEvent) {
  if (drag?.id !== event.pointerId) return
  const id = drag.moved ? '' : pick(at(event))
  drag = undefined
  if (id) emit('open', id)
}

watch(layout, paintSoon)
watch(highlighted, paintSoon)
watch(() => props.centerId, paintSoon)
onMounted(() => {
  observer = new ResizeObserver(paintSoon)
  if (canvas.value) observer.observe(canvas.value)
  fit()
})
onBeforeUnmount(() => {
  observer?.disconnect()
  cancelAnimationFrame(frame)
})
</script>

<template>
  <div class="graph-map">
    <canvas
      ref="canvas" aria-hidden="true" :class="{ 'node-hover': hovered }"
      @pointerdown="down" @pointermove="move" @pointerup="up"
      @lostpointercapture="drag = undefined" @pointerleave="hovered = ''"
      @wheel.prevent="zoom($event.deltaY < 0 ? 1.2 : 1 / 1.2, at($event))"
    />
    <div class="graph-controls">
      <button type="button" class="button" aria-label="Уменьшить" @click="zoom(1 / 1.25)">−</button>
      <button type="button" class="button" aria-label="Увеличить" @click="zoom(1.25)">+</button>
      <button type="button" class="button" @click="fit">Вписать</button>
    </div>
    <p v-if="activeNode" class="graph-path">{{ activeNode.path }}</p>
  </div>
</template>
