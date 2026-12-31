<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref } from 'vue'
import { clamp } from '../lib/pages'
defineProps<{ src: string }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement | null>(null)
const photo = ref<HTMLImageElement | null>(null)
const scale = ref(1)
const x = ref(0)
const y = ref(0)
const dragging = ref(false)
const minScale = 0.25
const maxScale = 8
let drag: { id: number; originX: number; originY: number } | null = null

function pan(dx: number, dy: number) {
  const img = photo.value
  const view = dialog.value
  if (!img || !view) return
  const limitX = Math.max(0, (img.offsetWidth * scale.value - view.clientWidth) / 2 + 16)
  const limitY = Math.max(0, (img.offsetHeight * scale.value - view.clientHeight) / 2 + 70)
  x.value = clamp(dx, -limitX, limitX)
  y.value = clamp(dy, -limitY, limitY)
}
function zoom(to: number, mouse?: MouseEvent) {
  const next = clamp(to, minScale, maxScale)
  const k = next / scale.value
  const px = mouse ? mouse.clientX - window.innerWidth / 2 : 0
  const py = mouse ? mouse.clientY - window.innerHeight / 2 : 0
  scale.value = next
  // 保持指针下的细节在原位，边缘处限制平移范围。
  pan(px + (x.value - px) * k, py + (y.value - py) * k)
}
function reset() {
  scale.value = 1
  x.value = y.value = 0
}
function wheel(e: WheelEvent) {
  const delta = e.deltaY * (e.deltaMode === 1 ? 32 : e.deltaMode === 2 ? 100 : 1)
  zoom(scale.value * Math.exp(clamp(-delta * 0.002, -0.33, 0.33)), e)
}
function start(e: PointerEvent) {
  if (e.button !== 0 || !e.isPrimary) return
  photo.value?.setPointerCapture(e.pointerId)
  drag = { id: e.pointerId, originX: e.clientX - x.value, originY: e.clientY - y.value }
  dragging.value = true
}
function move(e: PointerEvent) {
  if (drag?.id === e.pointerId) pan(e.clientX - drag.originX, e.clientY - drag.originY)
}
function stop() {
  dragging.value = false
  drag = null
}
function key(e: KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === '+' || e.key === '=') zoom(scale.value * 1.25)
  else if (e.key === '-') zoom(scale.value / 1.25)
  else if (e.key === '0') reset()
  else return
  e.preventDefault()
}
function fit() {
  pan(x.value, y.value)
}
onMounted(() => {
  dialog.value?.showModal()
  window.addEventListener('resize', fit)
})
onBeforeUnmount(() => {
  window.removeEventListener('resize', fit)
  dialog.value?.close()
})
</script>

<template>
  <dialog
    ref="dialog"
    class="image-viewer"
    aria-label="插图预览"
    @cancel.prevent="emit('close')"
    @click.self="emit('close')"
    @wheel.prevent.stop="wheel"
    @keydown.stop="key"
  >
    <img
      ref="photo"
      :src="src"
      alt="插图"
      draggable="false"
      :class="{ dragging }"
      :style="{ transform: `translate3d(${x}px, ${y}px, 0) scale(${scale})` }"
      @load="fit"
      @pointerdown="start"
      @pointermove="move"
      @lostpointercapture="stop"
      @dblclick="scale === 1 ? zoom(2, $event) : reset()"
    />
    <button type="button" class="exit" aria-label="关闭图片" title="关闭图片（Esc）" @click="emit('close')">
      <UIcon name="i-lucide-x" class="size-5" />
    </button>
    <div class="tools" aria-label="图片缩放">
      <button
        type="button"
        title="缩小（-）"
        aria-label="缩小"
        :disabled="scale <= minScale"
        @click="zoom(scale / 1.25)"
      >
        <UIcon name="i-lucide-minus" class="size-4" />
      </button>
      <button type="button" class="zoom-reset" title="恢复适应窗口（0）" @click="reset">
        {{ Math.round(scale * 100) }}%
      </button>
      <button
        type="button"
        title="放大（+）"
        aria-label="放大"
        :disabled="scale >= maxScale"
        @click="zoom(scale * 1.25)"
      >
        <UIcon name="i-lucide-plus" class="size-4" />
      </button>
    </div>
  </dialog>
</template>
<style scoped>
.image-viewer[open] {
  position: fixed;
  inset: 0;
  display: grid;
  place-items: center;
  width: 100%;
  height: 100%;
  max-width: none;
  max-height: none;
  background: transparent;
  color: white;
  border: 0;
  padding: 0;
  overflow: hidden;
  overscroll-behavior: none;
  touch-action: none;
  user-select: none;
}
.image-viewer::backdrop {
  background: rgb(8 11 13 / 0.91);
}
img {
  max-width: calc(100vw - 32px);
  max-height: calc(100dvh - 140px);
  cursor: grab;
  border-radius: 4px;
}
img.dragging {
  cursor: grabbing;
}
.tools,
.exit {
  position: absolute;
  background: rgb(32 35 39 / 0.85);
  border: 1px solid #ffffff30;
  border-radius: 32px;
  backdrop-filter: blur(12px);
  box-shadow: 0 3px 14px #0002;
}
.tools {
  display: flex;
  align-items: center;
  padding: 3px;
  bottom: max(18px, env(safe-area-inset-bottom));
}
.exit {
  top: 16px;
  right: 16px;
}
button {
  display: grid;
  place-items: center;
  width: 38px;
  height: 38px;
  border-radius: 50%;
  cursor: pointer;
}
.zoom-reset {
  width: 66px;
  font-variant-numeric: tabular-nums;
  font-size: 13px;
  border-radius: 24px;
}
button:disabled {
  opacity: 0.4;
  cursor: default;
}
button:hover:enabled {
  background-color: #ffffff26;
}
</style>
