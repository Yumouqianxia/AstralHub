<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { transport, type MarketEntryView } from "../../api";
import { useAppStore } from "../../stores/useAppStore";
import { isMarketJobRunning, useMarketStore } from "../../stores/useMarketStore";
import AppIcon from "../ui/AppIcon.vue";

const app = useAppStore();
const marketStore = useMarketStore();

const avatarFailed = ref(false);
watch(() => marketStore.account?.login, () => {
  avatarFailed.value = false;
});

onMounted(() => {
  void marketStore.loadAccount();
  if (!marketStore.catalog) {
    void marketStore.loadCatalog(false, false);
  }
});

const sourceErrors = computed(() => (marketStore.catalog?.sources || []).filter((s) => !!s.error));
const engineOffline = computed(() => marketStore.catalog !== null && !marketStore.catalog.engineOnline);
const jobRunning = computed(() => isMarketJobRunning(marketStore.activeJob));

function fmtSize(bytes?: number): string {
  const n = Number(bytes || 0);
  if (n <= 0) return "—";
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  if (n >= 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${n} B`;
}

function kindMeta(kind: string): { label: string; icon: string; cls: string } {
  switch (kind) {
    case "bundle":
      return { label: "一键包", icon: "layers", cls: "bundle" };
    case "plugin":
      return { label: "插件", icon: "cpu", cls: "component" };
    case "workflow":
      return { label: "工作流", icon: "script", cls: "script" };
    default:
      return { label: kind || "扩展", icon: "sparkle", cls: "" };
  }
}

function entrySizeText(e: MarketEntryView): string {
  if (e.artifact) return fmtSize(e.artifact.size);
  if (e.includes?.length) return `含 ${e.includes.length} 项`;
  return "—";
}

function updateBadgeText(e: MarketEntryView): string {
  if (e.installedVersion && e.installedVersion !== "本地已导入" && e.installedVersion !== "部分已装") {
    return `v${e.installedVersion} → v${e.version}`;
  }
  return "可更新";
}

function openSources() {
  void marketStore.loadSources().then(() => app.openModal("market-sources"));
}

function openAccount() {
  void marketStore.loadAccount().then(() => app.openModal("market-account"));
}
</script>

<template>
  <div class="page mkt">
    <!-- Top progress bar when job running -->
    <div
      v-if="jobRunning"
      class="topline"
      :style="{ width: Math.max(4, Math.min(100, marketStore.activeJob?.percent || 0)) + '%' }"
    />

    <!-- Left Game Category Sidebar (hidden <= 1000px via @container app) -->
    <aside class="mkt-nav">
      <div class="overline">游戏分类</div>
      <button
        type="button"
        class="nav-item"
        :class="{ on: marketStore.filterGame === 'all' }"
        @click="marketStore.filterGame = 'all'"
      >
        <AppIcon name="globe" size="sm" />
        <span class="ellipsis">全部游戏</span>
        <span class="n">{{ marketStore.catalog?.entries.length ?? 0 }}</span>
      </button>

      <button
        v-for="cat in marketStore.gameCategories"
        :key="cat.key"
        type="button"
        class="nav-item"
        :class="{ on: marketStore.filterGame === cat.key }"
        @click="marketStore.filterGame = cat.key"
      >
        <span class="tile">{{ cat.name.slice(0, 1) }}</span>
        <span class="ellipsis">{{ cat.name }}</span>
        <span class="n">{{ cat.count }}</span>
      </button>
    </aside>

    <!-- Main Market Area -->
    <div class="mkt-main">
      <!-- Toolbar -->
      <div class="mkt-tools">
        <!-- Narrow window game chips -->
        <div class="mkt-gamechips">
          <button
            type="button"
            class="chip"
            :class="{ on: marketStore.filterGame === 'all' }"
            @click="marketStore.filterGame = 'all'"
          >
            全部游戏
          </button>
          <button
            v-for="cat in marketStore.gameCategories"
            :key="cat.key"
            type="button"
            class="chip"
            :class="{ on: marketStore.filterGame === cat.key }"
            @click="marketStore.filterGame = cat.key"
          >
            {{ cat.name }}
            <span class="cnt">{{ cat.count }}</span>
          </button>
        </div>

        <div class="seg">
          <button
            type="button"
            :class="{ on: marketStore.filterKind === 'all' }"
            @click="marketStore.filterKind = 'all'"
          >
            全部
          </button>
          <button
            type="button"
            :class="{ on: marketStore.filterKind === 'bundle' }"
            @click="marketStore.filterKind = 'bundle'"
          >
            一键包
          </button>
          <button
            type="button"
            :class="{ on: marketStore.filterKind === 'plugin' }"
            @click="marketStore.filterKind = 'plugin'"
          >
            插件
          </button>
          <button
            type="button"
            :class="{ on: marketStore.filterKind === 'workflow' }"
            @click="marketStore.filterKind = 'workflow'"
          >
            工作流
          </button>
        </div>

        <div class="mkt-search">
          <AppIcon name="search" size="sm" />
          <input
            v-model="marketStore.search"
            type="text"
            placeholder="搜索扩展名称、作者或标签…"
          />
        </div>

        <div class="grow" />

        <button type="button" class="src-btn" title="切换下载线路与订阅源" @click="openSources">
          <AppIcon name="globe" size="sm" />
          <span>{{ marketStore.officialMirror === "github" ? "GitHub 源" : "CNB 国内源" }}</span>
        </button>

        <button type="button" class="acct" title="管理 GitHub 发布账号" @click="openAccount">
          <span class="avatar">
            <img
              v-if="marketStore.account?.loggedIn && marketStore.account.avatarUrl && !avatarFailed"
              :src="transport.getMarketAvatarUrl(marketStore.account.login || '')"
              alt=""
              @error="avatarFailed = true"
            />
            <span v-else>{{ (marketStore.account?.login || "U").slice(0, 1).toUpperCase() }}</span>
          </span>
          <span>{{ marketStore.account?.loggedIn ? `@${marketStore.account.login}` : "登录账号" }}</span>
        </button>

        <button type="button" class="btn sm soft" @click="marketStore.openPublishModal()">
          <AppIcon name="upload" size="xs" />
          <span>发布扩展</span>
        </button>

        <button
          type="button"
          class="ibtn"
          title="强制刷新扩展市场目录"
          :disabled="marketStore.loading"
          @click="marketStore.loadCatalog(true, false)"
        >
          <AppIcon name="refresh" size="sm" :class="{ spin: marketStore.loading }" />
        </button>
      </div>

      <!-- Non-invasive Job Progress Banner -->
      <div
        v-if="marketStore.visibleJobBanner"
        class="job"
        :class="{
          done: marketStore.visibleJobBanner.state === 'done',
          error: marketStore.visibleJobBanner.state === 'error',
        }"
      >
        <div class="job-top">
          <div class="jt">
            <span
              class="dot"
              :class="
                marketStore.visibleJobBanner.state === 'done'
                  ? 'ok'
                  : marketStore.visibleJobBanner.state === 'error'
                    ? 'err'
                    : 'run'
              "
            />
            <b>{{ marketStore.visibleJobBanner.entryName || marketStore.visibleJobBanner.entryId }}</b>
            <span>{{ marketStore.visibleJobBanner.message }}</span>
          </div>

          <span class="mono">
            <template v-if="isMarketJobRunning(marketStore.visibleJobBanner) && marketStore.visibleJobBanner.totalDownloadBytes > 0">
              {{ fmtSize(marketStore.visibleJobBanner.downloadedBytes) }} /
              {{ fmtSize(marketStore.visibleJobBanner.totalDownloadBytes) }} ·
              {{ marketStore.visibleJobBanner.percent }}%
            </template>
            <template v-else-if="marketStore.visibleJobBanner.state === 'done'">已完成</template>
            <template v-else-if="marketStore.visibleJobBanner.state === 'error'">失败</template>
            <template v-else>{{ marketStore.visibleJobBanner.percent }}%</template>
          </span>

          <button
            v-if="!isMarketJobRunning(marketStore.visibleJobBanner)"
            type="button"
            class="btn sm ghost"
            @click="marketStore.dismissJobBanner()"
          >
            关闭提示
          </button>
        </div>

        <div
          v-if="marketStore.visibleJobBanner.warnings?.length"
          style="font-size: 11.5px; color: var(--warning)"
        >
          <div v-for="(w, wi) in marketStore.visibleJobBanner.warnings" :key="wi">⚠ {{ w }}</div>
        </div>

        <div
          class="jbar"
          :style="{ width: Math.max(0, Math.min(100, marketStore.visibleJobBanner.percent || 0)) + '%' }"
        />
      </div>

      <!-- Warnings -->
      <div v-if="engineOffline || sourceErrors.length" style="padding: 10px 16px 0; display: flex; flex-direction: column; gap: 6px">
        <div v-if="engineOffline" class="banner warn">
          <AppIcon name="alert" size="sm" />
          <span>本地 Yotta 引擎当前未在线，请等待顶部引擎状态就绪后再安装扩展。</span>
        </div>
        <div v-for="s in sourceErrors" :key="s.id" class="banner warn">
          <AppIcon name="alert" size="sm" />
          <span>「{{ s.name }}」连接失败：{{ s.error }}</span>
        </div>
      </div>

      <!-- Grid Body -->
      <div v-if="marketStore.loading && !marketStore.catalog" class="empty">
        <p>正在加载扩展市场目录…</p>
      </div>

      <div v-else-if="marketStore.lastError && !marketStore.catalog" class="empty">
        <h3>加载失败</h3>
        <p>{{ marketStore.lastError }}</p>
        <button type="button" class="btn sm soft" @click="marketStore.loadCatalog(true, false)">重试</button>
      </div>

      <div v-else class="mkt-grid">
        <div v-if="marketStore.filteredEntries.length === 0" class="empty" style="grid-column: 1 / -1">
          <p>没有符合当前筛选条件的扩展</p>
        </div>

        <article v-for="e in marketStore.filteredEntries" :key="`${e.sourceId}:${e.id}`" class="card">
          <div class="card-h">
            <span class="kicon" :class="kindMeta(e.kind).cls">
              <AppIcon :name="kindMeta(e.kind).icon" size="sm" />
            </span>

            <h4>
              <span>{{ e.name }}</span>
              <span class="ver">v{{ e.version }}</span>
            </h4>

            <span v-if="e.status === 'installed'" class="badge st-done">已安装</span>
            <span v-else-if="e.status === 'update_available'" class="badge st-paused">
              {{ updateBadgeText(e) }}
            </span>
            <span v-else-if="e.status === 'revoked'" class="badge st-error">已下架</span>
            <span v-else />

            <div class="k2">
              <span class="tag">{{ e.gameName || e.gameKey }}</span>
              <span class="tag">{{ kindMeta(e.kind).label }}</span>
              <span class="tag" :class="e.trustedOfficial ? 'trust-off' : 'trust-3rd'">
                {{ e.trustedOfficial ? "官方" : "第三方" }}
              </span>
            </div>
          </div>

          <p>{{ e.summary }}</p>

          <div v-if="e.tags?.length" class="row" style="flex-wrap: wrap; gap: 4px">
            <span v-for="tag in e.tags" :key="tag" class="pill-tag">{{ tag }}</span>
          </div>

          <div v-if="e.requires?.length || e.includes?.length" style="font-size: 11px; color: var(--text-tertiary)">
            <div v-if="e.requires?.length">
              依赖：{{ e.requires.map((d) => `${d.id} v${d.version}`).join("、") }}
            </div>
            <div v-if="e.includes?.length">
              包含：{{ e.includes.map((d) => d.id).join("、") }}
            </div>
          </div>

          <details v-if="e.changelog" style="font-size: 11.5px; color: var(--text-tertiary)">
            <summary style="cursor: pointer; color: var(--text-secondary)">更新说明</summary>
            <div style="margin-top: 4px; white-space: pre-wrap; line-height: 17px">{{ e.changelog }}</div>
          </details>

          <div class="card-f">
            <span>{{ e.author || "—" }}</span>
            <span>·</span>
            <span class="mono">{{ entrySizeText(e) }}</span>

            <div class="act">
              <span v-if="e.status === 'installed'" class="latest">
                <AppIcon name="ok" size="xs" />
                <span>已是最新</span>
              </span>
              <span v-else-if="e.status === 'revoked'" class="latest">不可用</span>
              <button
                v-else-if="e.status === 'update_available'"
                type="button"
                class="btn sm primary"
                :disabled="jobRunning || engineOffline"
                @click="marketStore.openPlanModal(e.sourceId, e.id)"
              >
                更新
              </button>
              <button
                v-else
                type="button"
                class="btn sm primary"
                :disabled="jobRunning || engineOffline"
                @click="marketStore.openPlanModal(e.sourceId, e.id)"
              >
                安装
              </button>
            </div>
          </div>
        </article>
      </div>
    </div>
  </div>
</template>
