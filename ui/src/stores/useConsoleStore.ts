import { computed, ref } from "vue";
import { defineStore } from "pinia";
import {
  transport,
  type ConsoleSnapshot,
  type EngineSettings,
  type EngineStatus,
  type GameSchema,
  type GameSpace,
  type TaskSchema,
  type TaskState,
  type YottaCatalogResponse,
  type YottaTargetsResponse,
  type YottaWorkflowMeta,
} from "../api";
import { useAppStore } from "./useAppStore";
import { useFormStore } from "./useFormStore";
import { useInboxStore } from "./useInboxStore";

export const SYSTEM_DISPATCH_WORKFLOW_ID = "729f1696-a926-4e42-bfa5-f57d95672dcd";

export function taskDescription(task: TaskState, fallback = ""): string {
  const description = task.subtitle || fallback;
  if (task.source !== "workflow") return description;
  if (/^Yotta 原生工作流（[0-9]+ 节点）$/.test(description)) return "";
  return description.replace(/^Yotta 原生纯后台工作流（(.+)）$/, "$1");
}

export const useConsoleStore = defineStore("console", () => {
  const snapshot = ref<ConsoleSnapshot | null>(null);
  const consoleOffline = ref(false);
  const engineInfo = ref<EngineStatus | null>(null);
  const yottaCatalog = ref<YottaCatalogResponse>({ connected: false, workflows: [], plugins: [] });
  const targetsCache = ref<YottaTargetsResponse & { loaded: boolean; loading: boolean }>({
    loaded: false,
    loading: false,
    targets: [],
    applications: [],
  });

  const selectedTaskId = ref<string>("");
  const inspectorMode = ref<"task" | "plugin">("task");
  const actionBusy = ref(false);
  const packImporting = ref(false);

  const unreadErrors = ref(0);
  const seenErrorIds = new Set<number>();
  const seenLogEventIds = new Set<number>();
  let wasEngineConnected = false;

  // Serialized state save queue (Codex P1 #1)
  let editEpoch = 0;
  let savedEpoch = 0;
  let saveDebounceTimer = 0;
  let saveQueuePromise: Promise<void> | null = null;

  // Monotonic sequence for discarding stale poll responses (Codex P1 #1)
  let stateSeq = 0;
  let pollInFlight = false;
  let pollTimer = 0;
  let catalogTimer = 0;

  const schemaMap = computed<Record<string, TaskSchema>>(() => {
    const map: Record<string, TaskSchema> = {};
    const schemas: GameSchema[] = snapshot.value?.schemas || [];
    for (const g of schemas) {
      for (const t of g.tasks || []) {
        map[t.id] = t;
      }
    }
    return map;
  });

  const games = computed<GameSpace[]>(() => snapshot.value?.state.games || []);

  const activeGame = computed<GameSpace | null>(() => {
    const list = games.value;
    if (!list.length) return null;
    const id = snapshot.value?.state.activeGame;
    return list.find((g) => g.id === id) || list[0] || null;
  });

  const queueTasks = computed<TaskState[]>(() => {
    const g = activeGame.value;
    if (!g) return [];
    return (g.tasks || []).filter((t) => t.mode !== "daemon");
  });

  const daemonTasks = computed<TaskState[]>(() => {
    const g = activeGame.value;
    if (!g) return [];
    return (g.tasks || []).filter((t) => t.mode === "daemon");
  });

  const selectedTask = computed<TaskState | null>(() => {
    const g = activeGame.value;
    if (!g) return null;
    return (g.tasks || []).find((t) => t.id === selectedTaskId.value) || null;
  });

  const activeRunningTask = computed<TaskState | null>(() => {
    const st = snapshot.value?.status;
    if (!st?.running || !st.activeTaskId) return null;
    const g = games.value.find((x) => x.id === st.activeGameId) || activeGame.value;
    return g?.tasks.find((t) => t.id === st.activeTaskId) || null;
  });

  const activeGameWorkflowIds = computed<string[]>(() => {
    const g = activeGame.value;
    if (!g) return [];
    return [...new Set((g.tasks || []).filter((t) => t.source === "workflow" && t.workflowId).map((t) => t.workflowId!))];
  });

  function ensureSelectedTask() {
    const g = activeGame.value;
    if (!g || !g.tasks.length) {
      selectedTaskId.value = "";
      return;
    }
    if (!g.tasks.some((t) => t.id === selectedTaskId.value)) {
      selectedTaskId.value = g.tasks[0]!.id;
    }
  }

  function getWorkflowMeta(workflowId?: string): YottaWorkflowMeta | null {
    if (!workflowId) return null;
    return yottaCatalog.value.workflows.find((w) => w.id === workflowId) || null;
  }

  function observeLogs(snap: ConsoleSnapshot, isInitial: boolean) {
    const inbox = useInboxStore();
    const logs = snap.logs || [];
    for (const l of logs) {
      const lvl = (l.level || "info").toLowerCase();
      if (lvl === "error" && !seenErrorIds.has(l.id)) {
        seenErrorIds.add(l.id);
        if (!isInitial) {
          unreadErrors.value++;
        }
      }
      if (!seenLogEventIds.has(l.id)) {
        seenLogEventIds.add(l.id);
        if (!isInitial) {
          if (lvl === "error") {
            inbox.pushObservedEvent({
              id: `log-${l.id}`,
              kind: "error",
              title: "任务或引擎异常",
              detail: l.text,
              time: l.time,
              game: activeGame.value?.name,
            });
          } else if (l.text.includes("队列全部任务执行完成") || l.text.includes("执行完成")) {
            inbox.pushObservedEvent({
              id: `log-${l.id}`,
              kind: "done",
              title: l.text.includes("队列全部") ? "队列执行完成" : "任务执行完成",
              detail: l.text,
              time: l.time,
              game: activeGame.value?.name,
            });
          } else if (lvl === "warn" && (l.text.includes("已停止") || l.text.includes("已暂停") || l.text.includes("中断"))) {
            inbox.pushObservedEvent({
              id: `log-${l.id}`,
              kind: "warn",
              title: "任务停止或中断",
              detail: l.text,
              time: l.time,
              game: activeGame.value?.name,
            });
          }
        }
      }
    }
  }

  function applyAuthoritativeSnapshot(fresh: ConsoleSnapshot, replaceGames = true) {
    stateSeq++;
    const isInitial = !snapshot.value;
    if (!snapshot.value || replaceGames) {
      if (saveDebounceTimer) {
        window.clearTimeout(saveDebounceTimer);
        saveDebounceTimer = 0;
      }
      snapshot.value = fresh;
      savedEpoch = editEpoch;
      ensureSelectedTask();
    } else {
      const teamOverride = snapshot.value.state.global.teamOverride;
      snapshot.value.status = fresh.status;
      snapshot.value.logs = fresh.logs;
      snapshot.value.state.global = { ...fresh.state.global, teamOverride };
      // Sync Go-side defaultTargetSlot updates without clobbering unsaved local tasks/games
      for (const serverG of fresh.state.games) {
        const localG = snapshot.value.state.games.find((g) => g.id === serverG.id);
        if (localG && serverG.defaultTargetSlot && localG.defaultTargetSlot !== serverG.defaultTargetSlot) {
          localG.defaultTargetSlot = serverG.defaultTargetSlot;
        }
      }
    }
    observeLogs(fresh, isInitial);
  }

  function scheduleSave() {
    const app = useAppStore();
    editEpoch++;
    app.setSaveState("saving");
    if (saveDebounceTimer) {
      window.clearTimeout(saveDebounceTimer);
    }
    saveDebounceTimer = window.setTimeout(() => {
      saveDebounceTimer = 0;
      void flushSave().catch((err) => {
        app.showToast(`保存失败：${err instanceof Error ? err.message : String(err)}`, "error");
      });
    }, 180);
  }

  async function flushSave(): Promise<void> {
    if (saveDebounceTimer) {
      window.clearTimeout(saveDebounceTimer);
      saveDebounceTimer = 0;
    }
    if (saveQueuePromise) {
      await saveQueuePromise;
      if (savedEpoch >= editEpoch) return;
    }
    if (savedEpoch >= editEpoch || !snapshot.value) return;

    const app = useAppStore();
    const run = async () => {
      while (savedEpoch < editEpoch && snapshot.value) {
        const targetEpoch = editEpoch;
        const g = activeGame.value;
        snapshot.value.state.tasks = g ? g.tasks : [];
        const payload = JSON.parse(JSON.stringify(snapshot.value.state));
        stateSeq++;
        const saved = await transport.saveState(payload);
        // Also advance sequence at completion so polls started mid-save are discarded (Codex P1 #3)
        stateSeq++;
        savedEpoch = targetEpoch;
        if (snapshot.value) {
          snapshot.value.status = saved.status;
          snapshot.value.logs = saved.logs;
        }
      }
      app.setSaveState("saved");
    };

    const p = run().finally(() => {
      if (saveQueuePromise === p) saveQueuePromise = null;
    });
    saveQueuePromise = p;
    return p;
  }

  /* ==================== Game Space & Queue Mutations ==================== */
  function selectGame(gameId: string) {
    if (!snapshot.value) return;
    if (snapshot.value.state.activeGame === gameId) return;
    const g = snapshot.value.state.games.find((x) => x.id === gameId);
    if (!g) return;
    snapshot.value.state.activeGame = gameId;
    snapshot.value.state.tasks = g.tasks;
    selectedTaskId.value = g.tasks.length ? g.tasks[0]!.id : "";
    inspectorMode.value = "task";
    scheduleSave();
  }

  function selectTask(taskId: string) {
    selectedTaskId.value = taskId;
    inspectorMode.value = "task";
  }

  function selectPluginPanel(panelId: string) {
    const formStore = useFormStore();
    const prevId = formStore.selectedPluginPanelId;
    if (panelId) formStore.selectedPluginPanelId = panelId;
    inspectorMode.value = "plugin";
    if ((panelId && panelId !== prevId) || !formStore.pluginSnapshot) {
      void formStore.refreshPluginSettings(panelId || formStore.selectedPluginPanelId || "");
    }
  }

  function upsertGameSpace(input: {
    id: string | null;
    name: string;
    iconText: string;
    iconImage: string;
    subtitle: string;
  }) {
    if (!snapshot.value) return;
    const app = useAppStore();
    const name = input.name.trim();
    const iconText = input.iconText.trim() || name.slice(0, 1);
    const subtitle = input.subtitle.trim();

    if (input.id) {
      const g = snapshot.value.state.games.find((x) => x.id === input.id);
      if (g) {
        g.name = name;
        g.iconText = iconText;
        g.iconImage = input.iconImage;
        g.subtitle = subtitle;
        app.showToast(`已更新游戏空间「${name}」`);
      }
    } else {
      const id = `game-${Date.now().toString(36)}`;
      snapshot.value.state.games.push({
        id,
        name,
        iconText,
        iconImage: input.iconImage,
        subtitle,
        tasks: [],
      });
      snapshot.value.state.activeGame = id;
      snapshot.value.state.tasks = [];
      selectedTaskId.value = "";
      inspectorMode.value = "task";
      app.showToast(`已创建游戏空间「${name}」，可点击「＋ 挂载」添加工作流`);
    }
    scheduleSave();
  }

  function deleteGameSpace(gameId: string) {
    if (!snapshot.value) return;
    const app = useAppStore();
    const g = snapshot.value.state.games.find((x) => x.id === gameId);
    if (!g) return;
    snapshot.value.state.games = snapshot.value.state.games.filter((x) => x.id !== gameId);
    if (snapshot.value.state.activeGame === gameId) {
      snapshot.value.state.activeGame = snapshot.value.state.games[0]?.id || "";
      selectedTaskId.value = "";
    }
    ensureSelectedTask();
    scheduleSave();
    app.showToast(`已移除游戏空间「${g.name}」`, "warn");
  }

  function toggleTaskEnabled(taskId: string) {
    const g = activeGame.value;
    if (!g) return;
    const task = g.tasks.find((t) => t.id === taskId);
    if (!task) return;
    task.enabled = !task.enabled;
    scheduleSave();
  }

  function toggleAllQueueTasks() {
    const list = queueTasks.value;
    if (!list.length) return;
    const allOn = list.every((t) => t.enabled);
    list.forEach((t) => {
      t.enabled = !allOn;
    });
    scheduleSave();
  }

  function reorderQueueTask(fromTaskId: string, toTaskId: string) {
    const g = activeGame.value;
    if (!g || fromTaskId === toTaskId) return;
    const fromIdx = g.tasks.findIndex((t) => t.id === fromTaskId);
    const toIdx = g.tasks.findIndex((t) => t.id === toTaskId);
    if (fromIdx < 0 || toIdx < 0) return;
    const [moved] = g.tasks.splice(fromIdx, 1);
    if (!moved) return;
    g.tasks.splice(toIdx, 0, moved);
    scheduleSave();
  }

  function removeTaskFromQueue(taskId: string) {
    const g = activeGame.value;
    if (!g) return;
    g.tasks = g.tasks.filter((t) => t.id !== taskId);
    if (selectedTaskId.value === taskId) {
      selectedTaskId.value = g.tasks[0]?.id || "";
    }
    scheduleSave();
    useAppStore().showToast("已从当前游戏队列移出（不会删除 Yotta 本地文件）");
  }

  function mountWorkflows(workflowIds: string[]) {
    const g = activeGame.value;
    if (!g) return 0;
    const wfMap = new Map(yottaCatalog.value.workflows.map((w) => [w.id, w]));
    let added = 0;
    for (const wfId of workflowIds) {
      const w = wfMap.get(wfId);
      if (!w) continue;
      const taskId = `wf-${wfId.slice(0, 8)}-${Math.random().toString(36).slice(2, 5)}`;
      g.tasks.push({
        id: taskId,
        source: "workflow",
        workflowId: w.id,
        title: w.name,
        subtitle: w.description || "",
        enabled: true,
        params: {},
      });
      selectedTaskId.value = taskId;
      inspectorMode.value = "task";
      added++;
    }
    if (added > 0) {
      scheduleSave();
      useAppStore().showToast(`已成功挂载 ${added} 项到「${g.name}」`);
    }
    return added;
  }

  /* ==================== Execution Actions (Codex P1 #2) ==================== */
  async function startAll() {
    if (actionBusy.value) return;
    const app = useAppStore();
    const formStore = useFormStore();
    actionBusy.value = true;
    try {
      const targetGameId = activeGame.value?.id || "";
      const wfIds = queueTasks.value
        .filter((t) => t.enabled && t.source === "workflow" && t.workflowId)
        .map((t) => t.workflowId!);
      await formStore.flushWorkflowParameters(wfIds);
      if ((activeGame.value?.id || "") !== targetGameId) {
        throw new Error("启动过程中已切换游戏空间，已取消本次启动");
      }
      await flushSave();
      const res = await transport.startAll();
      applyAuthoritativeSnapshot(res, false);
      app.showToast("已启动勾选的顺序队列");
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      actionBusy.value = false;
    }
  }

  async function startSingle(taskId: string) {
    if (actionBusy.value) return;
    const app = useAppStore();
    const formStore = useFormStore();
    actionBusy.value = true;
    try {
      const task = activeGame.value?.tasks.find((t) => t.id === taskId);
      if (task?.source === "workflow" && task.workflowId) {
        await formStore.flushWorkflowParameters([task.workflowId]);
      }
      await flushSave();
      const res = await transport.startSingle(taskId);
      applyAuthoritativeSnapshot(res, false);
      app.showToast("已启动单项任务");
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      actionBusy.value = false;
    }
  }

  async function toggleDaemon(taskId: string, enabled: boolean) {
    if (actionBusy.value) return;
    const app = useAppStore();
    const formStore = useFormStore();
    actionBusy.value = true;
    try {
      const task = activeGame.value?.tasks.find((t) => t.id === taskId);
      if (enabled && task?.source === "workflow" && task.workflowId) {
        await formStore.flushWorkflowParameters([task.workflowId]);
      }
      await flushSave();
      const res = await transport.toggleDaemon(taskId, enabled);
      applyAuthoritativeSnapshot(res, false);
      if (enabled) {
        app.showToast(
          res.status.resumeDaemonId === taskId ? "已预约：顺序队列结束后自动启动常驻" : "已开启常驻后台任务",
        );
      } else {
        app.showToast("已关闭常驻后台任务", "warn");
      }
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      actionBusy.value = false;
    }
  }

  async function stopRun() {
    const app = useAppStore();
    try {
      const res = await transport.stopRun();
      applyAuthoritativeSnapshot(res, false);
      app.showToast("已发送停止信号", "warn");
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function clearLogs() {
    const app = useAppStore();
    try {
      const res = await transport.clearLogs();
      unreadErrors.value = 0;
      applyAuthoritativeSnapshot(res, false);
    } catch (err) {
      app.showToast(`清空失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  async function exportLogs() {
    const app = useAppStore();
    try {
      const { blob, filename } = await transport.exportLogs();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      app.showToast(`已导出诊断日志：${filename}`);
    } catch (err) {
      app.showToast(`导出日志失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  /* ==================== Engine, Catalog, Targets, Pack Import ==================== */
  async function refreshEngineStatus() {
    try {
      engineInfo.value = await transport.getEngineStatus();
    } catch {
      // ignore transient error
    }
  }

  async function retryEngine() {
    const app = useAppStore();
    try {
      await transport.retryEngine();
      app.showToast("已发出引擎重连请求");
      await pollOnce();
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function openYottaEditor() {
    const app = useAppStore();
    try {
      app.closeModal();
      app.showToast("正在切换到 Yotta 工作流编辑器…");
      const res = await transport.openYottaEditor();
      app.showToast(res.message || "已启动 Yotta 编辑器");
      await refreshEngineStatus();
      await pollOnce();
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function saveEngineSettings(settings: EngineSettings) {
    const app = useAppStore();
    try {
      await transport.saveEngineSettings(settings);
      await refreshEngineStatus();
      app.showToast("引擎连接设置已保存");
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function refreshYottaCatalog() {
    try {
      yottaCatalog.value = await transport.getYottaCatalog();
    } catch {
      // keep previous catalog
    }
  }

  async function refreshTargets(force = false) {
    if (targetsCache.value.loading) return targetsCache.value;
    if (targetsCache.value.loaded && !force) return targetsCache.value;
    targetsCache.value.loading = true;
    try {
      const data = await transport.getTargets();
      targetsCache.value.targets = data.targets;
      targetsCache.value.applications = data.applications;
      targetsCache.value.loaded = true;
    } catch {
      // keep previous
    } finally {
      targetsCache.value.loading = false;
    }
    return targetsCache.value;
  }

  async function importPackFile(file: File): Promise<boolean> {
    const app = useAppStore();
    const formStore = useFormStore();
    if (packImporting.value) {
      app.showToast("已有导入任务正在进行中，请稍候…", "warn");
      return false;
    }
    const lower = (file.name || "").toLowerCase();
    if (!lower.endsWith(".zip") && !lower.endsWith(".yotta-workflow") && !lower.endsWith(".ynp")) {
      app.showToast("仅支持导入 .zip 游戏整合包、.yotta-workflow 或 .ynp 文件", "warn");
      return false;
    }
    packImporting.value = true;
    app.showToast(
      `正在导入 ${file.name}…${lower.endsWith(".zip") || lower.endsWith(".ynp") ? "（含插件时将自动重载引擎）" : ""}`,
    );
    try {
      await flushSave();
      const data = await transport.importPack(file, activeGame.value?.id || "");
      if (data.snapshot) {
        if (data.gameId) data.snapshot.state.activeGame = data.gameId;
        applyAuthoritativeSnapshot(data.snapshot, true);
      }
      if (data.pluginsImported.length > 0) {
        formStore.invalidatePluginPanels();
      }
      void refreshYottaCatalog();
      const parts: string[] = [];
      if (data.pluginsImported.length) {
        parts.push(`${data.pluginsImported.length} 个插件${data.restartedEngine ? "（引擎已自动生效）" : ""}`);
      }
      if (data.workflowsImported.length) {
        parts.push(`${data.workflowsImported.length} 条工作流`);
      }
      const tagNote = data.gameName
        ? data.createdGame
          ? `，已自动创建「${data.gameName}」`
          : `，已挂载至「${data.gameName}」`
        : "";
      app.showToast(`导入成功：${parts.join("、") || file.name}${tagNote}`);
      if (data.warnings?.length) {
        app.showToast(data.warnings[0]!, "warn");
      }
      return true;
    } catch (err) {
      app.showToast(`导入失败：${err instanceof Error ? err.message : String(err)}`, "error");
      return false;
    } finally {
      packImporting.value = false;
    }
  }

  /* ==================== Polling Loop ==================== */
  async function pollOnce() {
    if (pollInFlight) return;
    pollInFlight = true;
    const reqSeq = ++stateSeq;
    const app = useAppStore();
    const formStore = useFormStore();
    try {
      const fresh = await transport.getSnapshot();
      consoleOffline.value = false;
      // Discard stale poll if a mutation/newer poll happened while in-flight
      if (reqSeq < stateSeq) return;

      const isInitial = !snapshot.value;
      const justConnected = !wasEngineConnected && !!fresh.status.engineHubConnected;
      wasEngineConnected = !!fresh.status.engineHubConnected;

      if (isInitial) {
        applyAuthoritativeSnapshot(fresh, true);
        if (wasEngineConnected) {
          void formStore.ensurePluginCatalogLoaded();
          void refreshTargets(true);
        }
      } else {
        applyAuthoritativeSnapshot(fresh, false);
        if (justConnected) {
          formStore.retryErroredFormsOnReconnect();
          void formStore.ensurePluginCatalogLoaded();
          void refreshTargets(true);
        }
      }

      if (app.activeModal === "settings" || !fresh.status.engineHubConnected || !engineInfo.value) {
        await refreshEngineStatus();
      }
    } catch {
      consoleOffline.value = true;
    } finally {
      pollInFlight = false;
    }
  }

  function startPolling() {
    void pollOnce();
    void refreshYottaCatalog();
    if (!pollTimer) {
      pollTimer = window.setInterval(() => void pollOnce(), 1000);
    }
    if (!catalogTimer) {
      catalogTimer = window.setInterval(() => void refreshYottaCatalog(), 15000);
    }
  }

  function stopPolling() {
    if (pollTimer) {
      window.clearInterval(pollTimer);
      pollTimer = 0;
    }
    if (catalogTimer) {
      window.clearInterval(catalogTimer);
      catalogTimer = 0;
    }
  }

  function clearUnreadErrors() {
    unreadErrors.value = 0;
  }

  return {
    snapshot,
    consoleOffline,
    engineInfo,
    yottaCatalog,
    targetsCache,
    selectedTaskId,
    inspectorMode,
    actionBusy,
    packImporting,
    unreadErrors,
    schemaMap,
    games,
    activeGame,
    queueTasks,
    daemonTasks,
    selectedTask,
    activeRunningTask,
    activeGameWorkflowIds,
    getWorkflowMeta,
    applyAuthoritativeSnapshot,
    scheduleSave,
    flushSave,
    selectGame,
    selectTask,
    selectPluginPanel,
    upsertGameSpace,
    deleteGameSpace,
    toggleTaskEnabled,
    toggleAllQueueTasks,
    reorderQueueTask,
    removeTaskFromQueue,
    mountWorkflows,
    startAll,
    startSingle,
    toggleDaemon,
    stopRun,
    clearLogs,
    exportLogs,
    refreshEngineStatus,
    retryEngine,
    openYottaEditor,
    saveEngineSettings,
    refreshYottaCatalog,
    refreshTargets,
    importPackFile,
    pollOnce,
    startPolling,
    stopPolling,
    clearUnreadErrors,
  };
});
