<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";

const props = defineProps<{
  modelValue: string;
  disabled?: boolean;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
}>();

const recording = ref(false);
const hint = ref("点击修改");
const rootRef = ref<HTMLButtonElement | null>(null);

function normalizeRecordedKey(e: KeyboardEvent): string | null {
  const raw = e.key || "";
  if (raw === "Escape") return null;
  if (["Control", "Shift", "Alt", "Meta", "Process", "Dead"].includes(raw)) return "";
  if (raw === " ") return "space";
  if (/^F([1-9]|1[0-2])$/i.test(raw)) return raw.toLowerCase();
  if (raw.length === 1) return raw.toLowerCase();
  const map: Record<string, string> = {
    Tab: "tab",
    Enter: "enter",
    Backspace: "backspace",
    Delete: "delete",
    Insert: "insert",
    Home: "home",
    End: "end",
    PageUp: "pageup",
    PageDown: "pagedown",
    ArrowUp: "up",
    ArrowDown: "down",
    ArrowLeft: "left",
    ArrowRight: "right",
    CapsLock: "capslock",
  };
  return map[raw] || raw.toLowerCase();
}

function formatKeyCap(val: string): string {
  const s = String(val ?? "").trim();
  if (!s) return "未绑定";
  if (s === " ") return "SPACE";
  return s.toUpperCase();
}

function stopRecording(restore = true) {
  if (!recording.value) return;
  recording.value = false;
  if (restore) hint.value = "点击修改";
  window.removeEventListener("keydown", onKeyDown, true);
  window.removeEventListener("mousedown", onOutsideClick, true);
}

function onOutsideClick(e: MouseEvent) {
  if (rootRef.value && !rootRef.value.contains(e.target as Node)) {
    stopRecording(true);
  }
}

function onKeyDown(e: KeyboardEvent) {
  e.preventDefault();
  e.stopPropagation();
  const mapped = normalizeRecordedKey(e);
  if (mapped === null) {
    stopRecording(true);
    return;
  }
  if (!mapped) return;
  stopRecording(false);
  hint.value = "已更新";
  if (mapped !== String(props.modelValue ?? "").toLowerCase()) {
    emit("update:modelValue", mapped);
  }
  window.setTimeout(() => {
    hint.value = "点击修改";
  }, 900);
}

function toggleRecord() {
  if (props.disabled) return;
  if (recording.value) {
    stopRecording(true);
    return;
  }
  recording.value = true;
  hint.value = "请按键…";
  window.addEventListener("keydown", onKeyDown, true);
  window.addEventListener("mousedown", onOutsideClick, true);
}

onBeforeUnmount(() => {
  stopRecording(false);
});
</script>

<template>
  <button
    ref="rootRef"
    type="button"
    class="keycap"
    :class="{ rec: recording }"
    :disabled="disabled"
    @click.prevent="toggleRecord"
  >
    <b>{{ formatKeyCap(modelValue) }}</b>
    <small>{{ hint }}</small>
  </button>
</template>
