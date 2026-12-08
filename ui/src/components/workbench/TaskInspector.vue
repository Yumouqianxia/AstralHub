<script setup lang="ts">
import { computed } from "vue";
import type { PluginPanelComponent } from "../../api";
import { useAppStore } from "../../stores/useAppStore";
import { useConsoleStore, taskDescription } from "../../stores/useConsoleStore";
import { useFormStore } from "../../stores/useFormStore";
import AppIcon from "../ui/AppIcon.vue";
import WorkflowParamForm from "./WorkflowParamForm.vue";
import LegacySchemaForm from "./LegacySchemaForm.vue";
import PluginPanelForm from "./PluginPanelForm.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const formStore = useFormStore();

const task = computed(() => consoleStore.selectedTask);
const isPluginMode = computed(() => consoleStore.inspectorMode === "plugin");
const wfMeta = computed(() => (task.value?.workflowId ? consoleStore.getWorkflowMeta(task.value.workflowId) : null));

const isDaemon = computed(() => task.value?.mode === "daemon");
const isDaemonOn = computed(() => {
  if (!task.value || !isDaemon.value) return false;
  const st = consoleStore.snapshot?.status;
  return !!(
    (st?.running && st.activeDaemon && st.activeTaskId === task.value.id) ||
    st?.resumeDaemonId === task.value.id
  );
});

const headerTitle = computed(() => {
  if (isPluginMode.value) {
    const p = formStore.activePluginPanel();
    return formStore.localePanelLabel(p?.definition?.titleKey) || p?.ownerName || "插件全局配置";
  }
  if (!task.value) return "参数与配置";
  const sc = task.value.source === "workflow" ? null : consoleStore.schemaMap[task.value.pluginTask || task.value.id];
  return task.value.title || sc?.title || task.value.id;
});

function findResetComponent(components?: PluginPanelComponent[]): PluginPanelComponent | null {
  for (const c of components || []) {
    if (c.kind === "button" && c.event && (c.id || "").includes("reset")) return c;
    if (c.children) {
      const found = findResetComponent(c.children);
      if (found) return found;
    }
  }
  return null;
}

const resetComp = computed(() => {
  if (!isPluginMode.value || !formStore.pluginSnapshot) return null;
  return findResetComponent(formStore.activePluginPanel()?.definition?.components);
});

function onResetPlugin() {
  if (!resetComp.value) return;
  if (window.confirm("确定恢复该插件的全部配置项与按键为默认值吗？")) {
    void formStore.sendPluginSetting(resetComp.value, true, "已恢复默认配置");
  }
}

function onTaskModeChange(e: Event) {
  if (!task.value) return;
  task.value.mode = (e.target as HTMLSelectElement).value;
  consoleStore.scheduleSave();
}

function onTaskTitleChange(e: Event) {
  if (!task.value) return;
  const v = (e.target as HTMLInputElement).value.trim();
  task.value.title = v || task.value.workflowId || task.value.id;
  consoleStore.scheduleSave();
}

function onTaskSubChange(e: Event) {
  if (!task.value) return;
  task.value.subtitle = (e.target as HTMLInputElement).value.trim();
  consoleStore.scheduleSave();
}
</script>

<template>
  <section class="insp">
    <div class="insp-head">
      <div class="insp-h1">
        <h2>{{ headerTitle }}</h2>
        <div class="acts">
          <template v-if="isPluginMode">
            <button
              v-if="resetComp"
              type="button"
              class="btn sm secondary"
              :disabled="formStore.pluginLoading || formStore.pluginSaving"
              @click="onResetPlugin"
            >
              <span>{{ formStore.localePanelLabel(resetComp.titleKey) || "恢复默认" }}</span>
            </button>
            <button
              type="button"
              class="ibtn"
              title="刷新插件配置"
              :disabled="formStore.pluginLoading || formStore.pluginSaving"
              @click="formStore.refreshPluginSettings()"
            >
              <AppIcon name="refresh" size="sm" />
            </button>
          </template>

          <template v-else-if="task">
            <button
              type="button"
              class="btn sm danger"
              title="从当前游戏队列移出"
              @click="consoleStore.removeTaskFromQueue(task.id)"
            >
              <AppIcon name="trash" size="xs" />
              <span>移出队列</span>
            </button>

            <button
              v-if="isDaemon"
              type="button"
              class="btn sm"
              :class="isDaemonOn ? 'danger' : 'soft'"
              :disabled="consoleStore.actionBusy"
              @click="consoleStore.toggleDaemon(task.id, !isDaemonOn)"
            >
              <AppIcon :name="isDaemonOn ? 'stop' : 'play'" size="xs" fill />
              <span>{{ isDaemonOn ? "停止常驻" : "开启常驻" }}</span>
            </button>

            <button
              v-else
              type="button"
              class="btn sm soft"
              :disabled="consoleStore.actionBusy"
              @click="consoleStore.startSingle(task.id)"
            >
              <AppIcon name="play" size="xs" fill />
              <span>单项启动</span>
            </button>
          </template>
        </div>
      </div>

      <div v-if="!isPluginMode && task" class="env">
        <span class="env-chip">
          <AppIcon :name="task.source === 'workflow' ? 'script' : 'sparkle'" size="xs" />
          <span>{{ task.source === "workflow" ? "Yotta 工作流" : "内置任务" }}</span>
          <span v-if="task.workflowId" class="mono">{{ task.workflowId.slice(0, 8) }}</span>
        </span>
        <span v-for="tag in (wfMeta?.tags || []).slice(0, 4)" :key="tag" class="pill-tag">{{ tag }}</span>
        <span class="sync">
          <template v-if="app.saveState === 'saving'">保存中…</template>
          <template v-else-if="app.saveState === 'saved'">已保存 <span class="mono">{{ app.saveTimeText }}</span></template>
        </span>
      </div>
    </div>

    <div class="insp-body">
      <PluginPanelForm v-if="isPluginMode" />

      <div v-else-if="!task" class="empty">
        <h3>选择一项任务查看参数</h3>
        <p>在左侧队列点击任务即可编辑参数，或点击「挂载」添加本地 Yotta 工作流。</p>
      </div>

      <template v-else-if="task.source === 'workflow'">
        <WorkflowParamForm :task="task" />

        <details class="card-collapse">
          <summary>
            <AppIcon name="edit" size="sm" />
            <span>任务卡片显示设置</span>
            <AppIcon name="chev-d" size="sm" class="chev" />
          </summary>
          <div>
            <div class="frow">
              <div>
                <div class="fl">任务运行类型</div>
                <div class="fh">常驻后台任务独立启停，执行顺序队列时自动让出并在完成后恢复</div>
              </div>
              <div class="fc">
                <div class="sel">
                  <select :value="task.mode === 'daemon' ? 'daemon' : 'queue'" @change="onTaskModeChange">
                    <option value="queue">顺序队列任务（参与全选与顺序执行）</option>
                    <option value="daemon">常驻后台任务（独立开关 · 自动抢占恢复）</option>
                  </select>
                  <AppIcon name="chev-d" size="sm" />
                </div>
              </div>
            </div>
            <div class="frow">
              <div>
                <div class="fl">任务卡片名称</div>
                <div class="fh">仅影响在星枢控台中的显示名</div>
              </div>
              <div class="fc">
                <input type="text" class="input" :value="task.title || ''" @change="onTaskTitleChange" />
              </div>
            </div>
            <div class="frow">
              <div>
                <div class="fl">简介说明</div>
                <div class="fh">显示在任务卡片第二行</div>
              </div>
              <div class="fc">
                <input type="text" class="input" :value="taskDescription(task)" @change="onTaskSubChange" />
              </div>
            </div>
          </div>
        </details>
      </template>

      <LegacySchemaForm v-else :task="task" />
    </div>
  </section>
</template>
