<script setup lang="ts">
import { computed, ref } from "vue";
import { useAppStore } from "../../stores/useAppStore";
import { useConsoleStore, taskDescription } from "../../stores/useConsoleStore";
import { useFormStore } from "../../stores/useFormStore";
import type { TaskState, TaskStatusValue } from "../../api";
import AppIcon from "../ui/AppIcon.vue";
import AppCheckbox from "../ui/AppCheckbox.vue";
import AppSwitch from "../ui/AppSwitch.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const formStore = useFormStore();

const packFileRef = ref<HTMLInputElement | null>(null);
const dragSrcId = ref<string | null>(null);
const dragOverId = ref<string | null>(null);
const dragOverPos = ref<"top" | "bottom">("bottom");
const draggableRowId = ref<string | null>(null);

const enabledCount = computed(() => consoleStore.queueTasks.filter((t) => t.enabled).length);
const totalQueueCount = computed(() => consoleStore.queueTasks.length);
const allChecked = computed(() => totalQueueCount.value > 0 && enabledCount.value === totalQueueCount.value);
const mixedChecked = computed(() => enabledCount.value > 0 && enabledCount.value < totalQueueCount.value);

const isQueueRunning = computed(
  () => !!(consoleStore.snapshot?.status.running && !consoleStore.snapshot.status.activeDaemon),
);
const remainingCount = computed(() => {
  const st = consoleStore.snapshot?.status;
  if (!st?.running) return 0;
  return 1 + (st.queuedTaskIds?.length || 0);
});

const boundTargetInfo = computed(() => {
  const slot = consoleStore.activeGame?.defaultTargetSlot || "";
  const targets = consoleStore.targetsCache.targets || [];
  if (slot) {
    const found = targets.find((t) => t.slot === slot);
    if (found) {
      let title = "";
      try {
        const prof = typeof found.profile === "string" ? JSON.parse(found.profile) : found.profile;
        title = prof?.windowTitle || "";
      } catch {}
      return {
        bound: true,
        label: found.label || found.slot,
        detail: title ? `${found.slot} · "${title}"` : found.slot,
      };
    }
    return { bound: true, label: slot, detail: "默认目标槽位" };
  }
  if (targets.length > 0) {
    return { bound: false, label: `已有 ${targets.length} 个目标槽位`, detail: "点击一键绑定到当前游戏" };
  }
  return { bound: false, label: "尚未绑定游戏窗口", detail: "点击扫描并一键绑定 WGC 后台窗口" };
});

function taskTitle(t: TaskState): string {
  const sc = t.source === "workflow" ? null : consoleStore.schemaMap[t.pluginTask || t.id];
  return t.title || sc?.title || t.id;
}

function taskSub(t: TaskState): string {
  const sc = t.source === "workflow" ? null : consoleStore.schemaMap[t.pluginTask || t.id];
  return taskDescription(t, sc?.subtitle || "");
}

function taskStatus(t: TaskState): TaskStatusValue {
  return consoleStore.snapshot?.status.taskStatuses?.[t.id] || "";
}

function statusBadge(st: TaskStatusValue): { label: string; cls: string } | null {
  switch (st) {
    case "running":
      return { label: "运行中", cls: "st-running" };
    case "queued":
      return { label: "排队中", cls: "st-queued" };
    case "done":
      return { label: "已完成", cls: "st-done" };
    case "paused":
      return { label: "已暂停", cls: "st-paused" };
    case "error":
      return { label: "异常", cls: "st-error" };
    case "stopped":
      return { label: "已停止", cls: "st-stopped" };
    default:
      return null;
  }
}

function isTaskRunning(t: TaskState): boolean {
  return taskStatus(t) === "running" && !!consoleStore.snapshot?.status.running;
}

function daemonDisplayTitle(t: TaskState): string {
  return taskTitle(t).replace(/^鸣潮\s*[·・\-]\s*/, "").trim();
}

function isDaemonActive(t: TaskState): boolean {
  const st = consoleStore.snapshot?.status;
  return !!(st?.running && st.activeDaemon && st.activeTaskId === t.id);
}

function isDaemonArmed(t: TaskState): boolean {
  return consoleStore.snapshot?.status.resumeDaemonId === t.id;
}

function panelTitle(panelId: string, titleKey?: string, ownerName?: string): string {
  const raw = formStore.localePanelLabel(titleKey) || ownerName || panelId;
  return raw.replace(/^鸣潮\s*[·・\-]\s*/, "").replace(/\s*服务状态$/, "").trim();
}

function onDragStart(e: DragEvent, id: string) {
  if (draggableRowId.value !== id) {
    e.preventDefault();
    return;
  }
  dragSrcId.value = id;
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("text/plain", id);
  }
}

function onDragOver(e: DragEvent, targetId: string) {
  if (!dragSrcId.value || dragSrcId.value === targetId) return;
  e.preventDefault();
  const list = consoleStore.queueTasks;
  const fromIdx = list.findIndex((t) => t.id === dragSrcId.value);
  const toIdx = list.findIndex((t) => t.id === targetId);
  dragOverId.value = targetId;
  dragOverPos.value = fromIdx > toIdx ? "top" : "bottom";
}

function onDrop(e: DragEvent, targetId: string) {
  e.preventDefault();
  if (dragSrcId.value && dragSrcId.value !== targetId) {
    consoleStore.reorderQueueTask(dragSrcId.value, targetId);
  }
  resetDrag();
}

function onDragLeave(targetId: string) {
  if (dragOverId.value === targetId) dragOverId.value = null;
}

function resetDrag() {
  dragSrcId.value = null;
  dragOverId.value = null;
  draggableRowId.value = null;
}

async function onPackFilePicked(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  await consoleStore.importPackFile(file);
}
</script>

<template>
  <aside class="queue">
    <input
      ref="packFileRef"
      type="file"
      accept=".zip,.yotta-workflow,.ynp"
      style="display: none"
      @change="onPackFilePicked"
    />

    <!-- Target Window Binding Card -->
    <button
      v-if="consoleStore.activeGame"
      type="button"
      class="bind"
      :class="{ warn: !boundTargetInfo.bound }"
      title="扫描并绑定当前游戏的目标窗口"
      @click="app.openModal('target')"
    >
      <span class="bi">
        <AppIcon name="monitor" size="sm" />
      </span>
      <span class="bt">
        <span class="dot" :class="boundTargetInfo.bound ? 'ok' : 'warn'" />
        <span class="ellipsis">{{ boundTargetInfo.label }}</span>
      </span>
      <span class="ba">
        <AppIcon name="chev-r" size="sm" />
      </span>
      <span class="bd">{{ boundTargetInfo.detail }}</span>
    </button>

    <!-- Queue Header -->
    <div class="q-head">
      <AppCheckbox
        v-if="totalQueueCount > 0"
        :checked="allChecked"
        :mixed="mixedChecked"
        :title="allChecked ? '取消全选' : '全选队列任务'"
        @toggle="consoleStore.toggleAllQueueTasks()"
      />
      <span class="ttl">任务队列</span>
      <span class="cnt">{{ enabledCount }}/{{ totalQueueCount }}</span>
      <div class="grow" />
      <button
        type="button"
        class="btn sm ghost"
        title="挂载本地工作流或导入资源包"
        @click="app.openModal('mount')"
      >
        <AppIcon name="plus" size="xs" />
        <span>挂载</span>
      </button>
    </div>

    <!-- Queue List -->
    <div class="q-list">
      <template v-if="!consoleStore.activeGame">
        <div class="empty">
          <h3>还没有游戏空间</h3>
          <p>直接把 <strong>.zip 游戏整合包</strong> 拖入窗口，或点击下方按钮导入/创建空间。</p>
          <div class="row">
            <button type="button" class="btn sm soft" @click="packFileRef?.click()">
              <AppIcon name="upload" size="xs" />
              <span>导入整合包</span>
            </button>
            <button type="button" class="btn sm secondary" @click="app.openGameModal(null)">
              <span>添加空间</span>
            </button>
          </div>
        </div>
      </template>

      <template v-else-if="consoleStore.activeGame.tasks.length === 0">
        <div class="empty">
          <h3>队列空空如也</h3>
          <p>「{{ consoleStore.activeGame.name }}」还没有挂载任务。</p>
          <button type="button" class="btn sm soft" @click="app.openModal('mount')">
            <AppIcon name="plus" size="xs" />
            <span>挂载任务</span>
          </button>
        </div>
      </template>

      <template v-else>
        <div
          v-for="(t, idx) in consoleStore.queueTasks"
          :key="t.id"
          class="trow"
          :class="{
            sel: consoleStore.inspectorMode === 'task' && consoleStore.selectedTaskId === t.id,
            off: !t.enabled,
            running: isTaskRunning(t),
            dragging: dragSrcId === t.id,
            'drag-over-top': dragOverId === t.id && dragOverPos === 'top',
            'drag-over-bottom': dragOverId === t.id && dragOverPos === 'bottom',
          }"
          :draggable="draggableRowId === t.id"
          @dragstart="onDragStart($event, t.id)"
          @dragover="onDragOver($event, t.id)"
          @dragleave="onDragLeave(t.id)"
          @drop="onDrop($event, t.id)"
          @dragend="resetDrag"
          @click="consoleStore.selectTask(t.id)"
        >
          <span
            class="grip"
            title="按住拖拽调整执行顺序"
            @mousedown="draggableRowId = t.id"
            @mouseup="draggableRowId = null"
          >
            <AppIcon name="grip" size="xs" />
          </span>

          <div class="ck">
            <AppCheckbox
              :checked="t.enabled"
              title="勾选纳入「按顺序启动已勾选」"
              @toggle="consoleStore.toggleTaskEnabled(t.id)"
            />
          </div>

          <div class="meta">
            <div class="t1">
              <span class="idx">{{ String(idx + 1).padStart(2, "0") }}</span>
              <span class="tt">{{ taskTitle(t) }}</span>
              <span
                v-if="statusBadge(taskStatus(t))"
                class="badge"
                :class="statusBadge(taskStatus(t))!.cls"
              >
                <i />
                {{ statusBadge(taskStatus(t))!.label }}
              </span>
            </div>
            <div v-if="taskSub(t)" class="t2">
              <span class="ellipsis">{{ taskSub(t) }}</span>
            </div>
          </div>

          <div class="right">
            <button
              type="button"
              class="ibtn sm play"
              :class="{ stop: isTaskRunning(t) }"
              :title="isTaskRunning(t) ? '停止当前任务' : `仅运行「${taskTitle(t)}」`"
              :disabled="consoleStore.actionBusy"
              @click.stop="isTaskRunning(t) ? consoleStore.stopRun() : consoleStore.startSingle(t.id)"
            >
              <AppIcon :name="isTaskRunning(t) ? 'stop' : 'play'" size="xs" fill />
            </button>
          </div>
        </div>

        <!-- Resident Daemons & Plugin Panels Section -->
        <template v-if="consoleStore.daemonTasks.length > 0 || (formStore.pluginCatalog?.panels.length || 0) > 0">
          <div class="q-sec">
            <AppIcon name="radar" size="xs" />
            <span>常驻与插件</span>
            <span class="ln" />
          </div>

          <div
            v-for="d in consoleStore.daemonTasks"
            :key="d.id"
            class="trow daemon"
            :class="{
              sel: consoleStore.inspectorMode === 'task' && consoleStore.selectedTaskId === d.id,
              running: isDaemonActive(d),
            }"
            @click="consoleStore.selectTask(d.id)"
          >
            <span class="dicon" title="常驻后台助手">
              <AppIcon name="radar" size="sm" />
            </span>
            <div class="meta">
              <div class="t1">
                <span class="tt">{{ daemonDisplayTitle(d) }}</span>
                <span v-if="isDaemonActive(d)" class="badge st-daemon"><i />常驻中</span>
                <span v-else-if="isDaemonArmed(d)" class="badge st-queued"><i />队列后恢复</span>
                <span v-else class="badge st-idle">待机</span>
              </div>
            </div>
            <AppSwitch
              :model-value="isDaemonActive(d) || isDaemonArmed(d)"
              :disabled="consoleStore.actionBusy"
              :title="isDaemonActive(d) || isDaemonArmed(d) ? '关闭常驻后台' : '开启常驻后台'"
              @update:model-value="(val) => consoleStore.toggleDaemon(d.id, val)"
            />
          </div>

          <div
            v-for="panel in formStore.pluginCatalog?.panels || []"
            :key="panel.id"
            class="trow panel"
            :class="{
              sel: consoleStore.inspectorMode === 'plugin' && formStore.selectedPluginPanelId === panel.id,
            }"
            @click="consoleStore.selectPluginPanel(panel.id)"
          >
            <span class="dicon p" title="本地扩展插件配置">
              <AppIcon name="sliders" size="sm" />
            </span>
            <div class="meta">
              <div class="t1">
                <span class="tt">{{ panelTitle(panel.id, panel.definition?.titleKey, panel.ownerName) }}</span>
              </div>
            </div>
            <span class="pill-tag">插件</span>
          </div>
        </template>
      </template>
    </div>

    <!-- Queue Footer Actions -->
    <div class="q-foot">
      <div class="q-actions">
        <div v-if="isQueueRunning" class="run-state">
          <AppIcon name="refresh" size="sm" class="spin" />
          <span class="ellipsis">
            {{ consoleStore.snapshot?.status.stopRequested ? "正在停止…" : "顺序队列运行中" }}
          </span>
          <span v-if="remainingCount > 1" class="mono">余 {{ remainingCount }} 项</span>
        </div>
        <button
          v-else
          type="button"
          class="btn lg primary grow"
          :disabled="!consoleStore.activeGame || enabledCount === 0 || consoleStore.actionBusy"
          @click="consoleStore.startAll()"
        >
          <AppIcon name="play" size="xs" fill />
          <span>按顺序启动已勾选</span>
        </button>

        <button
          type="button"
          class="btn lg danger"
          :disabled="!consoleStore.snapshot?.status.running"
          title="停止当前执行"
          @click="consoleStore.stopRun()"
        >
          <AppIcon name="stop" size="xs" fill />
        </button>
      </div>
    </div>
  </aside>
</template>
