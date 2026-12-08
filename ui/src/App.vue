<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { useAppStore } from "./stores/useAppStore";
import { useConsoleStore } from "./stores/useConsoleStore";
import { useInboxStore } from "./stores/useInboxStore";
import { useMarketStore } from "./stores/useMarketStore";
import { useUpdaterStore } from "./stores/useUpdaterStore";

import SvgSprite from "./components/ui/SvgSprite.vue";
import ToastHost from "./components/ui/ToastHost.vue";
import SpaceRail from "./components/shell/SpaceRail.vue";
import WindowTitleBar from "./components/shell/WindowTitleBar.vue";
import TopBar from "./components/shell/TopBar.vue";
import { isTauriDesktop } from "./utils/tauriWindow";
import StatusBar from "./components/shell/StatusBar.vue";
import CommandPalette from "./components/shell/CommandPalette.vue";
import GlobalDropOverlay from "./components/shell/GlobalDropOverlay.vue";

import WorkbenchView from "./components/views/WorkbenchView.vue";
import FlowPreviewView from "./components/views/FlowPreviewView.vue";
import MarketView from "./components/views/MarketView.vue";
import InboxView from "./components/views/InboxView.vue";

import TargetWindowModal from "./modals/TargetWindowModal.vue";
import SettingsModal from "./modals/SettingsModal.vue";
import GameSpaceModal from "./modals/GameSpaceModal.vue";
import MountTaskModal from "./modals/MountTaskModal.vue";
import MarketPlanModal from "./modals/MarketPlanModal.vue";
import MarketSourcesModal from "./modals/MarketSourcesModal.vue";
import MarketAccountModal from "./modals/MarketAccountModal.vue";
import MarketPublishModal from "./modals/MarketPublishModal.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const inboxStore = useInboxStore();
const marketStore = useMarketStore();
const updaterStore = useUpdaterStore();

const isDesktop = ref(isTauriDesktop());
const fileDragActive = ref(false);
let dragDepth = 0;
let updaterBadgeTimer = 0;
let updaterInterval = 0;

function hasFiles(e: DragEvent): boolean {
  return !!e.dataTransfer && Array.from(e.dataTransfer.types || []).includes("Files");
}

function onDragEnter(e: DragEvent) {
  if (!hasFiles(e)) return;
  e.preventDefault();
  dragDepth++;
  fileDragActive.value = true;
}

function onDragOver(e: DragEvent) {
  if (!hasFiles(e)) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
}

function onDragLeave(e: DragEvent) {
  if (!hasFiles(e)) return;
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0) fileDragActive.value = false;
}

function onDrop(e: DragEvent) {
  if (!hasFiles(e)) return;
  e.preventDefault();
  dragDepth = 0;
  fileDragActive.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (file) {
    void consoleStore.importPackFile(file);
  }
}

function onGlobalKeyDown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    if (app.activeModal === "palette") app.closeModal();
    else app.openModal("palette");
    return;
  }
  if (e.key === "Escape" && app.activeModal) {
    app.closeModal();
  }
}

onMounted(() => {
  void app.initVersion();
  consoleStore.startPolling();
  void inboxStore.loadConfig(true);
  marketStore.initMarketCenter();

  updaterBadgeTimer = window.setTimeout(() => void updaterStore.loadStatus(true), 8000);
  updaterInterval = window.setInterval(() => void updaterStore.loadStatus(true), 60000);

  window.addEventListener("keydown", onGlobalKeyDown);
  window.addEventListener("dragenter", onDragEnter);
  window.addEventListener("dragover", onDragOver);
  window.addEventListener("dragleave", onDragLeave);
  window.addEventListener("drop", onDrop);
});

onBeforeUnmount(() => {
  consoleStore.stopPolling();
  marketStore.stopJobPolling();
  marketStore.stopPublishPolling();
  marketStore.stopDevicePolling();
  updaterStore.stopPolling();
  if (updaterBadgeTimer) window.clearTimeout(updaterBadgeTimer);
  if (updaterInterval) window.clearInterval(updaterInterval);
  window.removeEventListener("keydown", onGlobalKeyDown);
  window.removeEventListener("dragenter", onDragEnter);
  window.removeEventListener("dragover", onDragOver);
  window.removeEventListener("dragleave", onDragLeave);
  window.removeEventListener("drop", onDrop);
});
</script>

<template>
  <SvgSprite />
  <div
    class="app"
    :class="{ theming: app.theming, 'has-titlebar': isDesktop }"
    :data-theme="app.resolvedTheme"
    :data-density="app.density"
  >
    <WindowTitleBar v-if="isDesktop" />
    <SpaceRail />

    <div class="main">
      <TopBar />
      <div class="content">
        <WorkbenchView v-if="app.activePage === 'workbench'" />
        <FlowPreviewView v-else-if="app.activePage === 'flow'" />
        <MarketView v-else-if="app.activePage === 'market'" />
        <InboxView v-else />
      </div>
      <StatusBar />
    </div>

    <!-- Modals & Overlays -->
    <CommandPalette v-if="app.activeModal === 'palette'" />
    <TargetWindowModal v-else-if="app.activeModal === 'target'" />
    <SettingsModal v-else-if="app.activeModal === 'settings'" />
    <GameSpaceModal v-else-if="app.activeModal === 'game'" />
    <MountTaskModal v-else-if="app.activeModal === 'mount'" />
    <MarketPlanModal v-else-if="app.activeModal === 'market-plan'" />
    <MarketSourcesModal v-else-if="app.activeModal === 'market-sources'" />
    <MarketAccountModal v-else-if="app.activeModal === 'market-account'" />
    <MarketPublishModal v-else-if="app.activeModal === 'market-publish'" />

    <GlobalDropOverlay :active="fileDragActive" />
    <ToastHost />
  </div>
</template>
