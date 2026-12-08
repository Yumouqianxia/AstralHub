<script setup lang="ts">
import AppIcon from "./AppIcon.vue";

defineProps<{
  checked: boolean;
  mixed?: boolean;
  disabled?: boolean;
  title?: string;
}>();

const emit = defineEmits<{
  toggle: [];
}>();
</script>

<template>
  <button
    type="button"
    class="check"
    :class="{ on: checked && !mixed, mixed: !!mixed, disabled: !!disabled }"
    role="checkbox"
    :aria-checked="mixed ? 'mixed' : checked ? 'true' : 'false'"
    :disabled="disabled"
    :title="title"
    @click.stop="emit('toggle')"
  >
    <AppIcon v-if="checked && !mixed" name="check" />
  </button>
</template>
