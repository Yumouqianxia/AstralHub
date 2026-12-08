<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useAppStore, type ThemeMode } from "../../stores/useAppStore";
import { useConsoleStore } from "../../stores/useConsoleStore";
import AppIcon from "../ui/AppIcon.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const themeMenuOpen = ref(false);
const menuHostRef = ref<HTMLElement | null>(null);

const enginePill = computed(() => {
  if (consoleStore.consoleOffline) {
    return { cls: "err", text: "控台离线", sub: "" };
  }
  const st = consoleStore.snapshot?.status;
  const eng = consoleStore.engineInfo;
  if (st?.running) {
    const title = consoleStore.activeRunningTask?.title || (st.activeDaemon ? "后台助手" : "运行中");
    return {
      cls: "run",
      text: st.activeDaemon ? `常驻中 · ${title}` : `执行中 · ${title}`,
      sub: st.stopRequested ? "停止中" : "",
    };
  }
  if (st?.engineHubConnected) {
    return { cls: "", text: "引擎在线", sub: eng?.owned ? "内置" : "外部" };
  }
  if (eng?.state === "editor" || eng?.editorRunning) {
    return { cls: "warn", text: "Yotta 编辑器运行中", sub: "" };
  }
  if (eng?.state === "connecting") {
    return { cls: "warn", text: "引擎启动中", sub: "" };
  }
  return { cls: "err", text: "引擎离线", sub: "" };
});

function pickTheme(mode: ThemeMode) {
  app.setTheme(mode);
  themeMenuOpen.value = false;
}

function onDocClick(e: MouseEvent) {
  if (themeMenuOpen.value && menuHostRef.value && !menuHostRef.value.contains(e.target as Node)) {
    themeMenuOpen.value = false;
  }
}

onMounted(() => window.addEventListener("mousedown", onDocClick));
onBeforeUnmount(() => window.removeEventListener("mousedown", onDocClick));
</script>

<template>
  <header class="topbar">
    <!-- Context area -->
    <div v-if="app.activePage === 'workbench' || app.activePage === 'flow'" class="tb-ctx">
      <button
        type="button"
        class="tb-title"
        :title="consoleStore.activeGame ? '点击编辑游戏空间' : '添加游戏空间'"
        @click="app.openGameModal(consoleStore.activeGame?.id || null)"
      >
        <span>{{ consoleStore.activeGame?.name || "未选择游戏空间" }}</span>
        <AppIcon name="chev-d" size="sm" />
      </button>

      <span v-if="consoleStore.activeGame?.subtitle" class="tb-sub">
        {{ consoleStore.activeGame.subtitle }}
      </span>

      <span class="tag"><span class="g">Y</span>Yotta</span>
      <span class="tag cap-bg cap-tag">纯后台</span>

      <nav class="tb-tabs" aria-label="工作区视图">
        <button
          type="button"
          class="tb-tab"
          :class="{ on: app.activePage === 'workbench' }"
          @click="app.activePage = 'workbench'"
        >
          <span>任务队列</span>
        </button>
        <button
          type="button"
          class="tb-tab"
          :class="{ on: app.activePage === 'flow' }"
          @click="app.activePage = 'flow'"
        >
          <span>轻流程</span>
          <span class="beta">BETA</span>
        </button>
      </nav>
    </div>

    <div v-else-if="app.activePage === 'market'" class="tb-ctx">
      <AppIcon name="store" />
      <span class="tb-title" style="cursor: default">扩展市场</span>
      <span class="tb-sub">官方签名校验 · 一键部署插件与工作流</span>
    </div>

    <div v-else class="tb-ctx">
      <AppIcon name="bell" />
      <span class="tb-title" style="cursor: default">通知中心</span>
      <span class="tb-sub">执行事件流与多渠道推送配置</span>
    </div>

    <!-- Right tools -->
    <div ref="menuHostRef" class="tb-right">
      <button
        v-if="consoleStore.snapshot?.status.running"
        type="button"
        class="btn sm danger"
        title="停止当前运行中的任务或队列"
        @click="consoleStore.stopRun()"
      >
        <AppIcon name="stop" size="xs" fill />
        <span>停止</span>
      </button>

      <button
        type="button"
        class="cmdk"
        title="打开命令面板 (Ctrl+K)"
        @click="app.openModal('palette')"
      >
        <AppIcon name="search" size="sm" />
        <span>搜索任务或命令…</span>
        <span class="kbd">Ctrl K</span>
      </button>

      <button
        type="button"
        class="engine-pill"
        :class="enginePill.cls"
        title="查看或配置本地 Yotta 引擎连接"
        @click="app.openSettings('engine')"
      >
        <span class="dot" />
        <span>{{ enginePill.text }}</span>
        <small v-if="enginePill.sub">{{ enginePill.sub }}</small>
      </button>

      <button
        type="button"
        class="ibtn"
        :class="{ on: themeMenuOpen }"
        title="切换外观主题"
        @click="themeMenuOpen = !themeMenuOpen"
      >
        <AppIcon :name="app.resolvedTheme === 'dark' ? 'moon' : 'sun'" size="sm" />
      </button>

      <div v-if="themeMenuOpen" class="theme-menu">
        <button
          type="button"
          class="menu-item"
          :class="{ on: app.themeMode === 'dark' }"
          @click="pickTheme('dark')"
        >
          <AppIcon name="moon" size="sm" />
          <span>星夜暮紫（深色）</span>
          <AppIcon v-if="app.themeMode === 'dark'" name="check" size="xs" class="ck" />
        </button>
        <button
          type="button"
          class="menu-item"
          :class="{ on: app.themeMode === 'light' }"
          @click="pickTheme('light')"
        >
          <AppIcon name="sun" size="sm" />
          <span>瓷白清青（浅色）</span>
          <AppIcon v-if="app.themeMode === 'light'" name="check" size="xs" class="ck" />
        </button>
        <button
          type="button"
          class="menu-item"
          :class="{ on: app.themeMode === 'system' }"
          @click="pickTheme('system')"
        >
          <AppIcon name="laptop" size="sm" />
          <span>跟随系统</span>
          <AppIcon v-if="app.themeMode === 'system'" name="check" size="xs" class="ck" />
        </button>
        <div class="menu-sep" />
        <button
          type="button"
          class="menu-item"
          @click="app.setDensity(app.density === 'compact' ? 'standard' : 'compact'); themeMenuOpen = false"
        >
          <AppIcon name="sliders" size="sm" />
          <span>{{ app.density === "compact" ? "切换标准密度" : "切换紧凑密度" }}</span>
        </button>
      </div>
    </div>
  </header>
</template>
