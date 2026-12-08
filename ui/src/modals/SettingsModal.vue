<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useAppStore } from "../stores/useAppStore";
import { useConsoleStore } from "../stores/useConsoleStore";
import { useUpdaterStore } from "../stores/useUpdaterStore";
import AppIcon from "../components/ui/AppIcon.vue";
import AppSwitch from "../components/ui/AppSwitch.vue";
import ReleaseNotes from "../components/ui/ReleaseNotes.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const updaterStore = useUpdaterStore();

// Engine form fields
const cliPath = ref("");
const dataRoot = ref("");
const dispatchId = ref("");

// Updater form fields
const updChannel = ref("cnb");
const updAutoCheck = ref(true);
const updPre = ref(false);

function syncEngineInputs() {
  const s = consoleStore.engineInfo?.settings;
  if (!s) return;
  cliPath.value = s.cliPath || "";
  dataRoot.value = s.dataRoot || "";
  dispatchId.value = s.dispatchId || "";
}

function syncUpdaterInputs() {
  const cfg = updaterStore.status?.config;
  if (!cfg) return;
  updChannel.value = cfg.channel || "github";
  updAutoCheck.value = cfg.autoCheck !== false;
  updPre.value = !!cfg.includePrerelease;
}

onMounted(async () => {
  await Promise.all([
    consoleStore.refreshEngineStatus().then(syncEngineInputs),
    updaterStore.loadStatus(false).then(syncUpdaterInputs),
  ]);
});

watch(() => updaterStore.status?.config, syncUpdaterInputs);

const engineDetailText = computed(() => {
  const st = consoleStore.engineInfo;
  if (!st) return "正在读取引擎状态…";
  const cliNote = st.resolvedCli ? `（${st.resolvedCli}）` : "";
  if (st.message) return st.message;
  if (st.state === "online") return st.owned ? `已连接内置/托管的 Yotta 引擎${cliNote}` : "已连接已有的 Yotta 引擎";
  if (st.state === "editor") return "Yotta 编辑器运行中；关闭编辑器窗口后星枢将自动恢复引擎连接";
  if (st.state === "connecting") return "正在连接 Yotta 引擎…";
  return "Yotta 引擎离线";
});

const updaterBadge = computed(() => {
  const map: Record<string, { text: string; cls: string }> = {
    idle: { text: "待检查", cls: "st-stopped" },
    checking: { text: "检查中", cls: "st-queued" },
    up_to_date: { text: "已是最新", cls: "st-done" },
    available: { text: "有新版本", cls: "st-paused" },
    downloading: { text: "下载中", cls: "st-running" },
    verifying: { text: "准备中", cls: "st-queued" },
    ready: { text: "可安装", cls: "st-done" },
    installing: { text: "安装中", cls: "st-running" },
    error: { text: "检查异常", cls: "st-error" },
  };
  return map[updaterStore.status?.state || "idle"] || map.idle!;
});

const showUpdProg = computed(() => {
  const s = updaterStore.status?.state;
  return s === "downloading" || s === "verifying" || s === "ready";
});

function fmtMB(bytes?: number): string {
  if (!bytes || bytes <= 0) return "0 MB";
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

async function onSaveEngine() {
  await consoleStore.saveEngineSettings({
    cliPath: cliPath.value,
    dataRoot: dataRoot.value,
    dispatchId: dispatchId.value,
  });
}

async function onSaveUpdater() {
  await updaterStore.saveConfig({
    channel: updChannel.value,
    autoCheck: updAutoCheck.value,
    includePrerelease: updPre.value,
  });
}
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="dlg split-dlg" style="--w: 760px; height: 560px" role="dialog" aria-label="系统设置">
    <div class="dlg-h">
      <AppIcon name="gear" />
      <div>
        <h3>系统设置</h3>
        <p>外观主题、本地 Yotta 引擎环境与软件更新</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <nav class="set-nav">
        <button
          type="button"
          class="nav-item"
          :class="{ on: app.settingsTab === 'appearance' }"
          @click="app.settingsTab = 'appearance'"
        >
          <AppIcon name="sun" size="sm" />
          <span>外观与密度</span>
        </button>
        <button
          type="button"
          class="nav-item"
          :class="{ on: app.settingsTab === 'engine' }"
          @click="app.settingsTab = 'engine'"
        >
          <AppIcon name="cpu" size="sm" />
          <span>引擎环境</span>
        </button>
        <button
          type="button"
          class="nav-item"
          :class="{ on: app.settingsTab === 'update' }"
          @click="app.settingsTab = 'update'"
        >
          <AppIcon name="download" size="sm" />
          <span>软件更新</span>
          <span v-if="updaterStore.hasUpdateBadge" class="dot warn" style="margin-left: auto" />
        </button>
      </nav>

      <!-- Tab 1: Appearance -->
      <div v-if="app.settingsTab === 'appearance'" class="set-body">
        <h4>外观与界面密度</h4>

        <div class="set-sec">
          <span class="overline">主题色系</span>
          <div class="theme-cards">
            <button
              type="button"
              class="theme-card"
              :class="{ on: app.themeMode === 'dark' }"
              @click="app.setTheme('dark')"
            >
              <div class="sw-prev">
                <div style="background: #0E0D11" />
                <div style="background: #131217" />
                <div style="background: #17161C; padding: 8px">
                  <div style="height: 8px; width: 60%; border-radius: 3px; background: #8C5DBE" />
                </div>
              </div>
              <b><AppIcon name="moon" size="xs" />星夜暮紫（深色）</b>
            </button>

            <button
              type="button"
              class="theme-card"
              :class="{ on: app.themeMode === 'light' }"
              @click="app.setTheme('light')"
            >
              <div class="sw-prev">
                <div style="background: #E6E6E1" />
                <div style="background: #EEEEEA" />
                <div style="background: #F7F7F4; padding: 8px">
                  <div style="height: 8px; width: 60%; border-radius: 3px; background: #7A6A58" />
                </div>
              </div>
              <b><AppIcon name="sun" size="xs" />瓷白暖褐（浅色）</b>
            </button>

            <button
              type="button"
              class="theme-card"
              :class="{ on: app.themeMode === 'system' }"
              @click="app.setTheme('system')"
            >
              <div class="sw-prev">
                <div style="background: #0E0D11" />
                <div style="background: #17161C" />
                <div style="background: #F7F7F4; padding: 8px">
                  <div style="height: 8px; width: 60%; border-radius: 3px; background: #7A6A58" />
                </div>
              </div>
              <b><AppIcon name="laptop" size="xs" />跟随系统</b>
            </button>
          </div>
        </div>

        <div class="grp-b">
          <div class="frow">
            <div>
              <div class="fl">紧凑布局密度</div>
              <div class="fh">缩小队列行高与表单间距，在窄窗下展示更多条目</div>
            </div>
            <div class="fc">
              <AppSwitch
                :model-value="app.density === 'compact'"
                @update:model-value="(v) => app.setDensity(v ? 'compact' : 'standard')"
              />
            </div>
          </div>
          <div class="frow">
            <div>
              <div class="fl">浅色主题下日志区强制深色终端</div>
              <div class="fh">保持运行日志的高对比度终端观感</div>
            </div>
            <div class="fc">
              <AppSwitch :model-value="app.logForceDark" @update:model-value="app.toggleLogForceDark()" />
            </div>
          </div>
        </div>
      </div>

      <!-- Tab 2: Engine -->
      <div v-else-if="app.settingsTab === 'engine'" class="set-body">
        <h4>本地 Yotta 引擎环境</h4>

        <div class="st-grid">
          <div class="st-card">
            <small>星枢控台</small>
            <b :class="consoleStore.consoleOffline ? 'off' : 'ok'">
              {{ consoleStore.consoleOffline ? "离线" : "在线" }}
            </b>
          </div>
          <div class="st-card">
            <small>Yotta 引擎</small>
            <b
              :class="
                consoleStore.snapshot?.status.engineHubConnected
                  ? 'ok'
                  : consoleStore.engineInfo?.state === 'editor' || consoleStore.engineInfo?.state === 'connecting'
                    ? 'warn'
                    : 'off'
              "
            >
              {{
                consoleStore.snapshot?.status.engineHubConnected
                  ? "在线"
                  : consoleStore.engineInfo?.state === "editor"
                    ? "编辑器模式"
                    : consoleStore.engineInfo?.state === "connecting"
                      ? "启动中"
                      : "未连接"
              }}
            </b>
          </div>
          <div class="st-card">
            <small>桥接调度</small>
            <b
              :class="
                consoleStore.snapshot?.status.dispatchConnected
                  ? 'ok'
                  : consoleStore.snapshot?.status.companionReady
                    ? 'warn'
                    : 'off'
              "
            >
              {{
                consoleStore.snapshot?.status.dispatchConnected
                  ? "在线"
                  : consoleStore.snapshot?.status.companionReady
                    ? "待机"
                    : "未连接"
              }}
            </b>
          </div>
        </div>

        <div class="banner info">
          <AppIcon name="info" size="sm" />
          <span>{{ engineDetailText }}</span>
        </div>

        <div class="row">
          <button
            type="button"
            class="btn sm soft"
            :disabled="!consoleStore.engineInfo?.editorAvailable || consoleStore.engineInfo?.editorRunning"
            @click="consoleStore.openYottaEditor()"
          >
            <AppIcon name="ext" size="xs" />
            <span>{{ consoleStore.engineInfo?.editorRunning ? "Yotta 编辑器运行中" : "打开 Yotta 编辑器" }}</span>
          </button>
          <button type="button" class="btn sm secondary" @click="consoleStore.retryEngine()">
            <AppIcon name="refresh" size="xs" />
            <span>重试连接</span>
          </button>
        </div>

        <form class="grp-b" @submit.prevent="onSaveEngine">
          <div class="frow">
            <div>
              <div class="fl">Yotta.CLI.exe 路径</div>
              <div class="fh">留空自动使用内置或 PATH 中的 CLI</div>
            </div>
            <div class="fc">
              <input v-model="cliPath" class="input sm mono" placeholder="留空自动检测" />
            </div>
          </div>
          <div class="frow">
            <div>
              <div class="fl">Yotta 数据目录 (DataRoot)</div>
              <div class="fh">留空使用默认目录</div>
            </div>
            <div class="fc">
              <input v-model="dataRoot" class="input sm mono" placeholder="留空使用默认" />
            </div>
          </div>
          <div class="frow">
            <div>
              <div class="fl">调度工作流 ID</div>
              <div class="fh">可选，一般保持默认即可</div>
            </div>
            <div class="fc">
              <input v-model="dispatchId" class="input sm mono" placeholder="可选" />
            </div>
          </div>
          <div style="padding: 10px 14px; display: flex; justify-content: flex-end">
            <button type="submit" class="btn sm primary">保存引擎设置</button>
          </div>
        </form>
      </div>

      <!-- Tab 3: Software Updater -->
      <div v-else class="set-body">
        <h4>软件更新</h4>

        <div class="upd-hero">
          <div class="row">
            <b style="font-size: 14px">
              <template v-if="updaterStore.status?.release && updaterStore.status.hasUpdate">
                {{ app.appVersion }} → {{ updaterStore.status.release.tagName }}
              </template>
              <template v-else>当前版本 {{ app.appVersion }}</template>
            </b>
            <span class="badge" :class="updaterBadge.cls">{{ updaterBadge.text }}</span>
            <div class="grow" />
            <button
              type="button"
              class="btn sm secondary"
              :disabled="
                updaterStore.checking ||
                updaterStore.status?.state === 'checking' ||
                updaterStore.status?.state === 'downloading' ||
                updaterStore.status?.state === 'verifying'
              "
              @click="updaterStore.checkForUpdates()"
            >
              检查更新
            </button>
            <button
              v-if="updaterStore.status?.hasUpdate && updaterStore.status.state === 'available'"
              type="button"
              class="btn sm primary"
              @click="updaterStore.downloadUpdate()"
            >
              下载安装包
            </button>
            <button
              v-if="updaterStore.status?.state === 'ready'"
              type="button"
              class="btn sm primary"
              @click="updaterStore.installUpdate()"
            >
              立即安装并重启
            </button>
          </div>

          <div class="sec" style="font-size: 12px">
            {{ updaterStore.status?.message || "点击「检查更新」获取最新版本" }}
          </div>

          <div
            v-if="updaterStore.status?.downloadedPath"
            class="mono muted"
            style="font-size: 11px; user-select: text; word-break: break-all"
          >
            安装包位置：{{ updaterStore.status.downloadedPath }}
          </div>

          <div v-if="showUpdProg" style="display: flex; flex-direction: column; gap: 4px">
            <div class="row" style="font-size: 11px; color: var(--text-tertiary)">
              <span>{{ updaterStore.status?.state === "verifying" ? "准备安装中…" : `${updaterStore.status?.percent ?? 0}%` }}</span>
              <span class="mono" style="margin-left: auto">
                {{ fmtMB(updaterStore.status?.downloadedBytes) }} / {{ fmtMB(updaterStore.status?.totalBytes) }}
              </span>
            </div>
            <div class="pbar">
              <i :style="{ width: Math.max(0, Math.min(100, updaterStore.status?.percent || 0)) + '%' }" />
            </div>
          </div>

          <ReleaseNotes
            v-if="updaterStore.status?.release?.notes"
            :markdown="updaterStore.status.release.notes"
          />
        </div>

        <div class="grp-b">
          <div class="frow">
            <div>
              <div class="fl">更新下载渠道</div>
              <div class="fh">
                {{
                  (updaterStore.status?.channels || []).find((c) => c.id === updChannel)?.description ||
                  "软件更新下载渠道"
                }}
              </div>
            </div>
            <div class="fc">
              <div class="sel sm">
                <select v-model="updChannel" @change="onSaveUpdater">
                  <option
                    v-for="ch in updaterStore.status?.channels || [{ id: 'github', label: 'GitHub 官方源', available: true }]"
                    :key="ch.id"
                    :value="ch.id"
                    :disabled="!ch.available"
                  >
                    {{ ch.label }}
                  </option>
                </select>
                <AppIcon name="chev-d" size="xs" />
              </div>
            </div>
          </div>

          <div class="frow">
            <div>
              <div class="fl">启动时自动检查更新</div>
              <div class="fh">后台静默检查新版本并在侧栏版本号显示提示</div>
            </div>
            <div class="fc">
              <AppSwitch
                :model-value="updAutoCheck"
                @update:model-value="(v) => { updAutoCheck = v; void onSaveUpdater(); }"
              />
            </div>
          </div>

          <div class="frow">
            <div>
              <div class="fl">包含预发布版本 (Prerelease)</div>
              <div class="fh">抢先体验测试版构建</div>
            </div>
            <div class="fc">
              <AppSwitch
                :model-value="updPre"
                @update:model-value="(v) => { updPre = v; void onSaveUpdater(); }"
              />
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
