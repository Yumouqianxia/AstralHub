<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { getTauriWindow } from "../../utils/tauriWindow";

const isMaximized = ref(false);
let resizeTimer = 0;

async function syncMaximized() {
  const win = getTauriWindow();
  if (!win) return;
  try {
    isMaximized.value = await win.isMaximized();
  } catch {
    // ignore if capability unavailable
  }
}

function onWindowResize() {
  if (resizeTimer) window.clearTimeout(resizeTimer);
  resizeTimer = window.setTimeout(() => void syncMaximized(), 60);
}

function onDragMouseDown(e: MouseEvent) {
  if (e.button !== 0) return;
  const target = e.target as HTMLElement | null;
  if (target?.closest(".tb-win-ctl")) return;
  const win = getTauriWindow();
  if (!win) return;
  if (e.detail === 2) {
    void win.toggleMaximize().then(syncMaximized);
  } else {
    void win.startDragging();
  }
}

async function onMinimize() {
  const win = getTauriWindow();
  if (win) await win.minimize().catch(() => {});
}

async function onToggleMaximize() {
  const win = getTauriWindow();
  if (!win) return;
  await win.toggleMaximize().catch(() => {});
  await syncMaximized();
}

async function onClose() {
  const win = getTauriWindow();
  if (win) await win.close().catch(() => {});
}

onMounted(() => {
  void syncMaximized();
  window.addEventListener("resize", onWindowResize);
});

onBeforeUnmount(() => {
  window.removeEventListener("resize", onWindowResize);
  if (resizeTimer) window.clearTimeout(resizeTimer);
});
</script>

<template>
  <div
    class="win-titlebar"
    @mousedown="onDragMouseDown"
  >
    <div class="win-titlebar-left">
      <svg class="win-titlebar-logo" viewBox="0 0 64 64" fill="none" aria-hidden="true">
        <rect x="2" y="2" width="60" height="60" rx="16" fill="var(--bg-raised)" stroke="var(--border)" stroke-width="2" />
        <ellipse cx="32" cy="32" rx="22" ry="9" stroke="var(--accent-text)" stroke-width="2.4" opacity=".62" transform="rotate(-24 32 32)" />
        <path d="M32 12 35 29 52 32 35 35 32 52 29 35 12 32 29 29Z" fill="var(--accent)" />
        <circle cx="32" cy="32" r="4.4" fill="var(--brand-gold)" />
      </svg>
      <span class="win-titlebar-name">星枢 AstralHub</span>
    </div>

    <div class="win-titlebar-spacer" />

    <div class="tb-win-ctl">
      <button
        type="button"
        class="tb-win-btn"
        title="最小化"
        aria-label="最小化"
        @click="onMinimize"
      >
        <svg viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2">
          <path d="M2 6h8" />
        </svg>
      </button>
      <button
        type="button"
        class="tb-win-btn"
        :title="isMaximized ? '还原' : '最大化'"
        :aria-label="isMaximized ? '还原' : '最大化'"
        @click="onToggleMaximize"
      >
        <svg v-if="!isMaximized" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2">
          <rect x="2" y="2" width="8" height="8" rx="1" />
        </svg>
        <svg v-else viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.2">
          <rect x="2" y="3.5" width="6.5" height="6.5" rx="0.8" />
          <path d="M4 3.5V2.5a.8.8 0 0 1 .8-.8H9.5a.8.8 0 0 1 .8.8v4.7a.8.8 0 0 1-.8.8H8.5" />
        </svg>
      </button>
      <button
        type="button"
        class="tb-win-btn close"
        title="隐藏到系统托盘"
        aria-label="隐藏到系统托盘"
        @click="onClose"
      >
        <svg viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round">
          <path d="M2.5 2.5l7 7M9.5 2.5l-7 7" />
        </svg>
      </button>
    </div>
  </div>
</template>
