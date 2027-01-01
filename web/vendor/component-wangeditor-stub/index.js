import { defineComponent, h } from 'vue'

// 设计器未启用富文本组件；保留最小可渲染组件，避免打包或运行时缺少导出。
export default defineComponent({
  name: 'FcEditor',
  props: {
    modelValue: { type: String, default: '' },
  },
  emits: ['update:modelValue'],
  render() {
    return h('div', { class: 'fc-editor-stub' })
  },
})
