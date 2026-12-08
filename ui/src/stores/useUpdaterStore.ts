import { computed, ref } from "vue";
import { defineStore } from "pinia";
import { TransportError, transport, type UpdaterConfig, type UpdaterStatus } from "../api";
import { useAppStore } from "./useAppStore";

export const useUpdaterStore = defineStore("updater", () => {
  const status = ref<UpdaterStatus | null>(null);
  const checking = ref(false);
  let pollTimer = 0;

  const hasUpdateBadge = computed(() => {
    const st = status.value;
    return !!(st && (st.hasUpdate || st.state === "ready"));
  });

  function stopPolling() {
    if (pollTimer) {
      window.clearInterval(pollTimer);
      pollTimer = 0;
    }
  }

  function syncPolling(st: UpdaterStatus | null) {
    if (st && (st.state === "downloading" || st.state === "verifying")) {
      if (!pollTimer) {
        pollTimer = window.setInterval(async () => {
          try {
            const fresh = await transport.getUpdaterStatus();
            status.value = fresh;
            if (fresh.state !== "downloading" && fresh.state !== "verifying") {
              stopPolling();
            }
          } catch {
            // retry on next tick
          }
        }, 300);
      }
    } else {
      stopPolling();
    }
  }

  async function loadStatus(silent = true) {
    try {
      const st = await transport.getUpdaterStatus();
      status.value = st;
      syncPolling(st);
    } catch (err) {
      if (!silent) {
        useAppStore().showToast(`读取更新状态失败：${err instanceof Error ? err.message : String(err)}`, "error");
      }
    }
  }

  async function saveConfig(cfg: UpdaterConfig) {
    const app = useAppStore();
    try {
      const st = await transport.saveUpdaterConfig(cfg);
      status.value = st;
      syncPolling(st);
      app.showToast("更新设置已保存");
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function checkForUpdates() {
    const app = useAppStore();
    checking.value = true;
    try {
      const st = await transport.checkForUpdates();
      status.value = st;
      syncPolling(st);
      if (st.hasUpdate) {
        app.showToast(`发现新版本 ${st.release?.tagName || ""}`);
      } else {
        app.showToast("当前已是最新版本");
      }
    } catch (err) {
      if (err instanceof TransportError && err.data && typeof err.data === "object" && "status" in err.data) {
        status.value = (err.data as { status: UpdaterStatus }).status;
      } else {
        await loadStatus(true);
      }
      app.showToast(err instanceof Error ? err.message : String(err), "warn");
    } finally {
      checking.value = false;
    }
  }

  async function downloadUpdate() {
    const app = useAppStore();
    try {
      const st = await transport.downloadUpdate();
      status.value = st;
      syncPolling(st);
      app.showToast("已开始后台下载更新安装包");
    } catch (err) {
      if (err instanceof TransportError && err.data && typeof err.data === "object" && "status" in err.data) {
        status.value = (err.data as { status: UpdaterStatus }).status;
      }
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  async function installUpdate() {
    const app = useAppStore();
    try {
      const res = await transport.installUpdate();
      app.showToast(res.message || "已启动更新安装程序");
      app.closeModal();
    } catch (err) {
      app.showToast(err instanceof Error ? err.message : String(err), "error");
    }
  }

  return {
    status,
    checking,
    hasUpdateBadge,
    loadStatus,
    saveConfig,
    checkForUpdates,
    downloadUpdate,
    installUpdate,
    stopPolling,
  };
});
