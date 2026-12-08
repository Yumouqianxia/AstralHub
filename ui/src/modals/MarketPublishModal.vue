<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useAppStore } from "../stores/useAppStore";
import { useMarketStore } from "../stores/useMarketStore";
import AppIcon from "../components/ui/AppIcon.vue";

const app = useAppStore();
const marketStore = useMarketStore();

const fileInputRef = ref<HTMLInputElement | null>(null);
const submitting = ref(false);

// Form fields (NEVER clobbered when catalog refreshes in background!)
const gameSel = ref("wuwa|鸣潮");
const customGameKey = ref("");
const customGameName = ref("");
const entryId = ref("");
const version = ref("1.0.0");
const name = ref("");
const summary = ref("");
const changelog = ref("");
const wfMode = ref<"queue" | "daemon">("queue");
const publishMode = ref<"direct" | "pr">("pr");
const selectedDepIds = ref<string[]>([]);

const pkg = computed(() => marketStore.inspectedPkg);
const job = computed(() => marketStore.publishJob);

// Populate form ONLY when a new uploadId is inspected
watch(
  () => pkg.value?.uploadId,
  (newUploadId) => {
    if (!newUploadId || !pkg.value) return;
    entryId.value = pkg.value.suggestedId || "";
    version.value = pkg.value.version || "1.0.0";
    name.value = pkg.value.name || "";
    summary.value = pkg.value.summary || "";
    changelog.value = "";
    wfMode.value = "queue";
    publishMode.value = marketStore.account?.isMaintainer ? "direct" : "pr";
    selectedDepIds.value = (pkg.value.detectedRequires || []).map((d) => d.id);
  },
  { immediate: true },
);

// Reactively compute plugin list with latest official catalog versions (Codex P1 #4)
const officialPlugins = computed(() => marketStore.officialPlugins);

const missingDetectedDeps = computed(() => {
  const known = new Set(officialPlugins.value.map((p) => p.id));
  return (pkg.value?.detectedRequires || []).filter((d) => !known.has(d.id));
});

function toggleDep(id: string) {
  if (selectedDepIds.value.includes(id)) {
    selectedDepIds.value = selectedDepIds.value.filter((x) => x !== id);
  } else {
    selectedDepIds.value = [...selectedDepIds.value, id];
  }
}

function fmtSize(bytes?: number): string {
  const n = Number(bytes || 0);
  if (n <= 0) return "—";
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  if (n >= 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${n} B`;
}

function safeGitHubUrl(raw?: string): string {
  try {
    const u = new URL(String(raw || "").trim());
    if (u.protocol === "https:" && (u.hostname === "github.com" || u.hostname.endsWith(".github.com"))) {
      return u.href;
    }
  } catch {}
  return "";
}

async function onFilePicked(e: Event) {
  const inp = e.target as HTMLInputElement;
  const file = inp.files?.[0];
  inp.value = "";
  if (!file) return;
  await marketStore.inspectPublishFile(file);
}

async function onSubmit() {
  if (!pkg.value || submitting.value) return;
  let gameKey = "wuwa";
  let gameName = "鸣潮";
  if (gameSel.value === "custom") {
    gameKey = customGameKey.value.trim();
    gameName = customGameName.value.trim();
  } else {
    const [k, n] = gameSel.value.split("|");
    gameKey = k || "wuwa";
    gameName = n || "鸣潮";
  }

  // Always resolve dependency versions from latest official catalog!
  const pluginVerMap = new Map(officialPlugins.value.map((p) => [p.id, p.version]));
  const detectedVerMap = new Map((pkg.value.detectedRequires || []).map((d) => [d.id, d.version]));
  const requires = selectedDepIds.value.map((id) => ({
    id,
    version: pluginVerMap.get(id) || detectedVerMap.get(id) || "",
  }));

  submitting.value = true;
  try {
    await marketStore.submitPublish({
      uploadId: pkg.value.uploadId,
      id: entryId.value.trim(),
      gameKey,
      gameName,
      name: name.value.trim(),
      summary: summary.value.trim(),
      version: version.value.trim(),
      changelog: changelog.value.trim(),
      mode: pkg.value.kind === "workflow" ? wfMode.value : "",
      requires,
      publishMode: marketStore.account?.isMaintainer ? publishMode.value : "pr",
    });
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="dlg" style="--w: 600px" role="dialog" aria-label="一键发布扩展">
    <div class="dlg-h">
      <AppIcon name="upload" />
      <div>
        <h3>发布扩展到官方市场</h3>
        <p>上传 .yotta-workflow 或 .ynp，自动校验 SHA-256 并对齐最新依赖插件版本</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <!-- Active Publish Job View -->
      <template v-if="job">
        <div
          class="job"
          style="margin: 0"
          :class="{ done: job.state === 'done', error: job.state === 'error' }"
        >
          <div class="job-top">
            <div class="jt">
              <span class="dot" :class="job.state === 'done' ? 'ok' : job.state === 'error' ? 'err' : 'run'" />
              <b>{{ job.entryName }} v{{ job.version }}</b>
            </div>
            <span class="mono">{{ job.percent }}%</span>
          </div>
          <div class="sec" style="font-size: 12px">{{ job.message }}</div>
          <div class="row" style="flex-wrap: wrap; padding-top: 4px">
            <a
              v-if="safeGitHubUrl(job.prUrl)"
              class="btn sm primary"
              style="text-decoration: none"
              :href="safeGitHubUrl(job.prUrl)"
              target="_blank"
              rel="noopener noreferrer"
            >
              查看审核 PR →
            </a>
            <a
              v-if="safeGitHubUrl(job.releaseUrl)"
              class="btn sm secondary"
              style="text-decoration: none"
              :href="safeGitHubUrl(job.releaseUrl)"
              target="_blank"
              rel="noopener noreferrer"
            >
              查看 Release
            </a>
            <a
              v-if="safeGitHubUrl(job.commitUrl)"
              class="btn sm secondary"
              style="text-decoration: none"
              :href="safeGitHubUrl(job.commitUrl)"
              target="_blank"
              rel="noopener noreferrer"
            >
              查看提交
            </a>
          </div>
          <div class="jbar" :style="{ width: Math.max(0, Math.min(100, job.percent || 0)) + '%' }" />
        </div>
      </template>

      <!-- Package Pick & Metadata Form -->
      <template v-else>
        <input
          ref="fileInputRef"
          type="file"
          accept=".yotta-workflow,.ynp"
          style="display: none"
          @change="onFilePicked"
        />

        <div class="drop" :class="{ ready: !!pkg }" @click="fileInputRef?.click()">
          <template v-if="pkg">
            <div class="row" style="justify-content: space-between">
              <div class="row">
                <span class="tag">{{ pkg.kind === "plugin" ? "插件" : "工作流" }}</span>
                <strong style="font-size: 13px; color: var(--text-primary)">{{ pkg.fileName }}</strong>
              </div>
              <span style="font-size: 12px; color: var(--accent-text)">重新选择</span>
            </div>
            <div class="mono muted" style="font-size: 11px; word-break: break-all">
              大小：{{ fmtSize(pkg.size) }} · SHA-256：{{ pkg.sha256 }}
            </div>
          </template>
          <template v-else>
            <AppIcon name="upload" size="lg" />
            <strong style="color: var(--text-primary)">点击选择 .yotta-workflow 或 .ynp 文件</strong>
            <span style="font-size: 12px">自动识别类型、版本、依赖插件并计算 SHA-256</span>
          </template>
        </div>

        <div v-if="pkg" class="f-grid">
          <div class="fld">
            <label>所属游戏</label>
            <div class="sel sm">
              <select v-model="gameSel">
                <option value="wuwa|鸣潮">鸣潮</option>
                <option value="common|通用组件">通用组件</option>
                <option value="custom">自定义游戏…</option>
              </select>
              <AppIcon name="chev-d" size="xs" />
            </div>
          </div>

          <div v-if="pkg.kind === 'workflow'" class="fld">
            <label>运行模式</label>
            <div class="sel sm">
              <select v-model="wfMode">
                <option value="queue">顺序队列任务</option>
                <option value="daemon">常驻后台助手</option>
              </select>
              <AppIcon name="chev-d" size="xs" />
            </div>
          </div>
          <div v-else class="fld">
            <label>插件包 ID</label>
            <input class="input sm mono" :value="pkg.packageId || ''" disabled />
          </div>

          <div v-if="gameSel === 'custom'" class="fld full">
            <div class="f-grid">
              <input v-model="customGameKey" class="input sm mono" placeholder="游戏英文标识（如 zzz）" />
              <input v-model="customGameName" class="input sm" placeholder="游戏中文名（如 绝区零）" />
            </div>
          </div>

          <div class="fld">
            <label>扩展 ID（英文小写/连字符）</label>
            <input v-model="entryId" class="input sm mono" placeholder="如 wuwa-my-daily" />
          </div>
          <div class="fld">
            <label>版本号</label>
            <input v-model="version" class="input sm mono" placeholder="如 1.0.0" />
          </div>

          <div class="fld full">
            <label>扩展名称</label>
            <input v-model="name" class="input sm" placeholder="如 每日一条龙" />
          </div>
          <div class="fld full">
            <label>简介</label>
            <input v-model="summary" class="input sm" placeholder="一句话说明这个扩展的功能" />
          </div>
          <div class="fld full">
            <label>更新说明（可选）</label>
            <textarea v-model="changelog" class="input sm" rows="2" placeholder="本次版本的改动或使用说明" />
          </div>

          <div v-if="pkg.kind === 'workflow' && officialPlugins.length" class="fld full">
            <label>依赖插件（已自动对齐官方目录最新版）</label>
            <div class="chips">
              <button
                v-for="p in officialPlugins"
                :key="p.id"
                type="button"
                class="chip"
                :class="{ on: selectedDepIds.includes(p.id) }"
                @click="toggleDep(p.id)"
              >
                <span>{{ p.name }}</span>
                <span class="cnt">v{{ p.version }}</span>
              </button>
            </div>
          </div>

          <div v-if="missingDetectedDeps.length" class="fld full">
            <div class="banner warn">
              <AppIcon name="alert" size="sm" />
              <span>
                检测到未在官方目录找到的依赖：{{ missingDetectedDeps.map((d) => `${d.id} v${d.version}`).join("、") }}
              </span>
            </div>
          </div>

          <div v-if="marketStore.account?.isMaintainer" class="fld full">
            <label>发布方式</label>
            <div class="sel sm">
              <select v-model="publishMode">
                <option value="direct">直接发布到官方仓库（维护者快捷模式）</option>
                <option value="pr">提交审核 PR（推荐多人审阅）</option>
              </select>
              <AppIcon name="chev-d" size="xs" />
            </div>
          </div>
        </div>
      </template>
    </div>

    <div class="dlg-f">
      <span class="hint">
        <template v-if="job">
          {{ job.state === "done" ? "发布流程已完成" : job.state === "error" ? "发布遇到错误" : "正在上传并提交…" }}
        </template>
        <template v-else>
          当前账号：@{{ marketStore.account?.login || "" }}
          {{ marketStore.account?.isMaintainer ? "（官方维护者）" : "· 提交后将自动创建审核 PR" }}
        </template>
      </span>

      <div class="r">
        <button
          v-if="job && (job.state === 'done' || job.state === 'error')"
          type="button"
          class="btn secondary"
          @click="marketStore.resetPublishState()"
        >
          发布另一个
        </button>
        <button type="button" class="btn secondary" @click="app.closeModal()">关闭</button>
        <button
          v-if="!job"
          type="button"
          class="btn primary"
          :disabled="!pkg || submitting || marketStore.inspectingFile || marketStore.publishCatalogRefreshing"
          @click="onSubmit"
        >
          {{
            submitting
              ? "提交中…"
              : marketStore.inspectingFile
                ? "解析包中…"
                : marketStore.publishCatalogRefreshing
                  ? "对齐最新依赖版本中…"
                  : "确认发布"
          }}
        </button>
      </div>
    </div>
  </div>
</template>
