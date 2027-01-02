<script setup lang="ts">
import { computed } from 'vue'
import { FORM_THEMES, getFormTheme, themeSwatchStyle } from '@/utils/formThemes'

// TemplateSettingsPanel 展示未选中字段时的表单级提交设置、主题选择、隐藏定位摘要与快捷键说明。
const props = defineProps<{
  submitText: string
  successMessage: string
  theme: string
  locationEnabled: boolean
  locationTitle: string
  effectiveLocationField: string
  locationPrecision: number
  locationAllowManual: boolean
}>()

const emit = defineEmits<{
  (e: 'update:submitText', value: string): void
  (e: 'update:successMessage', value: string): void
  (e: 'update:theme', value: string): void
  (e: 'open-location'): void
}>()

const submitTextModel = computed({
  get: () => props.submitText,
  set: (value: string) => emit('update:submitText', value),
})
const successMessageModel = computed({
  get: () => props.successMessage,
  set: (value: string) => emit('update:successMessage', value),
})
const currentTheme = computed(() => getFormTheme(props.theme))
</script>

<template>
  <div class="inspector-body">
    <section class="inspector-section">
      <div class="section-title">提交设置</div>
      <el-form label-position="top" class="inspector-form" @submit.prevent>
        <el-form-item label="提交按钮文案">
          <el-input v-model="submitTextModel" placeholder="提交" maxlength="100" show-word-limit />
        </el-form-item>
        <el-form-item label="提交成功提示">
          <el-input
            v-model="successMessageModel"
            type="textarea"
            :rows="2"
            placeholder="提交成功"
            maxlength="500"
            show-word-limit
          />
        </el-form-item>
      </el-form>
    </section>

    <section class="inspector-section">
      <div class="section-title">表单主题</div>
      <div class="theme-summary">
        <span class="theme-summary-dot" :style="themeSwatchStyle(currentTheme)"></span>
        <div class="theme-summary-copy">
          <div class="theme-summary-name">{{ currentTheme.name }}</div>
          <div class="theme-summary-desc">{{ currentTheme.description }}</div>
        </div>
      </div>
      <div class="theme-chips">
        <button
          v-for="item in FORM_THEMES"
          :key="item.id"
          type="button"
          class="theme-chip"
          :class="{ active: theme === item.id }"
          @click="emit('update:theme', item.id)"
        >
          <span class="theme-chip-dot" :style="themeSwatchStyle(item)"></span>
          {{ item.name }}
        </button>
      </div>
      <p class="inspector-tip">顶部主题下拉可快速切换，主题将保存到 settings.theme 并同步到公开填表页。</p>
    </section>

    <section class="inspector-section">
      <div class="section-title">隐藏定位字段</div>
      <div class="location-summary" :class="{ enabled: locationEnabled }">
        <div class="location-summary-row">
          <span>状态</span>
          <el-tag
            size="small"
            :type="locationEnabled ? 'success' : 'info'"
            effect="plain"
          >
            {{ locationEnabled ? '已启用' : '未启用' }}
          </el-tag>
        </div>
        <template v-if="locationEnabled">
          <div class="location-summary-row">
            <span>字段标题</span>
            <strong>{{ locationTitle.trim() || '定位信息' }}</strong>
          </div>
          <div class="location-summary-row">
            <span>字段标识</span>
            <code class="mono">{{ effectiveLocationField }}</code>
          </div>
          <div class="location-summary-row">
            <span>小数位</span>
            <span>{{ locationPrecision }} 位</span>
          </div>
          <div class="location-summary-row">
            <span>手动填写</span>
            <span>{{ locationAllowManual ? '允许' : '不允许' }}</span>
          </div>
        </template>
        <p class="location-summary-desc">
          默认关闭，开启后公开填表页会在提交时尝试采集定位；字段不在表单中显示，定位失败不阻塞提交。
        </p>
        <el-button size="small" @click="emit('open-location')">
          {{ locationEnabled ? '编辑配置' : '开启并配置' }}
        </el-button>
      </div>
    </section>

    <section class="inspector-section">
      <div class="section-title">快捷键与操作</div>
      <ul class="shortcut-list">
        <li><kbd>↑</kbd>/<kbd>↓</kbd> 切换选中字段</li>
        <li><kbd>Alt</kbd>+<kbd>↑</kbd>/<kbd>↓</kbd> 调整字段顺序</li>
        <li><kbd>Ctrl/⌘</kbd>+<kbd>D</kbd> 复制选中字段</li>
        <li><kbd>Delete</kbd> 删除选中字段</li>
        <li><kbd>Esc</kbd> 取消选中</li>
      </ul>
      <p class="inspector-tip">
        左侧组件可拖入手机壳指定位置，也可点击添加到末尾；触屏可用字段工具栏按钮排序、复制和删除。
      </p>
    </section>
  </div>
</template>

<style scoped>
.inspector-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 12px 14px 16px;
}

.inspector-form :deep(.el-form-item) {
  margin-bottom: 14px;
}

.inspector-form :deep(.el-form-item__label) {
  margin-bottom: 4px;
  line-height: 1.4;
  font-size: 12px;
  color: var(--hb-muted);
}

.inspector-section {
  padding-bottom: 14px;
  margin-bottom: 14px;
  border-bottom: 1px solid var(--hb-border);
}

.inspector-section:last-child {
  border-bottom: none;
  margin-bottom: 0;
  padding-bottom: 0;
}

.section-title {
  margin-bottom: 10px;
  font-size: 13px;
  font-weight: 650;
  color: var(--hb-text);
}

.theme-summary {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  background: #f8fafc;
}

.theme-summary-dot {
  display: inline-block;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  border: 1px solid rgba(15, 23, 42, 0.15);
  flex-shrink: 0;
}

.theme-summary-copy {
  min-width: 0;
}

.theme-summary-name {
  font-size: 13px;
  font-weight: 650;
}

.theme-summary-desc {
  margin-top: 2px;
  font-size: 11px;
  color: var(--hb-muted);
  line-height: 1.5;
}

.theme-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 10px;
}

.theme-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 8px;
  border: 1px solid var(--hb-border);
  border-radius: 999px;
  background: #fff;
  color: var(--hb-text);
  font-size: 12px;
  line-height: 1.4;
  cursor: pointer;
  font-family: inherit;
}

.theme-chip:hover {
  border-color: #93c5fd;
}

.theme-chip.active {
  border-color: var(--hb-primary);
  background: var(--hb-primary-soft);
  color: var(--hb-primary);
  font-weight: 600;
}

.theme-chip-dot {
  display: inline-block;
  width: 11px;
  height: 11px;
  border-radius: 50%;
  border: 1px solid rgba(15, 23, 42, 0.15);
  flex-shrink: 0;
}

.inspector-tip {
  margin: 8px 0 0;
  color: var(--hb-muted);
  font-size: 11px;
  line-height: 1.65;
}

.location-summary {
  padding: 10px;
  border: 1px solid var(--hb-border);
  border-radius: 10px;
  background: #f8fafc;
}

.location-summary.enabled {
  border-color: #bbf7d0;
  background: #f0fdf4;
}

.location-summary-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 3px 0;
  font-size: 12px;
  color: var(--hb-muted);
  min-width: 0;
}

.location-summary-row strong,
.location-summary-row code {
  color: var(--hb-text);
  font-weight: 600;
  overflow-wrap: anywhere;
  text-align: right;
}

.location-summary-desc {
  margin: 7px 0 10px;
  color: var(--hb-muted);
  font-size: 11px;
  line-height: 1.6;
}

.shortcut-list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  color: var(--hb-muted);
}

kbd {
  display: inline-block;
  min-width: 20px;
  padding: 1px 5px;
  border: 1px solid var(--hb-border);
  border-bottom-width: 2px;
  border-radius: 5px;
  background: #f8fafc;
  color: var(--hb-text);
  font-size: 11px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-align: center;
}

@media (max-width: 1180px) {
  .inspector-body {
    overflow: visible;
  }
}
</style>
