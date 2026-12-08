import { reactive, ref } from "vue";
import { defineStore } from "pinia";
import {
  TransportError,
  transport,
  type PluginPanelComponent,
  type PluginPanelDef,
  type PluginPanelSnapshot,
  type PluginPanelsCatalog,
  type WorkflowParametersResponse,
  type WorkflowVariable,
} from "../api";
import { useAppStore } from "./useAppStore";

export interface WorkflowFormState {
  loading: boolean;
  saving: boolean;
  data: WorkflowParametersResponse | null;
  draft: Record<string, unknown>;
  draftEpochs: Record<string, number>;
  invalid: string[];
  conflict: boolean;
  error: string;
}

export function equivalentValue(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

export const useFormStore = defineStore("form", () => {
  const workflowForms = reactive<Record<string, WorkflowFormState>>({});
  const saveTimers = new Map<string, number>();
  const savePromises = new Map<string, Promise<void>>();
  let globalDraftSeq = 0;

  const pluginCatalog = ref<PluginPanelsCatalog | null>(null);
  const selectedPluginPanelId = ref<string>("");
  const pluginSnapshot = ref<PluginPanelSnapshot | null>(null);
  const pluginLoading = ref(false);
  const pluginSaving = ref(false);
  const pluginError = ref("");

  function ensureForm(id: string): WorkflowFormState {
    if (!workflowForms[id]) {
      workflowForms[id] = {
        loading: false,
        saving: false,
        data: null,
        draft: {},
        draftEpochs: {},
        invalid: [],
        conflict: false,
        error: "",
      };
    }
    return workflowForms[id]!;
  }

  async function refreshWorkflowForm(id: string, clearDraftsOnSuccess = false): Promise<WorkflowFormState> {
    const form = ensureForm(id);
    form.loading = true;
    form.error = "";
    try {
      const data = await transport.getWorkflowParameters(id);
      form.data = data;
      // Only lift 409 conflict freeze after GET succeeds!
      form.conflict = false;
      if (clearDraftsOnSuccess) {
        form.draft = {};
        form.draftEpochs = {};
        form.invalid = [];
      } else {
        const validKeys = new Set<string>([
          ...(data.variables || []).map((v) => v.parameter.id),
          ...(data.targets || []).map((t) => `@target/${t.id}`),
        ]);
        for (const key of Object.keys(form.draft)) {
          if (!validKeys.has(key)) {
            delete form.draft[key];
            delete form.draftEpochs[key];
          }
        }
      }
    } catch (err) {
      form.error = err instanceof Error ? err.message : String(err);
    } finally {
      form.loading = false;
    }
    return form;
  }

  function getParameterValue(form: WorkflowFormState, variable: WorkflowVariable): unknown {
    const pid = variable.parameter.id;
    if (Object.hasOwn(form.draft, pid)) return form.draft[pid];
    if (form.data && Object.hasOwn(form.data.values || {}, pid)) return form.data.values[pid];
    return variable.default;
  }

  function markInvalid(id: string, key: string) {
    const form = ensureForm(id);
    if (!form.invalid.includes(key)) form.invalid.push(key);
  }

  function clearInvalid(id: string, key: string) {
    const form = ensureForm(id);
    form.invalid = form.invalid.filter((k) => k !== key);
  }

  function scheduleWorkflowSave(id: string, delayMs = 360) {
    const app = useAppStore();
    const form = workflowForms[id];
    if (!form || form.conflict) return;
    const existing = saveTimers.get(id);
    if (existing) {
      window.clearTimeout(existing);
      saveTimers.delete(id);
    }
    if (Object.keys(form.draft).length === 0) {
      app.setSaveState("saved");
      return;
    }
    app.setSaveState("saving");
    const t = window.setTimeout(() => {
      saveTimers.delete(id);
      void saveWorkflowParametersOnce(id).catch((err) => {
        app.showToast(`保存参数失败：${err instanceof Error ? err.message : String(err)}`, "error");
      });
    }, delayMs);
    saveTimers.set(id, t);
  }

  function commitWorkflowDraft(
    id: string,
    variable: WorkflowVariable,
    newValue: unknown,
    opts: { immediate?: boolean } = {},
  ) {
    const form = ensureForm(id);
    if (!form.data || form.conflict) return;
    const pid = variable.parameter.id;
    clearInvalid(id, pid);
    const saved = Object.hasOwn(form.data.values || {}, pid) ? form.data.values[pid] : variable.default;
    // Codex P1 #2: While a PATCH is in-flight, NEVER clear draft against the pre-PATCH baseline
    // (protects A -> B -> A race while B is in-flight).
    if (!form.saving && equivalentValue(saved, newValue)) {
      delete form.draft[pid];
      delete form.draftEpochs[pid];
    } else {
      form.draft[pid] = newValue;
      form.draftEpochs[pid] = ++globalDraftSeq;
    }
    scheduleWorkflowSave(id, opts.immediate ? 140 : 360);
  }

  async function saveWorkflowParametersOnce(id: string): Promise<void> {
    const app = useAppStore();
    const form = workflowForms[id];
    if (!form || !form.data) return;
    const timer = saveTimers.get(id);
    if (timer) {
      window.clearTimeout(timer);
      saveTimers.delete(id);
    }
    if (savePromises.has(id)) {
      return savePromises.get(id)!;
    }
    if (form.invalid.length > 0) {
      throw new Error("请先修正无效的任务参数。");
    }
    if (form.conflict) {
      throw new Error("任务参数已在别处更新，请先重新读取。");
    }
    const entries = Object.entries(form.draft);
    if (entries.length === 0) return;

    const revision = form.data.revision;
    const values = Object.fromEntries(entries);
    const sentEpochs: Record<string, number> = {};
    for (const [k] of entries) {
      sentEpochs[k] = form.draftEpochs[k] ?? 0;
    }

    form.saving = true;
    app.setSaveState("saving");

    const promise = transport
      .patchWorkflowParameters(id, { revision, values })
      .then((data) => {
        form.data = data;
        for (const key of Object.keys(values)) {
          if ((form.draftEpochs[key] ?? 0) === sentEpochs[key]) {
            delete form.draft[key];
            delete form.draftEpochs[key];
          }
        }
        form.error = "";
        form.conflict = false;
        if (Object.keys(form.draft).length === 0) {
          app.setSaveState("saved");
        }
      })
      .catch((err) => {
        form.error = err instanceof Error ? err.message : String(err);
        if (err instanceof TransportError && err.status === 409) {
          form.conflict = true;
        }
        app.setSaveState("idle");
        throw err;
      })
      .finally(() => {
        form.saving = false;
        savePromises.delete(id);
        if (Object.keys(form.draft).length > 0 && !form.conflict && !form.error) {
          scheduleWorkflowSave(id, 160);
        }
      });

    savePromises.set(id, promise);
    return promise;
  }

  /**
   * Codex P1 #2: Loop until every dirty draft for the given workflowIds is flushed,
   * and fail closed if any drafts still remain after max passes.
   */
  async function flushWorkflowParameters(workflowIds: string[]): Promise<void> {
    const uniqueIds = [...new Set(workflowIds.filter(Boolean))];
    for (const id of uniqueIds) {
      const form = workflowForms[id];
      if (!form) continue;
      let guard = 0;
      while (guard < 8) {
        guard++;
        if (savePromises.has(id)) {
          await savePromises.get(id);
        }
        if (form.invalid.length > 0) {
          throw new Error("请先修正无效的任务参数。");
        }
        if (form.conflict) {
          throw new Error("任务参数已在引擎端更新，请先重新读取后再启动。");
        }
        if (Object.keys(form.draft).length === 0) {
          break;
        }
        await saveWorkflowParametersOnce(id);
      }
      if (Object.keys(form.draft).length > 0) {
        throw new Error("任务参数仍在持续修改中，请稍候片刻再启动。");
      }
    }
  }

  function clearAllWorkflowForms() {
    for (const timer of saveTimers.values()) {
      window.clearTimeout(timer);
    }
    saveTimers.clear();
    for (const key of Object.keys(workflowForms)) {
      delete workflowForms[key];
    }
  }

  function retryErroredFormsOnReconnect() {
    for (const [id, form] of Object.entries(workflowForms)) {
      if (!form.data) {
        delete workflowForms[id];
      }
    }
    if (!pluginSnapshot.value && pluginError.value) {
      pluginCatalog.value = null;
      pluginError.value = "";
    }
  }

  /* ==================== Plugin Panels ==================== */
  function localePanelLabel(key?: string): string {
    if (!key) return "";
    return (
      pluginCatalog.value?.messages?.zh?.[key] ||
      pluginCatalog.value?.messages?.en?.[key] ||
      key
    );
  }

  function activePluginPanel(): PluginPanelDef | undefined {
    return pluginCatalog.value?.panels?.find((p) => p.id === selectedPluginPanelId.value);
  }

  async function ensurePluginCatalogLoaded() {
    if (pluginCatalog.value || pluginLoading.value) return;
    try {
      const cat = await transport.getPluginPanels();
      pluginCatalog.value = cat;
      if (!activePluginPanel() && cat.panels.length > 0) {
        selectedPluginPanelId.value = cat.panels[0]!.id;
      }
    } catch {
      // wait until engine online
    }
  }

  async function refreshPluginSettings(panelId = "") {
    if (pluginLoading.value || pluginSaving.value) return;
    pluginLoading.value = true;
    pluginError.value = "";
    if (panelId) selectedPluginPanelId.value = panelId;
    try {
      if (!panelId || !pluginCatalog.value) {
        pluginCatalog.value = await transport.getPluginPanels();
      }
      const panels = pluginCatalog.value.panels || [];
      if (!activePluginPanel()) {
        selectedPluginPanelId.value = panels[0]?.id || "";
      }
      if (selectedPluginPanelId.value) {
        pluginSnapshot.value = await transport.getPluginPanelSnapshot(selectedPluginPanelId.value);
      } else {
        pluginSnapshot.value = null;
      }
    } catch (err) {
      pluginError.value = err instanceof Error ? err.message : String(err);
    } finally {
      pluginLoading.value = false;
    }
  }

  async function sendPluginSetting(component: PluginPanelComponent, value: unknown, toastMsg = "") {
    const app = useAppStore();
    if (pluginLoading.value || pluginSaving.value || !pluginSnapshot.value || !component.event) return;
    const id = selectedPluginPanelId.value;
    const snap = pluginSnapshot.value;
    pluginSaving.value = true;
    pluginError.value = "";
    app.setSaveState("saving");
    try {
      const eventId =
        typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
          ? crypto.randomUUID()
          : `ev-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
      const res = await transport.sendPluginPanelEvent(id, {
        sessionId: snap.sessionId,
        eventId,
        componentId: component.id,
        name: component.event,
        revision: snap.controlRevisions?.[component.id] ?? 0,
        value,
      });
      pluginSnapshot.value = res.snapshot;
      app.setSaveState("saved");
      if (toastMsg) app.showToast(toastMsg);
    } catch (err) {
      pluginError.value = err instanceof Error ? err.message : String(err);
      pluginSnapshot.value = null;
      app.setSaveState("idle");
      app.showToast(`保存失败：${pluginError.value}`, "error");
    } finally {
      pluginSaving.value = false;
    }
  }

  function invalidatePluginPanels() {
    pluginCatalog.value = null;
    pluginSnapshot.value = null;
  }

  return {
    workflowForms,
    pluginCatalog,
    selectedPluginPanelId,
    pluginSnapshot,
    pluginLoading,
    pluginSaving,
    pluginError,
    ensureForm,
    refreshWorkflowForm,
    getParameterValue,
    markInvalid,
    clearInvalid,
    commitWorkflowDraft,
    flushWorkflowParameters,
    clearAllWorkflowForms,
    retryErroredFormsOnReconnect,
    localePanelLabel,
    activePluginPanel,
    ensurePluginCatalogLoaded,
    refreshPluginSettings,
    sendPluginSetting,
    invalidatePluginPanels,
  };
});
