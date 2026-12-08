<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useAppStore } from "../stores/useAppStore";
import { SYSTEM_DISPATCH_WORKFLOW_ID, useConsoleStore } from "../stores/useConsoleStore";
import AppIcon from "../components/ui/AppIcon.vue";
import AppCheckbox from "../components/ui/AppCheckbox.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();

const loading = ref(false);
const search = ref("");
const selectedIds = ref<string[]>([]);
const fileInputRef = ref<HTMLInputElement | null>(null);

const existingWfIds = computed(() => {
  const g = consoleStore.activeGame;
  return new Set((g?.tasks || []).filter((t) => t.source === "workflow" && t.workflowId).map((t) => t.workflowId!));
});

const workflows = computed(() => {
  const q = search.value.trim().toLowerCase();
  return (consoleStore.yottaCatalog.workflows || []).filter((w) => {
    if (w.id === SYSTEM_DISPATCH_WORKFLOW_ID) return false;
    if (!q) return true;
    return (
      (w.name || "").toLowerCase().includes(q) ||
      (w.description || "").toLowerCase().includes(q) ||
      (w.id || "").toLowerCase().includes(q)
    );
  });
});

async function refresh() {
  loading.value = true;
  try {
    await consoleStore.refreshYottaCatalog();
  } finally {
    loading.value = false;
  }
}

function toggleSelect(wfId: string) {
  if (existingWfIds.value.has(wfId)) return;
  if (selectedIds.value.includes(wfId)) {
    selectedIds.value = selectedIds.value.filter((x) => x !== wfId);
  } else {
    selectedIds.value = [...selectedIds.value, wfId];
  }
}

function confirmMount() {
  if (!selectedIds.value.length) {
    app.showToast("请先勾选要挂载的工作流", "warn");
    return;
  }
  consoleStore.mountWorkflows(selectedIds.value);
  app.closeModal();
}

async function onImportFile(e: Event) {
  const inp = e.target as HTMLInputElement;
  const file = inp.files?.[0];
  inp.value = "";
  if (!file) return;
  const ok = await consoleStore.importPackFile(file);
  if (ok) app.closeModal();
}

onMounted(() => {
  void refresh();
});
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="dlg" style="--w: 600px; max-height: 580px" role="dialog" aria-label="挂载本地工作流">
    <div class="dlg-h">
      <AppIcon name="plus" />
      <div>
        <h3>挂载本地任务 / 导入资源包</h3>
        <p>从本地 Yotta 引擎挂载工作流到「{{ consoleStore.activeGame?.name || "当前空间" }}」，或直接导入 .zip/.yotta-workflow/.ynp</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <div class="row">
        <div class="mkt-search" style="max-width: none">
          <AppIcon name="search" size="sm" />
          <input v-model="search" type="text" placeholder="搜索本地 Yotta 工作流…" />
        </div>
        <input
          ref="fileInputRef"
          type="file"
          accept=".zip,.yotta-workflow,.ynp"
          style="display: none"
          @change="onImportFile"
        />
        <button type="button" class="btn sm soft" :disabled="consoleStore.packImporting" @click="fileInputRef?.click()">
          <AppIcon name="upload" size="xs" />
          <span>导入文件</span>
        </button>
        <button type="button" class="ibtn" title="刷新本地目录" :disabled="loading" @click="refresh">
          <AppIcon name="refresh" size="sm" :class="{ spin: loading }" />
        </button>
      </div>

      <div class="grp-b" style="max-height: 320px; overflow-y: auto">
        <div v-if="loading && !workflows.length" class="empty" style="padding: 24px">
          <p>正在从本地 Yotta 引擎读取可用任务…</p>
        </div>
        <div v-else-if="!consoleStore.yottaCatalog.connected" class="empty" style="padding: 24px">
          <p>未检测到本地 Yotta 引擎连接，请先在「系统设置 → 引擎环境」检查连接。</p>
        </div>
        <div v-else-if="!workflows.length" class="empty" style="padding: 24px">
          <p>未找到匹配的本地工作流，可点击「导入文件」直接导入。</p>
        </div>

        <div
          v-for="w in workflows"
          :key="w.id"
          class="res-item"
          @click="toggleSelect(w.id)"
        >
          <AppCheckbox
            :checked="selectedIds.includes(w.id)"
            :disabled="existingWfIds.has(w.id)"
            @toggle="toggleSelect(w.id)"
          />
          <div style="min-width: 0">
            <div class="row" style="gap: 6px">
              <span style="font-weight: 500">{{ w.name }}</span>
              <span v-if="existingWfIds.has(w.id)" class="badge st-done">已在队列</span>
            </div>
            <div class="rs">
              <span>{{ (w.description || `${w.nodeCount || 0} 节点`).replace(/^Yotta 原生纯后台工作流（(.+)）$/, "$1") }}</span>
              <span v-for="tag in (w.tags || []).slice(0, 3)" :key="tag" class="pill-tag">{{ tag }}</span>
            </div>
          </div>
        </div>
      </div>

      <details v-if="consoleStore.yottaCatalog.plugins.length" class="card-collapse">
        <summary>
          <span>已安装的本地扩展模块（{{ consoleStore.yottaCatalog.plugins.length }}）</span>
          <AppIcon name="chev-d" size="sm" class="chev" />
        </summary>
        <div style="padding: 8px 14px 12px; display: flex; flex-wrap: wrap; gap: 6px">
          <span
            v-for="p in consoleStore.yottaCatalog.plugins"
            :key="p.id"
            class="tag"
            :title="p.description || p.id"
          >
            <span class="dot" :class="p.enabled ? 'ok' : ''" />
            <span>{{ p.name || p.id }} v{{ p.version || "" }}</span>
          </span>
        </div>
      </details>
    </div>

    <div class="dlg-f">
      <span class="hint">已选 {{ selectedIds.length }} 项工作流</span>
      <div class="r">
        <button type="button" class="btn secondary" @click="app.closeModal()">取消</button>
        <button type="button" class="btn primary" :disabled="!selectedIds.length" @click="confirmMount">
          挂载到队列
        </button>
      </div>
    </div>
  </div>
</template>
