/* =====================================================================
 * AstralHub Shared API Types (aligned 1:1 with Go backend structs)
 * ===================================================================== */

export interface HealthInfo {
  status: string;
  service: string;
  version: string;
}

export interface OptionDef {
  value: unknown;
  label: string;
}

export interface VisibleRule {
  field: string;
  equals: unknown;
}

export interface FieldDef {
  key: string;
  label: string;
  description?: string;
  type: "boolean" | "select" | "integer" | "number" | "string" | string;
  default: unknown;
  min?: number;
  max?: number;
  step?: number;
  options?: OptionDef[];
  visibleWhen?: VisibleRule;
}

export interface TaskSchema {
  id: string;
  kind: string;
  title: string;
  subtitle: string;
  defaultOn: boolean;
  continuous?: boolean;
  fields: FieldDef[];
}

export interface GameSchema {
  id: string;
  name: string;
  badge: string;
  tasks: TaskSchema[];
}

export type TaskSource = "plugin" | "workflow";
export type TaskMode = "" | "queue" | "daemon";

export interface TaskState {
  id: string;
  source?: TaskSource | string;
  mode?: TaskMode | string;
  pluginTask?: string;
  workflowId?: string;
  title?: string;
  subtitle?: string;
  enabled: boolean;
  params: Record<string, unknown>;
}

export interface GameSpace {
  id: string;
  name: string;
  iconText?: string;
  iconImage?: string;
  subtitle?: string;
  defaultTargetSlot?: string;
  tasks: TaskState[];
}

export interface GlobalConfig {
  resonanceKey: string;
  echoKey: string;
  liberationKey: string;
  toolKey: string;
  guidebookKey: string;
  bagKey: string;
  dodgeKey: string;
  suomingDps: boolean;
  chisaDps: boolean;
  iunoC6: boolean;
  useLiberation: boolean;
  checkMonthlyCard: boolean;
  monthlyCardHour: number;
  maxReviveRetries: number;
  triggerAutoCombat: boolean;
  triggerAutoPick: boolean;
  triggerSkipDialog: boolean;
  triggerAutoLogin: boolean;
  triggerFastTravel: boolean;
}

export interface GlobalSettings extends GlobalConfig {
  teamOverride: string;
}

export interface PersistedState {
  activeGame: string;
  games: GameSpace[];
  tasks?: TaskState[];
  global: GlobalSettings;
}

export type TaskStatusValue =
  | "idle"
  | "queued"
  | "running"
  | "done"
  | "paused"
  | "error"
  | "stopped"
  | string;

export interface RuntimeStatus {
  engineConnected: boolean;
  dispatchConnected: boolean;
  companionVersion?: string;
  companionReady: boolean;
  engineHubConnected: boolean;
  running: boolean;
  stopRequested: boolean;
  activeGameId?: string;
  activeRunId?: string;
  activeTaskId?: string;
  activeStage?: string;
  activeDaemon: boolean;
  resumeDaemonId?: string;
  queuedTaskIds: string[];
  taskStatuses: Record<string, TaskStatusValue>;
  lastMessage?: string;
}

export interface LogEntry {
  id: number;
  time: string;
  level: "info" | "warn" | "error" | "debug" | string;
  text: string;
}

export interface ConsoleSnapshot {
  schemas: GameSchema[];
  state: PersistedState;
  status: RuntimeStatus;
  logs: LogEntry[];
}

/* ==================== Engine ==================== */
export interface EngineSettings {
  cliPath: string;
  dataRoot: string;
  dispatchId: string;
}

export interface EngineStatus {
  settings: EngineSettings;
  state: "online" | "connecting" | "editor" | "offline" | string;
  message?: string;
  owned: boolean;
  editorRunning: boolean;
  editorAvailable: boolean;
  resolvedCli?: string;
}

/* ==================== Yotta Catalog, Params, Panels, Targets ==================== */
export interface YottaWorkflowMeta {
  id: string;
  name: string;
  description?: string;
  tags?: string[];
  nodeCount?: number;
  revision?: number;
  createdAt?: string;
  updatedAt?: string;
}

export interface YottaPluginInfo {
  id: string;
  name?: string;
  version?: string;
  description?: string;
  enabled?: boolean;
  loaded?: boolean;
  restartRequired?: boolean;
}

export interface YottaCatalogResponse {
  connected: boolean;
  workflows: YottaWorkflowMeta[];
  plugins: YottaPluginInfo[];
}

export interface WorkflowParamVisibleWhen {
  parameterId: string;
  equals: unknown;
}

export interface WorkflowParamSpec {
  id: string;
  label?: string;
  description?: string;
  group?: string;
  order?: number;
  control?: "select" | "multiselect" | string;
  options?: OptionDef[];
  minimum?: number;
  maximum?: number;
  required?: boolean;
  visibleWhen?: WorkflowParamVisibleWhen;
}

export interface WorkflowVariable {
  type?: string;
  default?: unknown;
  parameter: WorkflowParamSpec;
}

export interface WorkflowParamBlock {
  kind?: "separator" | string;
  order?: number;
  label?: string;
  description?: string;
}

export interface WorkflowTargetRole {
  id: string;
  kind?: string;
  label?: string;
}

export interface WorkflowParametersResponse {
  revision: number;
  variables: WorkflowVariable[];
  blocks: WorkflowParamBlock[];
  targets: WorkflowTargetRole[];
  values: Record<string, unknown>;
}

export interface PluginPanelComponent {
  id: string;
  kind: "group" | "toggle" | "input" | "select" | "button" | string;
  titleKey?: string;
  field?: string;
  event?: string;
  options?: Array<{ value: unknown; labelKey?: string }>;
  children?: PluginPanelComponent[];
}

export interface PluginPanelDef {
  id: string;
  ownerName?: string;
  definition: {
    titleKey?: string;
    components: PluginPanelComponent[];
  };
}

export interface PluginPanelsCatalog {
  panels: PluginPanelDef[];
  messages?: {
    zh?: Record<string, string>;
    en?: Record<string, string>;
  };
}

export interface PluginPanelSnapshot {
  sessionId: string;
  status: string;
  values: Record<string, unknown>;
  controlRevisions?: Record<string, number>;
}

export interface YottaTargetProfile {
  windowTitle?: string;
  windowTitleMatch?: "exact" | "regex" | string;
  windowClass?: string;
  applicationSlot?: string;
  captureBackend?: "wgc" | "gdi" | string;
  inputBackend?: "postmessage" | "sendinput" | string;
}

export interface YottaTargetItem {
  slot: string;
  label?: string;
  targetKind?: string;
  profile?: string | YottaTargetProfile;
}

export interface YottaApplicationItem {
  slot: string;
  executable?: string;
}

export interface YottaTargetsResponse {
  targets: YottaTargetItem[];
  applications: YottaApplicationItem[];
}

export interface LiveDesktopWindow {
  title: string;
  processName?: string;
  className?: string;
  executable?: string;
  hwnd?: string | number;
  pid?: number;
}

export interface YottaWindowsResponse {
  windows: LiveDesktopWindow[];
}

export interface SaveDesktopTargetRequest {
  label: string;
  slot: string;
  windowTitle: string;
  windowTitleMatch: string;
  windowClass: string;
  executable: string;
  captureBackend: string;
  inputBackend: string;
  bindWorkflowIds: string[];
}

export interface SaveDesktopTargetResponse {
  ok: boolean;
  slot: string;
  restartedEngine: boolean;
  warning?: string;
  boundCount: number;
  bindFailures?: string[] | null;
  applications?: YottaApplicationItem[];
  targets?: YottaTargetItem[];
}

export interface BindTargetResponse {
  boundCount: number;
  failures?: string[] | null;
}

export interface ImportedWorkflowSummary {
  file: string;
  id: string;
  name: string;
  description?: string;
}

export interface PackImportResult {
  ok: boolean;
  gameId?: string;
  gameName?: string;
  createdGame: boolean;
  pluginsImported: string[];
  workflowsImported: ImportedWorkflowSummary[];
  restartedEngine: boolean;
  warnings?: string[];
  snapshot: ConsoleSnapshot;
}

/* ==================== Updater ==================== */
export interface UpdateChannelInfo {
  id: string;
  label: string;
  description: string;
  available: boolean;
}

export interface UpdaterConfig {
  channel: string;
  autoCheck: boolean;
  includePrerelease: boolean;
}

export interface ReleaseSummary {
  tagName: string;
  version: string;
  name: string;
  notes: string;
  publishedAt: string;
  htmlUrl: string;
  prerelease: boolean;
  assetName: string;
  assetSize: number;
  downloadUrl: string;
  sha256?: string;
  verified: boolean;
  mockPreview?: boolean;
}

export type UpdaterState =
  | "idle"
  | "checking"
  | "up_to_date"
  | "available"
  | "downloading"
  | "verifying"
  | "ready"
  | "installing"
  | "error"
  | string;

export interface UpdaterStatus {
  currentVersion: string;
  officialRepo: string;
  signatureEnforced: boolean;
  channels: UpdateChannelInfo[];
  config: UpdaterConfig;
  state: UpdaterState;
  hasUpdate: boolean;
  message?: string;
  checkedAt?: string;
  downloadedBytes: number;
  totalBytes: number;
  percent: number;
  downloadedPath?: string;
  release?: ReleaseSummary | null;
}

/* ==================== Notifications ==================== */
export interface NotificationTriggers {
  onQueueDone: boolean;
  onTaskDone: boolean;
  onError: boolean;
  onStopped: boolean;
}

export interface NotificationConfig {
  triggers: NotificationTriggers;
  system: { enabled: boolean };
  wecom: { enabled: boolean; webhook: string };
  dingtalk: { enabled: boolean; webhook: string; secret?: string };
  feishu: { enabled: boolean; webhook: string; secret?: string };
  webhook: {
    enabled: boolean;
    url: string;
    method?: string;
    headers?: Record<string, string>;
    bodyTemplate?: string;
  };
  bark: {
    enabled: boolean;
    serverUrl: string;
    deviceKey: string;
    group?: string;
    sound?: string;
    level?: string;
    icon?: string;
    url?: string;
  };
  pushplus: { enabled: boolean; token: string; topic?: string };
  discord: { enabled: boolean; webhook: string; username?: string };
  telegram: { enabled: boolean; botToken: string; chatId: string };
  smtp: {
    enabled: boolean;
    host: string;
    port: number;
    username?: string;
    password?: string;
    useTls: boolean;
    from: string;
    to: string;
  };
}

export interface NotificationsResponse {
  config: NotificationConfig;
  enabledExternalCount: number;
}

export interface ChannelTestResult {
  channel: string;
  name: string;
  ok: boolean;
  error?: string;
  latencyMs: number;
}

/* ==================== Extension Market ==================== */
export interface MarketDepRef {
  id: string;
  version: string;
}

export interface MarketArtifact {
  tag?: string;
  file?: string;
  url?: string;
  size: number;
  sha256: string;
}

export interface MarketEntryView {
  id: string;
  kind: "bundle" | "plugin" | "workflow" | string;
  gameKey: string;
  gameName: string;
  gameIconText?: string;
  name: string;
  summary: string;
  author: string;
  version: string;
  changelog?: string;
  sourceUrl?: string;
  tags?: string[];
  minAstralHubVersion?: string;
  packageId?: string;
  mode?: string;
  defaultEnabled?: boolean;
  requires?: MarketDepRef[];
  includes?: MarketDepRef[];
  artifact?: MarketArtifact;
  sourceId: string;
  sourceName: string;
  trustedOfficial: boolean;
  status: "available" | "installed" | "update_available" | "revoked" | string;
  installedVersion?: string;
  loaded?: boolean;
}

export interface MarketSourceStatus {
  id: string;
  name: string;
  official: boolean;
  verified: boolean;
  url?: string;
  mirrorUsed?: string;
  sequence?: number;
  entryCount: number;
  fetchedAt?: string;
  error?: string;
}

export interface MarketCustomSource {
  id: string;
  name: string;
  url: string;
  addedAt: string;
  enabled: boolean;
}

export interface MarketJob {
  id: string;
  sourceId: string;
  entryId: string;
  entryName: string;
  state: string;
  percent: number;
  message: string;
  error?: string;
  downloadedBytes: number;
  totalDownloadBytes: number;
  installedPlugins?: string[];
  installedWorkflows?: string[];
  restartedEngine: boolean;
  warnings?: string[];
  startedAt: string;
  finishedAt?: string;
  snapshot?: ConsoleSnapshot;
}

export interface MarketCatalogResponse {
  sources: MarketSourceStatus[];
  entries: MarketEntryView[];
  activeJob?: MarketJob | null;
  appVersion: string;
  engineOnline: boolean;
  officialMirror: "cnb" | "github" | string;
}

export interface MarketPlanItem {
  entryId: string;
  kind: string;
  name: string;
  version: string;
  installedVersion?: string;
  action: "install" | "update" | "skip" | string;
  size: number;
  sha256: string;
  packageId?: string;
  existingGameId?: string;
  existingTaskId?: string;
  existingWorkflowId?: string;
}

export interface MarketPlan {
  planId: string;
  expiresAt?: string;
  sourceId: string;
  sourceName: string;
  trustedOfficial: boolean;
  entryId: string;
  entryName: string;
  entryKind: string;
  entryVersion: string;
  targetGameId?: string;
  items: MarketPlanItem[];
  totalDownloadBytes: number;
  needsRestart: boolean;
  hasExecutablePlugin: boolean;
  requiresRiskConfirm: boolean;
  warnings?: string[];
}

export interface MarketAccountInfo {
  loggedIn: boolean;
  login?: string;
  name?: string;
  avatarUrl?: string;
  profileUrl?: string;
  isMaintainer: boolean;
  deviceFlowEnabled: boolean;
  ghCliAvailable: boolean;
  updatedAt?: string;
}

export interface MarketDeviceFlowStart {
  userCode: string;
  verificationUri: string;
  intervalSec: number;
  expiresAt?: string;
}

export interface MarketDeviceFlowPoll {
  state: "pending" | "authorized" | "expired" | "denied" | string;
  account?: MarketAccountInfo | null;
}

export interface MarketPackageInspectResult {
  uploadId: string;
  kind: "plugin" | "workflow" | string;
  fileName: string;
  size: number;
  sha256: string;
  suggestedId: string;
  name?: string;
  summary?: string;
  version?: string;
  packageId?: string;
  detectedRequires?: MarketDepRef[];
  expiresAt: string;
}

export interface MarketPublishRequest {
  uploadId: string;
  id: string;
  gameKey: string;
  gameName: string;
  gameIconText?: string;
  name: string;
  summary: string;
  version: string;
  changelog?: string;
  tags?: string[];
  mode?: string;
  defaultEnabled?: boolean;
  requires?: MarketDepRef[];
  publishMode?: "pr" | "direct" | string;
}

export interface MarketPublishJob {
  id: string;
  entryId: string;
  entryName: string;
  version: string;
  publishMode: string;
  state: string;
  percent: number;
  message: string;
  error?: string;
  prUrl?: string;
  releaseUrl?: string;
  commitUrl?: string;
  startedAt: string;
  finishedAt?: string;
}
