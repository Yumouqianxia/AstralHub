<script setup lang="ts">
import AppIcon from "../ui/AppIcon.vue";

defineProps<{
  active: boolean;
}>();
</script>

<template>
  <div v-if="active" class="dropzone">
    <div class="box">
      <AppIcon name="upload" />
      <h3 style="font-size: 14px; font-weight: 600; color: var(--text-primary)">释放以导入资源包</h3>
      <p style="font-size: 12px; color: var(--text-secondary)">
        支持 <code>.zip</code> 游戏整合包、<code>.yotta-workflow</code> 工作流或 <code>.ynp</code> 插件
      </p>
    </div>
  </div>
</template>
