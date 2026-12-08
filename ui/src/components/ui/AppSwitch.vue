<script setup lang="ts">
defineProps<{
  modelValue: boolean;
  disabled?: boolean;
  title?: string;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: boolean];
}>();

function onChange(e: Event) {
  emit("update:modelValue", (e.target as HTMLInputElement).checked);
}
</script>

<template>
  <label class="sw" :title="title" @click.stop>
    <input type="checkbox" :checked="modelValue" :disabled="disabled" @change="onChange" />
    <span />
  </label>
</template>
