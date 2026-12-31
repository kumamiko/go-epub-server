<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { FONTS, FONT_CANDIDATES, THEMES, buildStack, isFontAvailable, isPresetFont, themeOf } from '../lib/theme'
import { patchSettings, resetSettings, settings } from '../lib/settings'
import SliderRow from './SliderRow.vue'
import Segmented from './Segmented.vue'
import AppButton from './AppButton.vue'
import AppSwitch from './AppSwitch.vue'

defineProps<{ original?: boolean }>()
const theme = computed(() => themeOf(settings.theme))

const customInput = ref('')
const availableFonts = ref<string[]>([])
const detectDone = ref(false)
const showAllFonts = ref(false)

// 当前是否使用了预设之外的字体
const isCustom = computed(() => !isPresetFont(settings.fontFamily))
const visibleFonts = computed(() => (showAllFonts.value ? availableFonts.value : availableFonts.value.slice(0, 6)))

watch(
  () => settings.fontFamily,
  (v) => {
    customInput.value = isPresetFont(v) ? '' : v
  },
  { immediate: true },
)

onMounted(() => {
  const found: string[] = []
  for (const name of FONT_CANDIDATES) {
    if (isFontAvailable(name)) found.push(name)
  }
  availableFonts.value = found
  detectDone.value = true
})

function set<K extends keyof typeof settings>(key: K, value: (typeof settings)[K]) {
  patchSettings({ [key]: value } as never)
}

function pickTheme(key: string) {
  patchSettings({ theme: key, bgColor: '', textColor: '' })
}

function applyFont(name: string) {
  const v = name.trim()
  if (!v) return
  patchSettings({ fontFamily: v })
}

const customBg = computed({
  get: () => settings.bgColor || theme.value.bg,
  set: (v: string) => patchSettings({ bgColor: v }),
})
const customFg = computed({
  get: () => settings.textColor || theme.value.fg,
  set: (v: string) => patchSettings({ textColor: v }),
})
const hasCustomColor = computed(() => !!settings.bgColor || !!settings.textColor)
</script>

<template>
  <div class="text-[var(--c-fg)]">
    <section class="mb-3 border-b border-[var(--c-line)] pb-3">
      <label class="field-row cursor-pointer">
        <span class="field-label">分页阅读</span>
        <AppSwitch label="分页阅读" :model-value="settings.paged" @update:model-value="set('paged', $event)" />
      </label>
      <p class="text-xs leading-relaxed text-[var(--c-muted)]">
        {{
          settings.paged ? '滚轮、左右键或左右滑动翻页，章末自动衔接下一章。' : '上下滚动阅读，左右键切换章节。'
        }}
      </p>
    </section>
    <!-- 主题 -->
    <section class="pb-3">
      <div class="eyebrow mb-2">背景主题</div>
      <div class="grid grid-cols-6 gap-1.5">
        <button
          v-for="t in THEMES"
          :key="t.key"
          type="button"
          class="relative flex h-11 cursor-pointer flex-col items-center justify-center rounded-[var(--radius-sm)] border transition"
          :class="
            settings.theme === t.key && !hasCustomColor
              ? 'border-[var(--c-accent)] ring-1 ring-[var(--c-accent)]'
              : 'border-[var(--c-line-strong)] hover:border-[var(--c-accent-line)]'
          "
          :style="{ background: t.bg }"
          :title="t.name"
          @click="pickTheme(t.key)"
        >
          <span class="font-serif text-[13px]" :style="{ color: t.fg }">文</span>
          <span class="mt-0.5 text-[9px] tracking-wide" :style="{ color: t.soft }">{{ t.name }}</span>
          <UIcon
            v-if="settings.theme === t.key && !hasCustomColor"
            name="i-lucide-check"
            class="absolute top-1 right-1 size-2.5"
            :style="{ color: t.fg }"
          />
        </button>
      </div>

      <div class="mt-2 flex items-center gap-1.5">
        <label class="input h-8 flex-1 cursor-pointer gap-2 px-2">
          <input
            v-model="customBg"
            type="color"
            class="size-[18px] cursor-pointer appearance-none rounded-[var(--radius-xs)] border-0 bg-transparent p-0"
          />
          <span class="text-[12px] text-[var(--c-muted)]">背景色</span>
        </label>
        <label class="input h-8 flex-1 cursor-pointer gap-2 px-2">
          <input
            v-model="customFg"
            type="color"
            class="size-[18px] cursor-pointer appearance-none rounded-[var(--radius-xs)] border-0 bg-transparent p-0"
          />
          <span class="text-[12px] text-[var(--c-muted)]">文字色</span>
        </label>
        <AppButton
          v-if="hasCustomColor"
          variant="ghost"
          size="sm"
          @click="patchSettings({ bgColor: '', textColor: '' })"
        >
          重置
        </AppButton>
      </div>
    </section>

    <div class="border-t border-[var(--c-line)]" />

    <!-- 字体 -->
    <section class="py-3">
      <div class="mb-2 flex items-baseline justify-between gap-2">
        <span class="eyebrow shrink-0">{{ original ? '备用字体' : '字体' }}</span>
        <span v-if="isCustom" class="truncate text-[11px] text-[var(--c-accent)]" :title="settings.fontFamily">
          自定义：{{ settings.fontFamily }}
        </span>
      </div>

      <div class="grid grid-cols-2 gap-1.5">
        <button
          v-for="f in FONTS"
          :key="f.key"
          type="button"
          class="flex min-h-[46px] cursor-pointer flex-col justify-center rounded-[var(--radius-md)] border px-2.5 py-1.5 text-left transition"
          :class="
            settings.fontFamily === f.key
              ? 'border-[var(--c-accent)] bg-[var(--c-accent-soft)]'
              : 'border-[var(--c-line-strong)] hover:border-[var(--c-accent-line)] hover:bg-[var(--c-hover)]'
          "
          @click="set('fontFamily', f.key)"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="truncate text-[13px] text-[var(--c-fg)]" :style="{ fontFamily: f.stack }">{{
              f.name
            }}</span>
            <UIcon
              v-if="settings.fontFamily === f.key"
              name="i-lucide-check"
              class="size-3 shrink-0 text-[var(--c-accent)]"
            />
          </div>
          <div class="mt-0.5 truncate text-[10px] text-[var(--c-subtle)]">{{ f.note }}</div>
        </button>
      </div>

      <!-- 自定义系统字体 -->
      <div class="mt-2 rounded-[var(--radius-md)] border border-dashed border-[var(--c-line-strong)] p-2">
        <div class="flex items-center gap-1.5">
          <input
            v-model="customInput"
            class="input input-sm min-w-0 flex-1"
            placeholder="输入本机字体名，如 微软雅黑"
            @keyup.enter="applyFont(customInput)"
          />
          <AppButton variant="primary" size="sm" :disabled="!customInput.trim()" @click="applyFont(customInput)">
            应用
          </AppButton>
        </div>

        <div v-if="availableFonts.length" class="mt-2">
          <div class="mb-1 text-[10px] text-[var(--c-subtle)]">本机已安装，点击直接使用</div>
          <div class="flex flex-wrap gap-1">
            <button
              v-for="name in visibleFonts"
              :key="name"
              type="button"
              class="flex h-6 cursor-pointer items-center rounded-full border px-2 text-[11px] transition"
              :class="
                settings.fontFamily === name
                  ? 'border-[var(--c-accent-line)] bg-[var(--c-accent-soft)] font-medium text-[var(--c-accent)]'
                  : 'border-[var(--c-line)] text-[var(--c-muted)] hover:border-[var(--c-line-strong)] hover:text-[var(--c-fg)]'
              "
              :style="{ fontFamily: buildStack(name) }"
              @click="applyFont(name)"
            >
              {{ name }}
            </button>
            <button
              v-if="!showAllFonts && availableFonts.length > 6"
              type="button"
              class="flex h-6 cursor-pointer items-center rounded-full border border-dashed border-[var(--c-line-strong)] px-2 text-[11px] text-[var(--c-subtle)] transition hover:text-[var(--c-fg)]"
              @click="showAllFonts = true"
            >
              +{{ availableFonts.length - 6 }}
            </button>
          </div>
        </div>
        <div v-else-if="detectDone" class="mt-2 text-[10px] leading-relaxed text-[var(--c-subtle)]">
          未检测到候选字体，可直接输入字体名。
        </div>

        <p class="mt-1.5 text-[10px] leading-relaxed text-[var(--c-faint)]">
          {{
            original
              ? '优先用书中字体，缺字或加载失败时用这里选的字体。'
              : '字体需安装在阅读设备上，偏好保存在当前浏览器。'
          }}
        </p>
      </div>
    </section>

    <div class="border-t border-[var(--c-line)]" />

    <!-- 字号与间距 -->
    <section class="py-2">
      <div class="eyebrow pt-1 pb-1">{{ original ? '基础字号 · 固定字号以原书为准' : '文字' }}</div>
      <SliderRow
        :model-value="settings.fontSize"
        :min="12"
        :max="40"
        label="字号"
        unit=" px"
        @update:model-value="set('fontSize', $event)"
      />
      <template v-if="!original">
        <SliderRow
          :model-value="settings.lineHeight"
          :min="1.2"
          :max="3"
          :step="0.05"
          label="行间距"
          :format="(v) => v.toFixed(2) + ' 倍'"
          @update:model-value="set('lineHeight', $event)"
        />
        <SliderRow
          :model-value="settings.paragraphSpacing"
          :min="0"
          :max="2.5"
          :step="0.05"
          label="段间距"
          :format="(v) => v.toFixed(2) + ' em'"
          @update:model-value="set('paragraphSpacing', $event)"
        />
        <SliderRow
          :model-value="settings.textIndent"
          :min="0"
          :max="4"
          :step="0.25"
          label="首行缩进"
          :format="(v) => (v === 0 ? '无缩进' : v.toFixed(2) + ' em')"
          @update:model-value="set('textIndent', $event)"
        />
        <SliderRow
          :model-value="settings.letterSpacing"
          :min="-0.05"
          :max="0.3"
          :step="0.005"
          label="字间距"
          :format="(v) => v.toFixed(3) + ' em'"
          @update:model-value="set('letterSpacing', $event)"
        />
        <div class="field-row pb-1">
          <span class="field-label">对齐</span>
          <div class="w-[152px]">
            <Segmented
              :model-value="settings.textAlign"
              :options="[
                { label: '两端', value: 'justify' },
                { label: '左对齐', value: 'left' },
              ]"
              compact
              @update:model-value="set('textAlign', String($event))"
            />
          </div>
        </div>
      </template>
    </section>

    <div class="border-t border-[var(--c-line)]" />

    <!-- 版心 -->
    <section class="py-2">
      <div class="eyebrow pt-1 pb-1">页面</div>
      <SliderRow
        :model-value="settings.pageMargin"
        :min="0"
        :max="180"
        :step="2"
        label="左右页边距"
        unit=" px"
        @update:model-value="set('pageMargin', $event)"
      />
      <SliderRow
        :model-value="settings.pageMarginTop"
        :min="0"
        :max="180"
        :step="2"
        label="上下页边距"
        unit=" px"
        @update:model-value="set('pageMarginTop', $event)"
      />
      <SliderRow
        :model-value="settings.maxWidth"
        :min="420"
        :max="1400"
        :step="20"
        label="版心宽度"
        unit=" px"
        @update:model-value="set('maxWidth', $event)"
      />
    </section>

    <div class="border-t border-[var(--c-line)]" />

    <section class="pt-2">
      <label class="field-row cursor-pointer">
        <span class="field-label">顶部阅读进度条</span>
        <AppSwitch
          label="顶部阅读进度条"
          :model-value="settings.showRuler"
          @update:model-value="set('showRuler', $event)"
        />
      </label>
      <label v-if="!original" class="field-row cursor-pointer">
        <span class="field-label">自动补全缺失标题</span>
        <AppSwitch
          label="自动补全缺失标题"
          :model-value="settings.chapterTitle"
          @update:model-value="set('chapterTitle', $event)"
        />
      </label>
      <p class="text-xs leading-relaxed text-[var(--c-muted)]">
        {{
          original
            ? '原书模式保留书内标题与样式，不额外补标题。'
            : '简洁模式仅在章首缺少标题时补全。关闭后只显示原文。'
        }}
      </p>
      <AppButton variant="ghost" size="sm" icon="i-lucide-rotate-ccw" class="mt-2 w-full" @click="resetSettings">
        恢复默认排版
      </AppButton>
    </section>
  </div>
</template>
