export interface FormThemeOption {
  id: string
  name: string
  description: string
  accent: string
  background: string
  isDark?: boolean
}

export const DEFAULT_FORM_THEME = 'blue'

export const FORM_THEMES: FormThemeOption[] = [
  {
    id: 'blue',
    name: '默认蓝',
    description: '清爽蓝白配色，适合大多数通用表单',
    accent: '#2563eb',
    background: '#eef4ff',
  },
  {
    id: 'sakura',
    name: '樱花粉',
    description: '柔和粉色与暖白卡片，适合活动报名',
    accent: '#e11d74',
    background: '#fff1f6',
  },
  {
    id: 'dark',
    name: '暗黑',
    description: '深色背景与高对比文字，夜间场景友好',
    accent: '#60a5fa',
    background: '#0b1220',
    isDark: true,
  },
  {
    id: 'white',
    name: '简约白',
    description: '黑白极简风格，突出内容与表单结构',
    accent: '#111827',
    background: '#f8fafc',
  },
  {
    id: 'mint',
    name: '薄荷绿',
    description: '清新绿色调，适合健康与自然主题',
    accent: '#0d9488',
    background: '#ecfdf5',
  },
  {
    id: 'orange',
    name: '暖橙',
    description: '温暖橙色与米白背景，适合节日与促销',
    accent: '#ea580c',
    background: '#fff7ed',
  },
]

const THEME_IDS = new Set(FORM_THEMES.map((theme) => theme.id))

// normalizeFormTheme 将未知或缺失的主题回退为默认蓝主题。
export function normalizeFormTheme(value: unknown): string {
  if (typeof value === 'string' && THEME_IDS.has(value)) return value
  return DEFAULT_FORM_THEME
}

// getFormTheme 返回主题元信息，未知主题回退默认主题。
export function getFormTheme(value: unknown): FormThemeOption {
  const id = normalizeFormTheme(value)
  return FORM_THEMES.find((theme) => theme.id === id) || FORM_THEMES[0]
}

// themeSwatchStyle 返回主题色块的渐变背景内联样式。
export function themeSwatchStyle(item: FormThemeOption): { background: string } {
  return {
    background: `linear-gradient(135deg, ${item.accent} 0 52%, ${item.background} 52% 100%)`,
  }
}
