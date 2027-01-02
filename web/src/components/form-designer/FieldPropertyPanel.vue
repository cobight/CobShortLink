<script setup lang="ts">
import { ElMessage } from 'element-plus'
import {
  addDesignerOption,
  fieldDisplayLabel,
  fieldPlaceholder,
  isOptionField,
  supportsPlaceholder,
  type DesignerField,
} from '@/utils/formDesigner'

// FieldPropertyPanel 编辑当前选中字段的基础信息、校验规则、选项、开关文案与布局样式。
const props = defineProps<{
  field: DesignerField
  index: number
  total: number
  fieldKeyError: string
  patternError: string
}>()

const emit = defineEmits<{
  (e: 'move', delta: number): void
  (e: 'duplicate'): void
  (e: 'remove'): void
}>()

function addOption() {
  if (!addDesignerOption(props.field)) {
    ElMessage.warning('每个字段最多配置 200 个选项')
  }
}

function removeOption(index: number) {
  props.field.options.splice(index, 1)
}
</script>

<template>
  <div class="inspector-body">
    <el-form label-position="top" class="inspector-form" @submit.prevent>
      <section class="inspector-section">
        <div class="section-title">基础信息</div>
        <el-form-item label="标签名称">
          <el-input
            v-model="field.title"
            maxlength="200"
            show-word-limit
            placeholder="字段标签"
            data-testid="prop-title"
          />
        </el-form-item>
        <el-form-item label="字段标识（field/name）" :error="fieldKeyError">
          <el-input
            v-model="field.field"
            maxlength="64"
            placeholder="字母开头，仅字母数字下划线"
            class="mono-input"
            data-testid="prop-field"
          />
        </el-form-item>
        <el-form-item label="字段说明（可选）">
          <el-input
            v-model="field.info"
            maxlength="500"
            placeholder="显示在字段下方的辅助说明"
          />
        </el-form-item>
        <el-form-item v-if="supportsPlaceholder(field)" label="占位提示">
          <el-input
            v-model="field.placeholder"
            maxlength="200"
            :placeholder="fieldPlaceholder(field)"
          />
        </el-form-item>
      </section>

      <section class="inspector-section">
        <div class="section-title">校验规则</div>
        <el-form-item>
          <div class="switch-row">
            <span>必填字段</span>
            <el-switch v-model="field.required" data-testid="prop-required" />
          </div>
        </el-form-item>
        <el-form-item v-if="field.required" label="必填提示文案（可选）">
          <el-input
            v-model="field.requiredMessage"
            maxlength="200"
            :placeholder="`${fieldDisplayLabel(field)}为必填项`"
          />
        </el-form-item>
        <el-form-item v-if="field.type === 'input'" label="预设校验">
          <el-select v-model="field.preset" style="width: 100%">
            <el-option label="无" value="" />
            <el-option label="手机号（11 位中国大陆手机）" value="phone" />
            <el-option label="身份证号（18 位校验码）" value="id_card" />
            <el-option label="邮箱格式" value="email" />
          </el-select>
        </el-form-item>
        <div
          v-if="field.type === 'input' || field.type === 'textarea'"
          class="form-grid-2"
        >
          <el-form-item label="最小长度">
            <el-input-number
              v-model="field.minlength"
              :min="0"
              :max="5000"
              :step="1"
              :precision="0"
              controls-position="right"
              placeholder="不限"
              style="width: 100%"
            />
          </el-form-item>
          <el-form-item label="最大长度">
            <el-input-number
              v-model="field.maxlength"
              :min="0"
              :max="5000"
              :step="1"
              :precision="0"
              controls-position="right"
              placeholder="不限"
              style="width: 100%"
            />
          </el-form-item>
        </div>
        <template v-if="field.type === 'number'">
          <div class="form-grid-2">
            <el-form-item label="最小值">
              <el-input-number
                v-model="field.min"
                :step="1"
                controls-position="right"
                placeholder="不限"
                style="width: 100%"
              />
            </el-form-item>
            <el-form-item label="最大值">
              <el-input-number
                v-model="field.max"
                :step="1"
                controls-position="right"
                placeholder="不限"
                style="width: 100%"
              />
            </el-form-item>
          </div>
          <el-form-item label="小数位数（0-10）">
            <el-input-number
              v-model="field.precision"
              :min="0"
              :max="10"
              :step="1"
              :precision="0"
              controls-position="right"
              placeholder="不限"
              style="width: 100%"
            />
          </el-form-item>
        </template>
        <template
          v-if="field.type === 'input' || field.type === 'textarea'"
        >
          <el-form-item label="正则校验（可选）" :error="patternError">
            <el-input
              v-model="field.pattern"
              placeholder="例如 ^[A-Za-z0-9]+$"
              class="mono-input"
            />
          </el-form-item>
          <el-form-item v-if="field.pattern.trim()" label="正则校验失败提示（可选）">
            <el-input
              v-model="field.patternMessage"
              maxlength="200"
              placeholder="格式不正确"
            />
          </el-form-item>
        </template>
      </section>

      <section v-if="isOptionField(field)" class="inspector-section">
        <div class="section-head-row">
          <div class="section-title">选项设置</div>
          <el-button size="small" data-testid="add-option" @click="addOption">
            ＋ 添加选项
          </el-button>
        </div>
        <div
          v-if="field.type === 'radio' || field.type === 'checkbox'"
          class="direction-row"
        >
          <span>排列方向</span>
          <el-radio-group v-model="field.direction" size="small">
            <el-radio-button value="horizontal">横向</el-radio-button>
            <el-radio-button value="vertical">纵向</el-radio-button>
          </el-radio-group>
        </div>
        <div class="option-editor-list">
          <div
            v-for="(option, optionIndex) in field.options"
            :key="optionIndex"
            class="option-editor-row"
          >
            <span class="option-index">{{ optionIndex + 1 }}</span>
            <el-input
              v-model="option.label"
              placeholder="选项标签"
              maxlength="200"
              data-testid="option-label"
            />
            <el-input
              v-model="option.value"
              placeholder="选项值"
              maxlength="100"
              data-testid="option-value"
            />
            <el-checkbox v-model="option.disabled" title="禁用该选项">禁用</el-checkbox>
            <el-button text type="danger" size="small" @click="removeOption(optionIndex)">
              删除
            </el-button>
          </div>
        </div>
        <div v-if="!field.options.length" class="empty-options">
          至少添加一个选项，否则无法保存。
        </div>
      </section>

      <section v-if="field.type === 'switch'" class="inspector-section">
        <div class="section-title">开关文案</div>
        <div class="form-grid-2">
          <el-form-item label="开启文案">
            <el-input v-model="field.activeText" maxlength="20" placeholder="是" />
          </el-form-item>
          <el-form-item label="关闭文案">
            <el-input v-model="field.inactiveText" maxlength="20" placeholder="否" />
          </el-form-item>
        </div>
      </section>

      <section class="inspector-section">
        <div class="section-title">布局与样式</div>
        <el-form-item label="字段宽度（可选）">
          <el-input
            v-model="field.width"
            maxlength="32"
            placeholder="例如 50% 或 240px"
          />
        </el-form-item>
      </section>
    </el-form>

    <div class="inspector-actions">
      <el-button size="small" :disabled="index <= 0" @click="emit('move', -1)">
        上移
      </el-button>
      <el-button
        size="small"
        :disabled="index >= total - 1"
        @click="emit('move', 1)"
      >
        下移
      </el-button>
      <el-button size="small" @click="emit('duplicate')">复制</el-button>
      <el-button size="small" type="danger" plain @click="emit('remove')">删除</el-button>
    </div>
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

.section-head-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}

.section-head-row .section-title {
  margin-bottom: 0;
}

.switch-row {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  color: var(--hb-text);
}

.form-grid-2 {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 10px;
}

.mono-input :deep(input) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12.5px;
}

.direction-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 12px;
  color: var(--hb-muted);
}

.option-editor-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.option-editor-row {
  display: grid;
  grid-template-columns: 18px minmax(0, 1.15fr) minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 5px;
}

.option-index {
  color: var(--hb-muted);
  font-size: 11px;
  text-align: center;
}

.option-editor-row :deep(.el-checkbox__label) {
  font-size: 12px;
}

.option-editor-row :deep(.el-button) {
  padding-left: 4px;
  padding-right: 4px;
}

.empty-options {
  padding: 8px 10px;
  border: 1px dashed #fca5a5;
  border-radius: 8px;
  color: #b91c1c;
  background: #fef2f2;
  font-size: 12px;
}

.inspector-actions {
  position: sticky;
  bottom: -16px;
  margin: 12px -14px -16px;
  padding: 10px 14px;
  display: flex;
  gap: 8px;
  background: rgba(255, 255, 255, 0.96);
  border-top: 1px solid var(--hb-border);
}

.inspector-actions .el-button {
  flex: 1;
  margin-left: 0;
}

@media (max-width: 1180px) {
  .inspector-body {
    overflow: visible;
  }

  .inspector-actions {
    position: static;
    bottom: auto;
    margin: 12px 0 0;
  }
}

@media (max-width: 760px) {
  .option-editor-row {
    grid-template-columns: 16px minmax(0, 1fr) minmax(0, 1fr);
  }

  .option-editor-row :deep(.el-checkbox) {
    grid-column: 2;
  }

  .option-editor-row :deep(.el-button) {
    grid-column: 3;
    justify-self: end;
  }
}
</style>
