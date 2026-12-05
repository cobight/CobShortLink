<script setup lang="ts">
defineProps<{ mode: string }>()
</script>

<template>
  <el-tag v-if="mode === 'image'" size="small" type="success" effect="light">图片</el-tag>
  <el-tag v-else size="small" type="primary" effect="light">跳转</el-tag>
</template>
