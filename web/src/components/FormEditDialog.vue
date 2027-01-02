<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { ApiError } from '@/api'
import { formApi } from '@/api/forms'
import type { FormItem } from '@/types'

const props = withDefaults(
  defineProps<{ modelValue: boolean; form?: FormItem | null }>(),
  { form: null },
)
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', form: FormItem): void
  (e: 'open-notification', form: FormItem): void
}>()

const saving = ref(false)
const error = ref('')
const state = reactive({
  name: '',
  description: '',
  allowEdit: true,
  status: 1,
})

function resetFromForm(form: FormItem | null) {
  state.name = form?.name || ''
  state.description = form?.description || ''
  state.allowEdit = form?.allowEdit ?? true
  state.status = form?.status ?? 1
  error.value = ''
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) resetFromForm(props.form)
  },
  { immediate: true },
)

async function submit() {
  if (saving.value || !props.form) return
  error.value = ''
  const name = state.name.trim()
  if (!name) {
    error.value = '请输入表单名称'
    return
  }
  if (Array.from(name).length > 100) {
    error.value = '表单名称不能超过 100 个字符'
    return
  }
  const description = state.description.trim()
  if (Array.from(description).length > 2000) {
    error.value = '表单描述不能超过 2000 个字符'
    return
  }
  saving.value = true
  try {
    const res = await formApi.updateForm(props.form.id, {
      name,
      description,
      allowEdit: state.allowEdit,
      status: state.status,
    })
    ElMessage.success('表单设置已保存')
    emit('saved', res.form)
    emit('update:modelValue', false)
  } catch (e) {
    error.value = e instanceof ApiError ? e.message : '保存表单设置失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="编辑表单"
    width="580px"
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form label-position="top">
      <el-form-item label="表单名称" required>
        <el-input v-model="state.name" maxlength="100" show-word-limit placeholder="请输入表单名称" />
      </el-form-item>
      <el-form-item label="表单描述">
        <el-input
          v-model="state.description"
          type="textarea"
          :rows="4"
          maxlength="2000"
          show-word-limit
          placeholder="可选，展示在公开填表页顶部和后台列表中"
        />
      </el-form-item>
      <el-form-item label="允许修改提交">
        <el-switch v-model="state.allowEdit" active-text="允许" inactive-text="不允许" />
      </el-form-item>
      <el-form-item label="表单状态">
        <el-switch v-model="state.status" :active-value="1" :inactive-value="0" active-text="启用" inactive-text="停用" />
        <div v-if="state.status === 0" class="muted status-hint">
          停用后公开页与公开接口将返回 410；关联短链会保留，重新启用后恢复访问。
        </div>
      </el-form-item>
      <div class="muted" style="font-size: 12px; line-height: 1.7">
        表单字段来自创建时的模板快照，编辑元数据不会改变字段结构；密码、二维码与企业微信通知请在列表操作中单独维护。
      </div>
      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon style="margin-top: 12px" />
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button v-if="props.form" data-testid="edit-open-notification" @click="emit('open-notification', props.form)">
        企业微信通知
      </el-button>
      <el-button type="primary" :loading="saving" @click="submit">保存</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.status-hint {
  width: 100%;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.6;
}
</style>
