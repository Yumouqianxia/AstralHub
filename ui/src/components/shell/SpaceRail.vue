<script setup lang="ts">
import { ref } from "vue";
import { useAppStore } from "../../stores/useAppStore";
import { useConsoleStore } from "../../stores/useConsoleStore";
import { useMarketStore } from "../../stores/useMarketStore";
import { useInboxStore } from "../../stores/useInboxStore";
import { useUpdaterStore } from "../../stores/useUpdaterStore";
import AppIcon from "../ui/AppIcon.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const marketStore = useMarketStore();
const inboxStore = useInboxStore();
const updaterStore = useUpdaterStore();

const ctxMenu = ref<{ x: number; y: number; gameId: string } | null>(null);

function tileTone(id: string): string {
  const lower = id.toLowerCase();
  if (lower.includes("wuwa")) return "t-wuwa";
  if (lower.includes("m9a") || lower.includes("1999")) return "t-m9a";
  if (lower.includes("zzz")) return "t-zzz";
  return "t-yh";
}

function selectSpace(gameId: string) {
  consoleStore.selectGame(gameId);
  if (app.activePage !== "workbench" && app.activePage !== "flow") {
    app.activePage = "workbench";
  }
}

function openSpaceCtx(e: MouseEvent, gameId: string) {
  e.preventDefault();
  ctxMenu.value = { x: e.clientX, y: e.clientY, gameId };
}

function closeCtx() {
  ctxMenu.value = null;
}

function openMarket() {
  if (app.activePage === "market") {
    app.activePage = "workbench";
  } else {
    app.activePage = "market";
    void marketStore.loadAccount();
    void marketStore.loadCatalog(false, !!marketStore.catalog);
  }
}

function openInbox() {
  if (app.activePage === "inbox") {
    app.activePage = "workbench";
  } else {
    app.activePage = "inbox";
    if (!inboxStore.configLoaded) {
      void inboxStore.loadConfig(false);
    }
  }
}

function onEditCtxGame() {
  if (!ctxMenu.value) return;
  const id = ctxMenu.value.gameId;
  closeCtx();
  app.openGameModal(id);
}

function onTargetCtxGame() {
  if (!ctxMenu.value) return;
  const id = ctxMenu.value.gameId;
  closeCtx();
  consoleStore.selectGame(id);
  app.openModal("target");
}
</script>

<template>
  <aside class="rail" @click="closeCtx">
    <button
      type="button"
      class="rail-brand"
      data-tip="星枢 · AstralHub"
      @click="app.activePage = 'workbench'"
    >
      <svg viewBox="0 0 64 64" fill="none">
        <rect x="2" y="2" width="60" height="60" rx="16" fill="var(--bg-raised)" stroke="var(--border)" stroke-width="1.5" />
        <ellipse cx="32" cy="32" rx="22" ry="9" stroke="var(--accent-text)" stroke-width="2" opacity=".6" transform="rotate(-24 32 32)" />
        <path d="M32 12 35 29 52 32 35 35 32 52 29 35 12 32 29 29Z" fill="var(--accent)" />
        <circle cx="32" cy="32" r="4.2" fill="var(--brand-gold)" />
      </svg>
    </button>

    <div class="rail-sp">
      <div
        v-for="g in consoleStore.games"
        :key="g.id"
        class="space"
        :class="{ on: (app.activePage === 'workbench' || app.activePage === 'flow') && consoleStore.activeGame?.id === g.id }"
      >
        <button
          type="button"
          class="tile"
          :class="g.iconImage ? '' : tileTone(g.id)"
          :data-tip="`${g.name}${g.subtitle ? ' · ' + g.subtitle : ''}\n右键编辑空间`"
          @click="selectSpace(g.id)"
          @contextmenu="openSpaceCtx($event, g.id)"
        >
          <img v-if="g.iconImage" :src="g.iconImage" :alt="g.name" />
          <span v-else>{{ g.iconText || g.name.slice(0, 1) }}</span>
          <span
            v-if="consoleStore.snapshot?.status.running && consoleStore.snapshot.status.activeGameId === g.id"
            class="run"
          />
        </button>
      </div>

      <div class="space">
        <button
          type="button"
          class="tile add"
          data-tip="添加游戏空间（也可直接拖入 .zip 整合包）"
          @click="app.openGameModal(null)"
        >
          <AppIcon name="plus" />
        </button>
      </div>
    </div>

    <div class="rail-sep" />

    <div class="rail-nav">
      <button
        type="button"
        class="nav-btn"
        :class="{ on: app.activePage === 'market' }"
        data-tip="扩展市场"
        @click="openMarket"
      >
        <AppIcon name="store" size="lg" />
        <span v-if="marketStore.hasUpdateDot" class="ndot" />
      </button>

      <button
        type="button"
        class="nav-btn"
        :class="{ on: app.activePage === 'inbox' }"
        data-tip="通知中心"
        @click="openInbox"
      >
        <AppIcon name="bell" size="lg" />
        <span v-if="inboxStore.unreadCount > 0" class="nbadge">
          {{ inboxStore.unreadCount > 99 ? "99+" : inboxStore.unreadCount }}
        </span>
      </button>

      <button
        type="button"
        class="nav-btn"
        :class="{ on: app.activeModal === 'settings' }"
        data-tip="系统设置"
        @click="app.openSettings('appearance')"
      >
        <AppIcon name="gear" size="lg" />
      </button>
    </div>

    <button
      type="button"
      class="rail-ver"
      data-tip="版本与软件更新"
      @click="app.openSettings('update')"
    >
      {{ app.appVersion }}
      <span v-if="updaterStore.hasUpdateBadge" class="ndot" />
    </button>

    <div
      v-if="ctxMenu"
      class="pop"
      :style="{ left: ctxMenu.x + 'px', top: ctxMenu.y + 'px' }"
      @click.stop
    >
      <button type="button" class="menu-item" @click="onEditCtxGame">
        <AppIcon name="edit" size="sm" />
        <span>编辑游戏空间</span>
      </button>
      <button type="button" class="menu-item" @click="onTargetCtxGame">
        <AppIcon name="monitor" size="sm" />
        <span>绑定目标窗口</span>
      </button>
    </div>
  </aside>
</template>
