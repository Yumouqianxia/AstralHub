import { computed, ref } from "vue";
import { defineStore } from "pinia";
import {
  TransportError,
  transport,
  type MarketAccountInfo,
  type MarketCatalogResponse,
  type MarketCustomSource,
  type MarketDeviceFlowStart,
  type MarketEntryView,
  type MarketJob,
  type MarketPackageInspectResult,
  type MarketPlan,
  type MarketPublishJob,
  type MarketPublishRequest,
} from "../api";
import { useAppStore } from "./useAppStore";
import { useConsoleStore } from "./useConsoleStore";
import { useFormStore } from "./useFormStore";
import { useInboxStore } from "./useInboxStore";

const DISMISSED_JOB_KEY = "astralhub_market_dismissed_job_id";

function readDismissedJobId(): string {
  try {
    return localStorage.getItem(DISMISSED_JOB_KEY) || "";
  } catch {
    return "";
  }
}

function writeDismissedJobId(id: string): void {
  try {
    if (id) localStorage.setItem(DISMISSED_JOB_KEY, id);
    else localStorage.removeItem(DISMISSED_JOB_KEY);
  } catch {
    // ignore
  }
}

export function isMarketJobRunning(job?: MarketJob | null): boolean {
  if (!job) return false;
  return !!job.state && job.state !== "done" && job.state !== "error";
}

export const useMarketStore = defineStore("market", () => {
  const catalog = ref<MarketCatalogResponse | null>(null);
  const loading = ref(false);
  const lastError = ref("");

  const filterGame = ref("all");
  const filterKind = ref<"all" | "bundle" | "plugin" | "workflow">("all");
  const search = ref("");

  const dismissedJobId = ref<string>(readDismissedJobId());
  const pendingPlan = ref<MarketPlan | null>(null);

  const customSources = ref<MarketCustomSource[]>([]);
  const officialMirror = ref<string>("cnb");

  const account = ref<MarketAccountInfo | null>(null);
  const deviceFlow = ref<MarketDeviceFlowStart | null>(null);
  const openPublishAfterLogin = ref(false);

  // Publish modal state (persisted job across close/reopen per Codex P1 #4)
  const publishModalGen = ref(0);
  const publishCatalogRefreshing = ref(false);
  const inspectingFile = ref(false);
  const inspectedPkg = ref<MarketPackageInspectResult | null>(null);
  const publishJob = ref<MarketPublishJob | null>(null);

  let catalogSeq = 0;
  let inspectSeq = 0;
  let authoritativeJob: MarketJob | null = null;
  let jobPollTimer = 0;
  let pollingJobId = "";
  let lastHandledTerminalJobId = "";
  let devicePollTimer = 0;
  let publishPollTimer = 0;
  let initialCatalogLoaded = false;

  const activeJob = computed<MarketJob | null>(() => catalog.value?.activeJob || null);

  const visibleJobBanner = computed<MarketJob | null>(() => {
    const job = activeJob.value;
    if (!job) return null;
    if (!isMarketJobRunning(job) && job.id && job.id === dismissedJobId.value) {
      return null;
    }
    return job;
  });

  const hasUpdateDot = computed(() => {
    const entries = catalog.value?.entries || [];
    return entries.some(
      (e) =>
        e.status === "update_available" &&
        !!e.installedVersion &&
        e.installedVersion !== "本地已导入" &&
        e.installedVersion !== "部分已装",
    );
  });

  const gameCategories = computed(() => {
    const entries = catalog.value?.entries || [];
    const map = new Map<string, { key: string; name: string; count: number }>();
    for (const e of entries) {
      const key = e.gameKey || "other";
      const cur = map.get(key);
      if (cur) cur.count++;
      else map.set(key, { key, name: e.gameName || key, count: 1 });
    }
    return Array.from(map.values());
  });

  const filteredEntries = computed<MarketEntryView[]>(() => {
    const all = catalog.value?.entries || [];
    const q = search.value.trim().toLowerCase();
    const filtered = all.filter((e) => {
      if (filterGame.value !== "all" && (e.gameKey || "other") !== filterGame.value) return false;
      if (filterKind.value !== "all" && e.kind !== filterKind.value) return false;
      if (q) {
        const hay = `${e.name} ${e.summary} ${e.author} ${e.gameName} ${(e.tags || []).join(" ")} ${e.id}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
    const kindWeight: Record<string, number> = { bundle: 0, plugin: 1, workflow: 2 };
    return [...filtered].sort((a, b) => {
      if (a.trustedOfficial !== b.trustedOfficial) return a.trustedOfficial ? -1 : 1;
      const wa = kindWeight[a.kind] ?? 9;
      const wb = kindWeight[b.kind] ?? 9;
      if (wa !== wb) return wa - wb;
      return (a.name || "").localeCompare(b.name || "", "zh-Hans");
    });
  });

  const officialPlugins = computed<MarketEntryView[]>(() => {
    return (catalog.value?.entries || []).filter((e) => e.trustedOfficial && e.kind === "plugin");
  });

  function stopJobPolling() {
    if (jobPollTimer) {
      window.clearTimeout(jobPollTimer);
      jobPollTimer = 0;
    }
    pollingJobId = "";
  }

  async function handleJobTerminal(job: MarketJob) {
    if (!job || job.id === lastHandledTerminalJobId) return;
    lastHandledTerminalJobId = job.id;
    const app = useAppStore();
    const consoleStore = useConsoleStore();
    const formStore = useFormStore();
    const inbox = useInboxStore();

    if (job.state === "done") {
      app.showToast(job.message || "扩展安装完成");
      if (job.snapshot) {
        consoleStore.applyAuthoritativeSnapshot(job.snapshot, true);
      }
      if (job.installedPlugins?.length) {
        formStore.invalidatePluginPanels();
      }
      inbox.pushObservedEvent({
        id: `mkt-job-${job.id}`,
        kind: "market",
        title: `扩展安装完成 · ${job.entryName || job.entryId}`,
        detail: job.message || "已成功安装并同步到工作台",
        time: new Date().toTimeString().slice(0, 8),
      });
      void consoleStore.refreshYottaCatalog();
      await loadCatalog(false, true);
    } else if (job.state === "error") {
      app.showToast(job.message || job.error || "扩展安装失败", "error");
      inbox.pushObservedEvent({
        id: `mkt-job-${job.id}`,
        kind: "error",
        title: `扩展安装失败 · ${job.entryName || job.entryId}`,
        detail: job.error || job.message || "安装失败",
        time: new Date().toTimeString().slice(0, 8),
      });
      void consoleStore.refreshYottaCatalog();
      await loadCatalog(false, true);
    }
  }

  function ensureJobPolling(job: MarketJob | null | undefined) {
    if (!isMarketJobRunning(job)) {
      stopJobPolling();
      return;
    }
    const targetId = job!.id;
    if (jobPollTimer && pollingJobId === targetId) return;
    stopJobPolling();
    pollingJobId = targetId;

    const tick = async () => {
      if (pollingJobId !== targetId) return;
      try {
        const fresh = await transport.getMarketJob(targetId);
        if (pollingJobId !== targetId) return;
        if (catalog.value) {
          const cur = catalog.value.activeJob;
          // Prevent stale lower-percent overwrite for the same running job
          if (!cur || cur.id !== fresh.id || !isMarketJobRunning(fresh) || fresh.percent >= cur.percent) {
            catalog.value.activeJob = fresh;
            authoritativeJob = fresh;
          }
        }
        if (!isMarketJobRunning(fresh)) {
          stopJobPolling();
          await handleJobTerminal(fresh);
          return;
        }
      } catch {
        // Retry after backoff during local engine restart
      }
      if (pollingJobId === targetId) {
        jobPollTimer = window.setTimeout(tick, 450);
      }
    };
    jobPollTimer = window.setTimeout(tick, 450);
  }

  function dismissJobBanner() {
    const job = activeJob.value;
    if (!job || isMarketJobRunning(job)) return;
    dismissedJobId.value = job.id;
    writeDismissedJobId(job.id);
  }

  /**
   * Codex P1 #4: forceRefresh=true always runs an independent request (never swallowed by an ongoing non-refresh load).
   */
  async function loadCatalog(forceRefresh = false, silent = false): Promise<MarketCatalogResponse | null> {
    if (!forceRefresh && loading.value) return catalog.value;
    const seq = ++catalogSeq;
    loading.value = true;
    try {
      const data = await transport.getMarketCatalog(forceRefresh);
      if (seq < catalogSeq) return catalog.value;

      // On first load, if activeJob is already terminal from a prior session, mark it as already handled
      // so we don't overwrite fresh console snapshot with an old job's historical snapshot (Codex P2 #3).
      if (!initialCatalogLoaded && data.activeJob && !isMarketJobRunning(data.activeJob)) {
        lastHandledTerminalJobId = data.activeJob.id;
      }
      initialCatalogLoaded = true;

      // Codex P1 #4: Protect authoritative job from newly started install / terminal poll against stale catalog responses
      const prevJob = authoritativeJob || catalog.value?.activeJob || null;
      if (prevJob) {
        const incoming = data.activeJob || null;
        const prevIsNewerById = prevJob.id !== incoming?.id && (
          prevJob.id === pollingJobId ||
          prevJob.id === lastHandledTerminalJobId ||
          (incoming?.startedAt && prevJob.startedAt && prevJob.startedAt > incoming.startedAt)
        );
        const sameJobRegressed =
          incoming &&
          prevJob.id === incoming.id &&
          ((!isMarketJobRunning(prevJob) && isMarketJobRunning(incoming)) ||
            (isMarketJobRunning(prevJob) && isMarketJobRunning(incoming) && prevJob.percent > incoming.percent));
        if (prevIsNewerById || sameJobRegressed) {
          data.activeJob = prevJob;
        } else if (incoming) {
          authoritativeJob = incoming;
        }
      } else if (data.activeJob) {
        authoritativeJob = data.activeJob;
      }

      catalog.value = data;
      officialMirror.value = data.officialMirror || officialMirror.value;
      lastError.value = "";

      if (data.activeJob) {
        if (isMarketJobRunning(data.activeJob)) {
          ensureJobPolling(data.activeJob);
        } else if (pollingJobId === data.activeJob.id) {
          stopJobPolling();
          await handleJobTerminal(data.activeJob);
        }
      }
      return data;
    } catch (err) {
      if (seq < catalogSeq) return catalog.value;
      lastError.value = err instanceof Error ? err.message : "网络错误";
      if (!silent) {
        useAppStore().showToast(`拉取扩展市场失败：${lastError.value}`, "error");
      }
      return null;
    } finally {
      if (seq === catalogSeq) {
        loading.value = false;
      }
    }
  }

  async function openPlanModal(sourceId: string, entryId: string) {
    const app = useAppStore();
    try {
      const plan = await transport.planMarketInstall(sourceId, entryId, "");
      pendingPlan.value = plan;
      app.openModal("market-plan");
    } catch (err) {
      app.showToast(`解析依赖计划失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  async function confirmInstall(confirmThirdPartyExec: boolean) {
    const app = useAppStore();
    if (!pendingPlan.value) return;
    const plan = pendingPlan.value;
    try {
      const job = await transport.startMarketInstall({
        sourceId: plan.sourceId,
        entryId: plan.entryId,
        targetGameId: plan.targetGameId || "",
        planId: plan.planId || "",
        confirmThirdPartyExec,
      });
      pendingPlan.value = null;
      app.closeModal();
      // Invalidate any in-flight older catalog fetch and record authoritative job (Codex P1 #4)
      catalogSeq++;
      authoritativeJob = job;
      if (catalog.value) {
        catalog.value.activeJob = job;
      }
      ensureJobPolling(job);
      app.showToast(`已开始安装「${job.entryName}」`);
    } catch (err) {
      if (err instanceof TransportError && err.status === 428) {
        app.showToast(err.message || "安装计划已过期或需要风险确认，请重新确认", "warn");
      } else {
        app.showToast(`启动安装失败：${err instanceof Error ? err.message : String(err)}`, "error");
      }
    }
  }

  /* ==================== Sources & Mirror ==================== */
  async function loadSources() {
    const res = await transport.getMarketSources();
    customSources.value = res.sources;
    officialMirror.value = res.officialMirror || "cnb";
  }

  async function saveMirror(mirror: "cnb" | "github") {
    const app = useAppStore();
    try {
      const res = await transport.saveMarketMirror(mirror);
      officialMirror.value = res.officialMirror;
      app.showToast(mirror === "github" ? "已切换为国际线路 (GitHub)" : "已切换为国内线路 (CNB)");
      await loadCatalog(true, true);
    } catch (err) {
      app.showToast(`保存线路失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  async function addSource(name: string, url: string): Promise<boolean> {
    const app = useAppStore();
    try {
      const res = await transport.addMarketSource(name, url);
      customSources.value = res.sources;
      app.showToast(`已添加第三方订阅源「${res.source?.name || name}」`);
      await loadCatalog(true, true);
      return true;
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
      return false;
    }
  }

  async function deleteSource(id: string) {
    const app = useAppStore();
    try {
      const res = await transport.deleteMarketSource(id);
      customSources.value = res.sources;
      app.showToast("已移除第三方订阅源");
      await loadCatalog(true, true);
    } catch (err) {
      app.showToast(`移除失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  /* ==================== Account & Device Flow ==================== */
  function stopDevicePolling() {
    if (devicePollTimer) {
      window.clearTimeout(devicePollTimer);
      devicePollTimer = 0;
    }
    deviceFlow.value = null;
  }

  async function loadAccount() {
    try {
      account.value = await transport.getMarketAccount();
    } catch {
      // ignore
    }
  }

  function onLoggedIn(acc: MarketAccountInfo) {
    const app = useAppStore();
    account.value = acc;
    stopDevicePolling();
    app.showToast(`已登录 @${acc.login}`);
    const goPublish = openPublishAfterLogin.value;
    openPublishAfterLogin.value = false;
    if (goPublish) {
      app.closeModal();
      void openPublishModal();
    }
  }

  async function loginWithToken(token: string) {
    const app = useAppStore();
    try {
      const acc = await transport.loginMarketToken(token);
      onLoggedIn(acc);
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function loginWithGHCLI() {
    const app = useAppStore();
    try {
      const acc = await transport.loginMarketGHCLI();
      onLoggedIn(acc);
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function startDeviceLogin() {
    const app = useAppStore();
    try {
      const res = await transport.startMarketDeviceFlow();
      deviceFlow.value = res;
      const parsed = new URL(res.verificationUri);
      if (parsed.protocol === "https:" && (parsed.hostname === "github.com" || parsed.hostname.endsWith(".github.com"))) {
        window.open(parsed.href, "_blank", "noopener,noreferrer");
      }
      const intervalMs = Math.max(3000, Number(res.intervalSec || 5) * 1000);
      const poll = async () => {
        if (!deviceFlow.value) return;
        try {
          const p = await transport.pollMarketDeviceFlow();
          if (p.state === "authorized" && p.account) {
            onLoggedIn(p.account);
            return;
          }
          if (p.state === "pending") {
            devicePollTimer = window.setTimeout(poll, intervalMs);
            return;
          }
          stopDevicePolling();
        } catch (err) {
          stopDevicePolling();
          app.showToast(err instanceof Error ? err.message : String(err), "error");
        }
      };
      devicePollTimer = window.setTimeout(poll, intervalMs);
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function logoutAccount() {
    const app = useAppStore();
    try {
      account.value = await transport.logoutMarketAccount();
      app.showToast("已退出登录");
    } catch (err) {
      app.showToast(`退出失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  /* ==================== Publish Flow (Codex P1 #4) ==================== */
  function stopPublishPolling() {
    if (publishPollTimer) {
      window.clearTimeout(publishPollTimer);
      publishPollTimer = 0;
    }
  }

  function ensurePublishPolling() {
    const job = publishJob.value;
    if (!job || job.state === "done" || job.state === "error") {
      stopPublishPolling();
      return;
    }
    if (publishPollTimer) return;
    const targetId = job.id;
    const poll = async () => {
      if (!publishJob.value || publishJob.value.id !== targetId) return;
      try {
        const fresh = await transport.getMarketPublishJob(targetId);
        publishJob.value = fresh;
        if (fresh.state === "done") {
          stopPublishPolling();
          useAppStore().showToast("发布提交成功");
          return;
        }
        if (fresh.state === "error") {
          stopPublishPolling();
          useAppStore().showToast(fresh.message || fresh.error || "发布失败", "error");
          return;
        }
      } catch {
        // retry
      }
      publishPollTimer = window.setTimeout(poll, 600);
    };
    publishPollTimer = window.setTimeout(poll, 600);
  }

  async function openPublishModal() {
    const app = useAppStore();
    await loadAccount();
    if (!account.value?.loggedIn) {
      openPublishAfterLogin.value = true;
      app.showToast("请先登录 GitHub 发布账号", "warn");
      app.openModal("market-account");
      return;
    }
    publishModalGen.value++;
    // If previous publish job finished, reset for a fresh publish; if still running, keep showing progress!
    if (publishJob.value && (publishJob.value.state === "done" || publishJob.value.state === "error")) {
      publishJob.value = null;
      inspectedPkg.value = null;
    }
    app.openModal("market-publish");
    if (publishJob.value) {
      ensurePublishPolling();
    }
    // Always force-refresh catalog so official plugin dependency versions are aligned to latest
    publishCatalogRefreshing.value = true;
    void loadCatalog(true, true).finally(() => {
      publishCatalogRefreshing.value = false;
    });
  }

  async function inspectPublishFile(file: File): Promise<MarketPackageInspectResult | null> {
    const app = useAppStore();
    const gen = publishModalGen.value;
    const seq = ++inspectSeq;
    inspectingFile.value = true;
    app.showToast("正在解析扩展包…");
    try {
      const res = await transport.inspectPublishPackage(file);
      if (gen !== publishModalGen.value || seq !== inspectSeq) return null;
      inspectedPkg.value = res;
      return res;
    } catch (err) {
      if (seq === inspectSeq) {
        app.showToast(`解析失败：${err instanceof Error ? err.message : String(err)}`, "error");
      }
      return null;
    } finally {
      if (seq === inspectSeq) {
        inspectingFile.value = false;
      }
    }
  }

  async function submitPublish(req: MarketPublishRequest): Promise<boolean> {
    const app = useAppStore();
    try {
      const job = await transport.startMarketPublish(req);
      publishJob.value = job;
      ensurePublishPolling();
      return true;
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
      return false;
    }
  }

  function resetPublishState() {
    stopPublishPolling();
    publishJob.value = null;
    inspectedPkg.value = null;
  }

  function initMarketCenter() {
    void loadAccount();
    window.setTimeout(() => {
      void loadCatalog(false, true);
    }, 2500);
  }

  return {
    catalog,
    loading,
    lastError,
    filterGame,
    filterKind,
    search,
    dismissedJobId,
    activeJob,
    visibleJobBanner,
    hasUpdateDot,
    gameCategories,
    filteredEntries,
    officialPlugins,
    pendingPlan,
    customSources,
    officialMirror,
    account,
    deviceFlow,
    openPublishAfterLogin,
    publishModalGen,
    publishCatalogRefreshing,
    inspectingFile,
    inspectedPkg,
    publishJob,
    loadCatalog,
    dismissJobBanner,
    openPlanModal,
    confirmInstall,
    loadSources,
    saveMirror,
    addSource,
    deleteSource,
    loadAccount,
    loginWithToken,
    loginWithGHCLI,
    startDeviceLogin,
    stopDevicePolling,
    logoutAccount,
    openPublishModal,
    inspectPublishFile,
    submitPublish,
    resetPublishState,
    stopJobPolling,
    stopPublishPolling,
    initMarketCenter,
  };
});
