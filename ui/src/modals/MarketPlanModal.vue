<script setup lang="ts">
import { computed, ref } from "vue";
import { useAppStore } from "../stores/useAppStore";
import { useMarketStore } from "../stores/useMarketStore";
import AppIcon from "../components/ui/AppIcon.vue";

const app = useAppStore();
const marketStore = useMarketStore();

const riskConfirmed = ref(false);
const installing = ref(false);

const plan = computed(() => marketStore.pendingPlan);
const activeCount = computed(() => (plan.value?.items || []).filter((i) => i.action !== "skip").length);

function fmtSize(bytes?: number): string {
  const n = Number(bytes || 0);
  if (n <= 0) return "—";
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  if (n >= 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${n} B`;
}

function kindLabel(kind: string): string {
  if (kind === "bundle") return "一键包";
  if (kind === "plugin") return "插件";
  if (kind === "workflow") return "工作流";
  return kind;
}

function actionMeta(action: string): { text: string; cls: string } {
  if (action === "install") return { text: "新安装", cls: "st-done" };
  if (action === "update") return { text: "原地升级", cls: "st-paused" };
  return { text: "已是最新（跳过）", cls: "st-idle" };
}

async function onConfirm() {
  if (!plan.value || installing.value) return;
  installing.value = true;
  try {
    await marketStore.confirmInstall(!!(plan.value.requiresRiskConfirm && riskConfirmed.value));
  } finally {
    installing.value = false;
  }
}
</script>

<template>
  <template v-if="plan">
    <div class="scrim" @click="app.closeModal()" />
    <div class="dlg" style="--w: 600px" role="dialog" aria-label="安装确认">
      <div class="dlg-h">
        <AppIcon name="download" />
        <div>
          <h3>安装确认 · {{ plan.entryName }} v{{ plan.entryVersion }}</h3>
          <p>来源：{{ plan.sourceName }}</p>
        </div>
        <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
          <AppIcon name="x" size="sm" />
        </button>
      </div>

      <div class="dlg-b">
        <div class="banner info">
          <AppIcon name="shield" size="sm" />
          <span>
            <template v-if="activeCount === 0">
              所有组件均已处于最新状态，点击确认可跳过重复下载。
            </template>
            <template v-else>
              将下载 {{ activeCount }} 项文件（共 {{ fmtSize(plan.totalDownloadBytes) }}），全部通过 SHA-256 校验后再执行安装{{
                plan.needsRestart ? "；插件导入完成后将自动重载本地 Yotta 引擎 1 次。" : "；纯工作流部署，无需重启引擎。"
              }}
            </template>
          </span>
        </div>

        <div class="grp-b">
          <div v-for="it in plan.items" :key="it.entryId" class="plan-item">
            <span class="tag">{{ kindLabel(it.kind) }}</span>
            <div style="min-width: 0">
              <div class="pn">
                {{ it.name }}
                <span class="mono muted" style="font-weight: 400; font-size: 11px; margin-left: 4px">
                  {{ it.installedVersion ? `${it.installedVersion} → v${it.version}` : `v${it.version}` }}
                </span>
              </div>
              <div class="ps">
                SHA-256: {{ it.sha256 || "—" }} · {{ fmtSize(it.size) }}
                <template v-if="it.kind === 'workflow' && it.existingTaskId">
                  · 将原地替换并自动保留原有参数
                </template>
              </div>
            </div>
            <span class="badge" :class="actionMeta(it.action).cls">{{ actionMeta(it.action).text }}</span>
          </div>
        </div>

        <div v-if="plan.requiresRiskConfirm" class="risk">
          <b>⚠ 第三方可执行插件安全提示</b>
          <div>
            该扩展来自非官方订阅源「<strong>{{ plan.sourceName }}</strong>」，包含可执行的 <code>.ynp</code> 插件程序，安装后将以本机用户权限运行。请务必确认作者与来源可信，并核对上方 SHA-256 摘要。
          </div>
          <label>
            <input v-model="riskConfirmed" type="checkbox" />
            <span>我已核实该第三方来源可信，并自愿承担安装风险</span>
          </label>
        </div>
      </div>

      <div class="dlg-f">
        <div class="r">
          <button type="button" class="btn secondary" @click="app.closeModal()">取消</button>
          <button
            type="button"
            class="btn primary"
            :disabled="installing || (plan.requiresRiskConfirm && !riskConfirmed)"
            @click="onConfirm"
          >
            {{
              activeCount === 0
                ? "确认（无需下载）"
                : plan.needsRestart
                  ? "下载安装并自动重载引擎"
                  : "开始下载并安装"
            }}
          </button>
        </div>
      </div>
    </div>
  </template>
</template>
