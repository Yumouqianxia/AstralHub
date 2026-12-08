<script setup lang="ts">
import { computed } from "vue";
import { useAppStore } from "../../stores/useAppStore";
import { useConsoleStore } from "../../stores/useConsoleStore";
import { useMarketStore, isMarketJobRunning } from "../../stores/useMarketStore";
import AppIcon from "../ui/AppIcon.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const marketStore = useMarketStore();

const hostLabel = computed(() => window.location.host || "127.0.0.1:18768");

const engineDotClass = computed(() => {
  if (consoleStore.consoleOffline) return "err";
  if (consoleStore.snapshot?.status.running) return "run";
  if (consoleStore.snapshot?.status.engineHubConnected) return "ok";
  if (consoleStore.engineInfo?.state === "editor" || consoleStore.engineInfo?.state === "connecting") return "warn";
  return "err";
});

const mirrorLabel = computed(() => (marketStore.officialMirror === "github" ? "GitHub" : "CNB"));
</script>

<template>
  <footer class="statusbar">
    <span class="sb-item mono sb-hide">
      <span class="dot" :class="consoleStore.consoleOffline ? 'err' : 'ok'" />
      <span>{{ hostLabel }}</span>
    </span>

    <button type="button" class="sb-item" @click="app.openSettings('engine')">
      <span class="dot" :class="engineDotClass" />
      <span>{{ consoleStore.snapshot?.status.engineHubConnected ? "Yotta 在线" : "Yotta 未就绪" }}</span>
    </button>

    <button
      v-if="consoleStore.snapshot?.status.running"
      type="button"
      class="sb-item sb-run"
      @click="app.activePage = 'workbench'"
    >
      <AppIcon name="play" size="xs" fill />
      <span>
        {{ consoleStore.activeRunningTask?.title || consoleStore.snapshot.status.activeTaskId }}
        <template v-if="consoleStore.snapshot.status.activeStage">
          · {{ consoleStore.snapshot.status.activeStage }}
        </template>
      </span>
    </button>

    <button
      v-if="isMarketJobRunning(marketStore.activeJob)"
      type="button"
      class="sb-item sb-run"
      @click="app.activePage = 'market'"
    >
      <AppIcon name="download" size="xs" />
      <span class="mono">
        {{ marketStore.activeJob?.entryName }} {{ marketStore.activeJob?.percent ?? 0 }}%
      </span>
    </button>

    <div class="sb-spacer" />

    <span v-if="app.saveState === 'saving'" class="sb-item">
      <span>保存中…</span>
    </span>
    <span v-else-if="app.saveState === 'saved'" class="sb-item sb-hide">
      <span class="mono">已保存 {{ app.saveTimeText }}</span>
    </span>

    <button
      type="button"
      class="sb-item mono sb-hide"
      title="切换扩展市场下载源线路"
      @click="app.openModal('market-sources')"
    >
      <AppIcon name="globe" size="xs" />
      <span>{{ mirrorLabel }}</span>
    </button>

    <button type="button" class="sb-item mono" @click="app.openSettings('update')">
      {{ app.appVersion }}
    </button>
  </footer>
</template>
