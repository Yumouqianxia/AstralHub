<script setup lang="ts">
import { useAppStore } from "../../stores/useAppStore";
import AppIcon from "./AppIcon.vue";

const app = useAppStore();
</script>

<template>
  <div class="toasts" aria-live="polite">
    <div
      v-for="t in app.toasts"
      :key="t.id"
      class="toast"
      :class="{ warn: t.type === 'warn', err: t.type === 'error' }"
    >
      <AppIcon
        :name="t.type === 'error' ? 'err' : t.type === 'warn' ? 'alert' : 'ok'"
        size="sm"
      />
      <span>{{ t.message }}</span>
    </div>
  </div>
</template>
