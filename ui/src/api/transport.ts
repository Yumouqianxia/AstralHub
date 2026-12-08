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

export class TransportError extends Error {
  readonly status: number;
  readonly data: unknown;

  constructor(message: string, status: number, data?: unknown) {
    super(message);
    this.name = "TransportError";
    this.status = status;
    this.data = data;
  }
}

/**
 * AstralHub backend transport abstraction.
 * - v1.1: HttpTransport talking to local Go console sidecar (/api/console/*).
 * - v2.0: Swap implementation to TauriTransport (Rust invoke + listen).
 */
export interface AstralTransport {
  getHealth(): Promise<HealthInfo>;

  // Console core
  getSnapshot(): Promise<ConsoleSnapshot>;
  saveState(state: PersistedState): Promise<ConsoleSnapshot>;
  startAll(): Promise<ConsoleSnapshot>;
  startSingle(taskId: string): Promise<ConsoleSnapshot>;
  toggleDaemon(taskId: string, enabled: boolean): Promise<ConsoleSnapshot>;
  stopRun(): Promise<ConsoleSnapshot>;
  clearLogs(): Promise<ConsoleSnapshot>;
  exportLogs(): Promise<{ blob: Blob; filename: string }>;
  patchWuWaConfig(cfg: Partial<GlobalConfig>): Promise<GlobalConfig>;

  // Engine
  getEngineStatus(): Promise<EngineStatus>;
  retryEngine(): Promise<{ ok: boolean }>;
  openYottaEditor(): Promise<{ ok: boolean; message?: string }>;
  saveEngineSettings(settings: EngineSettings): Promise<{ ok: boolean }>;

  // Yotta catalog, workflow params, plugin panels, targets, pack import
  getYottaCatalog(): Promise<YottaCatalogResponse>;
  getWorkflowParameters(workflowId: string): Promise<WorkflowParametersResponse>;
  patchWorkflowParameters(
    workflowId: string,
    payload: { revision: number; values: Record<string, unknown> },
  ): Promise<WorkflowParametersResponse>;
  getPluginPanels(): Promise<PluginPanelsCatalog>;
  getPluginPanelSnapshot(panelId: string): Promise<PluginPanelSnapshot>;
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
  ): Promise<{ snapshot: PluginPanelSnapshot }>;
  getTargets(): Promise<YottaTargetsResponse>;
  scanWindows(): Promise<YottaWindowsResponse>;
  bindTargetToWorkflows(workflowIds: string[], targetSlot: string): Promise<BindTargetResponse>;
  saveDesktopTarget(payload: SaveDesktopTargetRequest): Promise<SaveDesktopTargetResponse>;
  deleteTarget(slot: string): Promise<{ ok: boolean; restartedEngine?: boolean; warning?: string }>;
  importPack(file: File, targetGameId?: string): Promise<PackImportResult>;

  // Updater
  getUpdaterStatus(): Promise<UpdaterStatus>;
  saveUpdaterConfig(cfg: UpdaterConfig): Promise<UpdaterStatus>;
  checkForUpdates(): Promise<UpdaterStatus>;
  downloadUpdate(): Promise<UpdaterStatus>;
  installUpdate(): Promise<{ ok: boolean; message?: string }>;

  // Notifications
  getNotifications(): Promise<NotificationsResponse>;
  saveNotifications(cfg: NotificationConfig): Promise<NotificationsResponse>;
  testNotifications(channel: string, config: NotificationConfig): Promise<{ results: ChannelTestResult[] }>;

  // Extension Market
  getMarketCatalog(refresh?: boolean): Promise<MarketCatalogResponse>;
  planMarketInstall(sourceId: string, entryId: string, targetGameId?: string): Promise<MarketPlan>;
  startMarketInstall(payload: {
    sourceId: string;
    entryId: string;
    targetGameId?: string;
    planId?: string;
    confirmThirdPartyExec?: boolean;
  }): Promise<MarketJob>;
  getLatestMarketJob(): Promise<{ job: MarketJob | null }>;
  getMarketJob(jobId: string): Promise<MarketJob>;
  getMarketSources(): Promise<{ sources: MarketCustomSource[]; officialMirror: string }>;
  saveMarketMirror(officialMirror: string): Promise<{ ok: boolean; officialMirror: string }>;
  addMarketSource(name: string, url: string): Promise<{ source: MarketCustomSource; sources: MarketCustomSource[] }>;
  deleteMarketSource(id: string): Promise<{ ok: boolean; sources: MarketCustomSource[] }>;

  // Market Account & Publish
  getMarketAccount(): Promise<MarketAccountInfo>;
  getMarketAvatarUrl(login: string): string;
  loginMarketToken(token: string): Promise<MarketAccountInfo>;
  loginMarketGHCLI(): Promise<MarketAccountInfo>;
  startMarketDeviceFlow(): Promise<MarketDeviceFlowStart>;
  pollMarketDeviceFlow(): Promise<MarketDeviceFlowPoll>;
  logoutMarketAccount(): Promise<MarketAccountInfo>;
  inspectPublishPackage(file: File): Promise<MarketPackageInspectResult>;
  startMarketPublish(req: MarketPublishRequest): Promise<MarketPublishJob>;
  getMarketPublishJob(jobId: string): Promise<MarketPublishJob>;
}
