import { TransportError, type AstralTransport } from "./transport";
import type {
  BindTargetResponse,
  ChannelTestResult,
  ConsoleSnapshot,
  EngineSettings,
  EngineStatus,
  GlobalConfig,
  HealthInfo,
  MarketAccountInfo,
  MarketCatalogResponse,
  MarketCustomSource,
  MarketDeviceFlowPoll,
  MarketDeviceFlowStart,
  MarketJob,
  MarketPackageInspectResult,
  MarketPlan,
  MarketPublishJob,
  MarketPublishRequest,
  NotificationConfig,
  NotificationsResponse,
  PackImportResult,
  PersistedState,
  PluginPanelSnapshot,
  PluginPanelsCatalog,
  SaveDesktopTargetRequest,
  SaveDesktopTargetResponse,
  UpdaterConfig,
  UpdaterStatus,
  WorkflowParametersResponse,
  YottaCatalogResponse,
  YottaTargetsResponse,
  YottaWindowsResponse,
} from "./types";

interface RequestOpts {
  method?: string;
  body?: unknown;
  timeoutMs?: number;
  formData?: FormData;
}

function normalizeSnapshot(raw: ConsoleSnapshot): ConsoleSnapshot {
  const state = raw.state ?? { activeGame: "", games: [], tasks: [], global: {} as PersistedState["global"] };
  const games = Array.isArray(state.games)
    ? state.games.map((g) => ({
        ...g,
        tasks: Array.isArray(g.tasks)
          ? g.tasks.map((t) => ({ ...t, params: t.params && typeof t.params === "object" ? t.params : {} }))
          : [],
      }))
    : [];
  const status = raw.status ?? ({} as ConsoleSnapshot["status"]);
  return {
    schemas: Array.isArray(raw.schemas) ? raw.schemas : [],
    state: {
      ...state,
      games,
      tasks: Array.isArray(state.tasks) ? state.tasks : [],
    },
    status: {
      ...status,
      queuedTaskIds: Array.isArray(status.queuedTaskIds) ? status.queuedTaskIds : [],
      taskStatuses: status.taskStatuses && typeof status.taskStatuses === "object" ? status.taskStatuses : {},
    },
    logs: Array.isArray(raw.logs) ? raw.logs : [],
  };
}

function normalizeMarketCatalog(raw: MarketCatalogResponse): MarketCatalogResponse {
  return {
    ...raw,
    sources: Array.isArray(raw.sources) ? raw.sources : [],
    entries: Array.isArray(raw.entries) ? raw.entries : [],
    activeJob: raw.activeJob
      ? {
          ...raw.activeJob,
          warnings: Array.isArray(raw.activeJob.warnings) ? raw.activeJob.warnings : [],
          snapshot: raw.activeJob.snapshot ? normalizeSnapshot(raw.activeJob.snapshot) : undefined,
        }
      : null,
  };
}

export class HttpTransport implements AstralTransport {
  private async requestJSON<T>(path: string, opts: RequestOpts = {}): Promise<T> {
    const controller = new AbortController();
    const timeoutMs = opts.timeoutMs ?? 15000;
    const timer = timeoutMs > 0 ? window.setTimeout(() => controller.abort(), timeoutMs) : 0;

    try {
      const headers: Record<string, string> = {};
      let body: BodyInit | undefined;

      if (opts.formData) {
        body = opts.formData;
      } else if (opts.body !== undefined) {
        headers["Content-Type"] = "application/json";
        body = JSON.stringify(opts.body);
      }

      const res = await fetch(path, {
        method: opts.method ?? "GET",
        headers,
        body,
        cache: "no-store",
        signal: controller.signal,
      });

      const contentType = res.headers.get("content-type") || "";
      let data: unknown = null;
      if (contentType.includes("application/json")) {
        data = await res.json().catch(() => null);
      } else {
        const text = await res.text().catch(() => "");
        if (text) {
          try {
            data = JSON.parse(text);
          } catch {
            data = text;
          }
        }
      }

      if (!res.ok) {
        const errMsg =
          (data && typeof data === "object" && "error" in data && typeof (data as { error?: unknown }).error === "string"
            ? (data as { error: string }).error
            : typeof data === "string" && data.trim()
              ? data.trim()
              : `HTTP ${res.status}`);
        throw new TransportError(errMsg, res.status, data);
      }

      return data as T;
    } catch (err) {
      if (err instanceof TransportError) throw err;
      if (err instanceof DOMException && err.name === "AbortError") {
        throw new TransportError("请求超时，请检查本地控台或网络连接", 0);
      }
      throw new TransportError(err instanceof Error ? err.message : "网络请求失败", 0);
    } finally {
      if (timer) window.clearTimeout(timer);
    }
  }

  getHealth(): Promise<HealthInfo> {
    return this.requestJSON<HealthInfo>("/health", { timeoutMs: 5000 });
  }

  async getSnapshot(): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/snapshot", { timeoutMs: 6000 });
    return normalizeSnapshot(raw);
  }

  async saveState(state: PersistedState): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/state", {
      method: "POST",
      body: state,
      timeoutMs: 10000,
    });
    return normalizeSnapshot(raw);
  }

  async startAll(): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/start-all", {
      method: "POST",
      body: {},
      timeoutMs: 12000,
    });
    return normalizeSnapshot(raw);
  }

  async startSingle(taskId: string): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/start-single", {
      method: "POST",
      body: { taskId },
      timeoutMs: 12000,
    });
    return normalizeSnapshot(raw);
  }

  async toggleDaemon(taskId: string, enabled: boolean): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/daemon/toggle", {
      method: "POST",
      body: { taskId, enabled },
      timeoutMs: 12000,
    });
    return normalizeSnapshot(raw);
  }

  async stopRun(): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/stop", {
      method: "POST",
      body: {},
      timeoutMs: 10000,
    });
    return normalizeSnapshot(raw);
  }

  async clearLogs(): Promise<ConsoleSnapshot> {
    const raw = await this.requestJSON<ConsoleSnapshot>("/api/console/clear-logs", {
      method: "POST",
      body: {},
      timeoutMs: 8000,
    });
    return normalizeSnapshot(raw);
  }

  async exportLogs(): Promise<{ blob: Blob; filename: string }> {
    const res = await fetch("/api/console/logs/export", { cache: "no-store" });
    if (!res.ok) {
      throw new TransportError(`导出失败 (HTTP ${res.status})`, res.status);
    }
    const blob = await res.blob();
    const cd = res.headers.get("Content-Disposition") || "";
    const match = cd.match(/filename="([^"]+)"/);
    const filename =
      match?.[1] || `astralhub-diag-${new Date().toISOString().replace(/[:.T-]/g, "").slice(0, 14)}.log`;
    return { blob, filename };
  }

  patchWuWaConfig(cfg: Partial<GlobalConfig>): Promise<GlobalConfig> {
    return this.requestJSON<GlobalConfig>("/api/console/wuwa/config", {
      method: "PATCH",
      body: cfg,
      timeoutMs: 8000,
    });
  }

  getEngineStatus(): Promise<EngineStatus> {
    return this.requestJSON<EngineStatus>("/api/console/engine", { timeoutMs: 6000 });
  }

  retryEngine(): Promise<{ ok: boolean }> {
    return this.requestJSON<{ ok: boolean }>("/api/console/engine/retry", {
      method: "POST",
      timeoutMs: 8000,
    });
  }

  openYottaEditor(): Promise<{ ok: boolean; message?: string }> {
    return this.requestJSON<{ ok: boolean; message?: string }>("/api/console/engine/open-editor", {
      method: "POST",
      timeoutMs: 15000,
    });
  }

  saveEngineSettings(settings: EngineSettings): Promise<{ ok: boolean }> {
    return this.requestJSON<{ ok: boolean }>("/api/console/engine/settings", {
      method: "POST",
      body: settings,
      timeoutMs: 10000,
    });
  }

  async getYottaCatalog(): Promise<YottaCatalogResponse> {
    const raw = await this.requestJSON<YottaCatalogResponse>("/api/console/yotta/catalog", { timeoutMs: 8000 });
    return {
      connected: !!raw.connected,
      workflows: Array.isArray(raw.workflows) ? raw.workflows : [],
      plugins: Array.isArray(raw.plugins) ? raw.plugins : [],
    };
  }

  async getWorkflowParameters(workflowId: string): Promise<WorkflowParametersResponse> {
    const raw = await this.requestJSON<WorkflowParametersResponse>(
      `/api/console/yotta/workflows/${encodeURIComponent(workflowId)}/parameters`,
      { timeoutMs: 10000 },
    );
    return {
      revision: raw.revision ?? 0,
      variables: Array.isArray(raw.variables) ? raw.variables : [],
      blocks: Array.isArray(raw.blocks) ? raw.blocks : [],
      targets: Array.isArray(raw.targets) ? raw.targets : [],
      values: raw.values && typeof raw.values === "object" ? raw.values : {},
    };
  }

  async patchWorkflowParameters(
    workflowId: string,
    payload: { revision: number; values: Record<string, unknown> },
  ): Promise<WorkflowParametersResponse> {
    const raw = await this.requestJSON<WorkflowParametersResponse>(
      `/api/console/yotta/workflows/${encodeURIComponent(workflowId)}/parameters`,
      { method: "PATCH", body: payload, timeoutMs: 10000 },
    );
    return {
      revision: raw.revision ?? 0,
      variables: Array.isArray(raw.variables) ? raw.variables : [],
      blocks: Array.isArray(raw.blocks) ? raw.blocks : [],
      targets: Array.isArray(raw.targets) ? raw.targets : [],
      values: raw.values && typeof raw.values === "object" ? raw.values : {},
    };
  }

  async getPluginPanels(): Promise<PluginPanelsCatalog> {
    const raw = await this.requestJSON<PluginPanelsCatalog>("/api/console/yotta/plugin-panels", { timeoutMs: 8000 });
    return {
      panels: Array.isArray(raw.panels) ? raw.panels : [],
      messages: raw.messages,
    };
  }

  getPluginPanelSnapshot(panelId: string): Promise<PluginPanelSnapshot> {
    return this.requestJSON<PluginPanelSnapshot>(
      `/api/console/yotta/plugin-panels/${encodeURIComponent(panelId)}`,
      { timeoutMs: 15000 },
    );
  }

  sendPluginPanelEvent(
    panelId: string,
    payload: {
      sessionId: string;
      eventId: string;
      componentId: string;
      name: string;
      revision: number;
      value: unknown;
    },
  ): Promise<{ snapshot: PluginPanelSnapshot }> {
    return this.requestJSON<{ snapshot: PluginPanelSnapshot }>(
      `/api/console/yotta/plugin-panels/${encodeURIComponent(panelId)}/events`,
      { method: "POST", body: payload, timeoutMs: 10000 },
    );
  }

  async getTargets(): Promise<YottaTargetsResponse> {
    const raw = await this.requestJSON<YottaTargetsResponse>("/api/console/yotta/targets", { timeoutMs: 8000 });
    return {
      targets: Array.isArray(raw.targets) ? raw.targets : [],
      applications: Array.isArray(raw.applications) ? raw.applications : [],
    };
  }

  async scanWindows(): Promise<YottaWindowsResponse> {
    const raw = await this.requestJSON<YottaWindowsResponse>("/api/console/yotta/windows", { timeoutMs: 8000 });
    return {
      windows: Array.isArray(raw.windows) ? raw.windows : [],
    };
  }

  bindTargetToWorkflows(workflowIds: string[], targetSlot: string): Promise<BindTargetResponse> {
    return this.requestJSON<BindTargetResponse>("/api/console/yotta/workflows/bind-target", {
      method: "POST",
      body: { workflowIds, targetSlot },
      timeoutMs: 20000,
    });
  }

  saveDesktopTarget(payload: SaveDesktopTargetRequest): Promise<SaveDesktopTargetResponse> {
    return this.requestJSON<SaveDesktopTargetResponse>("/api/console/yotta/targets/desktop-window", {
      method: "POST",
      body: payload,
      timeoutMs: 60000,
    });
  }

  deleteTarget(slot: string): Promise<{ ok: boolean; restartedEngine?: boolean; warning?: string }> {
    return this.requestJSON<{ ok: boolean; restartedEngine?: boolean; warning?: string }>(
      `/api/console/yotta/targets/${encodeURIComponent(slot)}`,
      { method: "DELETE", timeoutMs: 60000 },
    );
  }

  async importPack(file: File, targetGameId?: string): Promise<PackImportResult> {
    const fd = new FormData();
    fd.append("file", file);
    if (targetGameId) fd.append("targetGameId", targetGameId);
    const raw = await this.requestJSON<PackImportResult>("/api/console/import-pack", {
      method: "POST",
      formData: fd,
      timeoutMs: 120000,
    });
    return {
      ...raw,
      pluginsImported: Array.isArray(raw.pluginsImported) ? raw.pluginsImported : [],
      workflowsImported: Array.isArray(raw.workflowsImported) ? raw.workflowsImported : [],
      warnings: Array.isArray(raw.warnings) ? raw.warnings : [],
      snapshot: normalizeSnapshot(raw.snapshot),
    };
  }

  getUpdaterStatus(): Promise<UpdaterStatus> {
    return this.requestJSON<UpdaterStatus>("/api/console/updater/status", { timeoutMs: 8000 });
  }

  saveUpdaterConfig(cfg: UpdaterConfig): Promise<UpdaterStatus> {
    return this.requestJSON<UpdaterStatus>("/api/console/updater/config", {
      method: "POST",
      body: cfg,
      timeoutMs: 10000,
    });
  }

  checkForUpdates(): Promise<UpdaterStatus> {
    return this.requestJSON<UpdaterStatus>("/api/console/updater/check", {
      method: "POST",
      timeoutMs: 25000,
    });
  }

  downloadUpdate(): Promise<UpdaterStatus> {
    return this.requestJSON<UpdaterStatus>("/api/console/updater/download", {
      method: "POST",
      timeoutMs: 15000,
    });
  }

  installUpdate(): Promise<{ ok: boolean; message?: string }> {
    return this.requestJSON<{ ok: boolean; message?: string }>("/api/console/updater/install", {
      method: "POST",
      timeoutMs: 15000,
    });
  }

  getNotifications(): Promise<NotificationsResponse> {
    return this.requestJSON<NotificationsResponse>("/api/console/notifications", { timeoutMs: 8000 });
  }

  saveNotifications(cfg: NotificationConfig): Promise<NotificationsResponse> {
    return this.requestJSON<NotificationsResponse>("/api/console/notifications", {
      method: "POST",
      body: cfg,
      timeoutMs: 10000,
    });
  }

  testNotifications(channel: string, config: NotificationConfig): Promise<{ results: ChannelTestResult[] }> {
    return this.requestJSON<{ results: ChannelTestResult[] }>("/api/console/notifications/test", {
      method: "POST",
      body: { channel, config },
      timeoutMs: 20000,
    });
  }

  async getMarketCatalog(refresh = false): Promise<MarketCatalogResponse> {
    const q = refresh ? "?refresh=1" : "";
    const raw = await this.requestJSON<MarketCatalogResponse>(`/api/console/market/catalog${q}`, {
      timeoutMs: 30000,
    });
    return normalizeMarketCatalog(raw);
  }

  planMarketInstall(sourceId: string, entryId: string, targetGameId = ""): Promise<MarketPlan> {
    return this.requestJSON<MarketPlan>("/api/console/market/plan", {
      method: "POST",
      body: { sourceId, entryId, targetGameId },
      timeoutMs: 25000,
    });
  }

  startMarketInstall(payload: {
    sourceId: string;
    entryId: string;
    targetGameId?: string;
    planId?: string;
    confirmThirdPartyExec?: boolean;
  }): Promise<MarketJob> {
    return this.requestJSON<MarketJob>("/api/console/market/install", {
      method: "POST",
      body: {
        sourceId: payload.sourceId,
        entryId: payload.entryId,
        targetGameId: payload.targetGameId ?? "",
        planId: payload.planId ?? "",
        confirmThirdPartyExec: !!payload.confirmThirdPartyExec,
      },
      timeoutMs: 25000,
    });
  }

  getLatestMarketJob(): Promise<{ job: MarketJob | null }> {
    return this.requestJSON<{ job: MarketJob | null }>("/api/console/market/job", { timeoutMs: 8000 });
  }

  async getMarketJob(jobId: string): Promise<MarketJob> {
    const raw = await this.requestJSON<MarketJob>(
      `/api/console/market/jobs/${encodeURIComponent(jobId)}`,
      { timeoutMs: 8000 },
    );
    return {
      ...raw,
      warnings: Array.isArray(raw.warnings) ? raw.warnings : [],
      snapshot: raw.snapshot ? normalizeSnapshot(raw.snapshot) : undefined,
    };
  }

  async getMarketSources(): Promise<{ sources: MarketCustomSource[]; officialMirror: string }> {
    const raw = await this.requestJSON<{ sources: MarketCustomSource[]; officialMirror: string }>(
      "/api/console/market/sources",
      { timeoutMs: 8000 },
    );
    return {
      sources: Array.isArray(raw.sources) ? raw.sources : [],
      officialMirror: raw.officialMirror || "cnb",
    };
  }

  saveMarketMirror(officialMirror: string): Promise<{ ok: boolean; officialMirror: string }> {
    return this.requestJSON<{ ok: boolean; officialMirror: string }>("/api/console/market/config", {
      method: "POST",
      body: { officialMirror },
      timeoutMs: 10000,
    });
  }

  addMarketSource(
    name: string,
    url: string,
  ): Promise<{ source: MarketCustomSource; sources: MarketCustomSource[] }> {
    return this.requestJSON<{ source: MarketCustomSource; sources: MarketCustomSource[] }>(
      "/api/console/market/sources",
      { method: "POST", body: { name, url }, timeoutMs: 25000 },
    );
  }

  deleteMarketSource(id: string): Promise<{ ok: boolean; sources: MarketCustomSource[] }> {
    return this.requestJSON<{ ok: boolean; sources: MarketCustomSource[] }>(
      `/api/console/market/sources/${encodeURIComponent(id)}`,
      { method: "DELETE", timeoutMs: 15000 },
    );
  }

  getMarketAccount(): Promise<MarketAccountInfo> {
    return this.requestJSON<MarketAccountInfo>("/api/console/market/account", { timeoutMs: 8000 });
  }

  getMarketAvatarUrl(login: string): string {
    return `/api/console/market/account/avatar?u=${encodeURIComponent(login || "")}`;
  }

  loginMarketToken(token: string): Promise<MarketAccountInfo> {
    return this.requestJSON<MarketAccountInfo>("/api/console/market/account/login-token", {
      method: "POST",
      body: { token },
      timeoutMs: 25000,
    });
  }

  loginMarketGHCLI(): Promise<MarketAccountInfo> {
    return this.requestJSON<MarketAccountInfo>("/api/console/market/account/login-gh-cli", {
      method: "POST",
      body: {},
      timeoutMs: 25000,
    });
  }

  startMarketDeviceFlow(): Promise<MarketDeviceFlowStart> {
    return this.requestJSON<MarketDeviceFlowStart>("/api/console/market/account/device/start", {
      method: "POST",
      body: {},
      timeoutMs: 25000,
    });
  }

  pollMarketDeviceFlow(): Promise<MarketDeviceFlowPoll> {
    return this.requestJSON<MarketDeviceFlowPoll>("/api/console/market/account/device/poll", {
      method: "POST",
      body: {},
      timeoutMs: 25000,
    });
  }

  logoutMarketAccount(): Promise<MarketAccountInfo> {
    return this.requestJSON<MarketAccountInfo>("/api/console/market/account/logout", {
      method: "POST",
      body: {},
      timeoutMs: 10000,
    });
  }

  inspectPublishPackage(file: File): Promise<MarketPackageInspectResult> {
    const fd = new FormData();
    fd.append("file", file);
    return this.requestJSON<MarketPackageInspectResult>("/api/console/market/publish/inspect", {
      method: "POST",
      formData: fd,
      timeoutMs: 90000,
    });
  }

  startMarketPublish(req: MarketPublishRequest): Promise<MarketPublishJob> {
    return this.requestJSON<MarketPublishJob>("/api/console/market/publish", {
      method: "POST",
      body: req,
      timeoutMs: 30000,
    });
  }

  getMarketPublishJob(jobId: string): Promise<MarketPublishJob> {
    return this.requestJSON<MarketPublishJob>(
      `/api/console/market/publish/jobs/${encodeURIComponent(jobId)}`,
      { timeoutMs: 10000 },
    );
  }
}
