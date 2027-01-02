<script setup lang="ts">
import { computed } from 'vue'

// VersionConflictDialog 展示模板乐观锁 409 冲突说明，并将三种处理动作转发给页面。
const props = withDefaults(
  defineProps<{
    modelValue: boolean
    message: string
    currentVersion?: number | null
    acting?: boolean
    saving?: boolean
  }>(),
  {
    currentVersion: null,
    acting: false,
    saving: false,
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'cancel'): void
  (e: 'load-latest'): void
  (e: 'save-as-new'): void
}>()

const open = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
</script>

<template>
  <el-dialog
    v-model="open"
    title="模板版本冲突"
    width="min(560px, 94vw)"
    append-to-body
    :close-on-click-modal="false"
    class="template-conflict-dialog"
    data-testid="template-conflict-dialog"
  >
    <div class="conflict-dialog-body">
      <el-alert
        :title="message"
        type="warning"
        show-icon
        :closable="false"
        data-testid="template-conflict-message"
      />
      <p class="muted conflict-dialog-tip">
        你的本地修改尚未丢失，仍保留在编辑器中。请选择如何处理：
      </p>
      <ul class="conflict-dialog-options">
        <li>
          <strong>加载最新版本：</strong>放弃本地修改并重新加载服务端最新内容（v{{
            currentVersion ?? ''
          }}）。
        </li>
        <li>
          <strong>将我的修改另存为新模板：</strong>基于当前本地草稿创建新模板，原模板保持他人的最新版本。
        </li>
        <li><strong>取消：</strong>关闭弹窗继续编辑本地草稿，之后保存仍会提示冲突。</li>
      </ul>
    </div>
    <template #footer>
      <div class="conflict-dialog-footer">
        <el-button
          :disabled="acting"
          data-testid="template-conflict-cancel"
          @click="emit('cancel')"
        >
          取消
        </el-button>
        <el-button
          :loading="acting"
          :disabled="saving"
          data-testid="template-conflict-save-as"
          @click="emit('save-as-new')"
        >
          将我的修改另存为新模板
        </el-button>
        <el-button
          type="primary"
          :loading="acting"
          :disabled="saving"
          data-testid="template-conflict-load-latest"
          @click="emit('load-latest')"
        >
          加载最新版本
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<style scoped>
.conflict-dialog-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.conflict-dialog-tip {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
}

.conflict-dialog-options {
  margin: 0;
  padding-left: 18px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--hb-text);
}

.conflict-dialog-footer {
  display: flex;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
