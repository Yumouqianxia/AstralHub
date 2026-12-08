<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import QueueSidebar from "../workbench/QueueSidebar.vue";
import TaskInspector from "../workbench/TaskInspector.vue";
import LogTerminal from "../workbench/LogTerminal.vue";

const logHeight = ref(216);
const logCollapsed = ref(false);
const dragging = ref(false);
let startY = 0;
let startH = 216;

function onSplitterDown(e: MouseEvent) {
  if (logCollapsed.value) {
    logCollapsed.value = false;
  }
  dragging.value = true;
  startY = e.clientY;
  startH = logHeight.value;
  window.addEventListener("mousemove", onMouseMove);
  window.addEventListener("mouseup", onMouseUp);
}

function onMouseMove(e: MouseEvent) {
  if (!dragging.value) return;
  const delta = startY - e.clientY;
  logHeight.value = Math.max(110, Math.min(520, startH + delta));
}

function onMouseUp() {
  dragging.value = false;
  window.removeEventListener("mousemove", onMouseMove);
  window.removeEventListener("mouseup", onMouseUp);
}

onBeforeUnmount(onMouseUp);
</script>

<template>
  <div class="page wb">
    <QueueSidebar />
    <div class="insp-wrap">
      <TaskInspector />
      <div
        class="splitter"
        :class="{ drag: dragging }"
        title="拖拽调整日志区高度"
        @mousedown.prevent="onSplitterDown"
      />
      <LogTerminal v-model:collapsed="logCollapsed" :height="logHeight" />
    </div>
  </div>
</template>
