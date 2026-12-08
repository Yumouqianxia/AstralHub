<script setup lang="ts">
defineProps<{
  name: string;
  size?: "xs" | "sm" | "md" | "lg";
  fill?: boolean;
}>();
</script>

<template>
  <svg
    class="ico"
    :class="[
      size && size !== 'md' ? size : '',
      fill ? 'fill' : '',
    ]"
    aria-hidden="true"
  >
    <use :href="`#i-${name}`" />
  </svg>
</template>
