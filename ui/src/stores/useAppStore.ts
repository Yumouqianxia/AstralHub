import { computed, ref } from "vue";
import { defineStore } from "pinia";
import { transport } from "../api";

export type ThemeMode = "dark" | "light" | "system";
export type DensityMode = "standard" | "compact";
export type AppPage = "workbench" | "flow" | "market" | "inbox";
export type ModalKind =
  | "target"
  | "settings"
  | "game"
  | "mount"
  | "market-plan"
  | "market-sources"
  | "market-account"
  | "market-publish"
  | "palette"
  | null;
export type SettingsTab = "appearance" | "engine" | "update";

export interface ToastItem {
  id: number;
  message: string;
  type: "info" | "warn" | "error";
}

function readStorage(key: string, fallback: string): string {
  try {
    return localStorage.getItem(key) ?? fallback;
  } catch {
    return fallback;
  }
}

function writeStorage(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // ignore storage quota/privacy errors
  }
}

export const useAppStore = defineStore("app", () => {
  const savedTheme = readStorage("astralhub_theme", "dark");
  const themeMode = ref<ThemeMode>(
    savedTheme === "light" || savedTheme === "dark" || savedTheme === "system" ? savedTheme : "dark",
  );
  const systemDark = ref<boolean>(
    typeof window !== "undefined" && window.matchMedia
      ? window.matchMedia("(prefers-color-scheme: dark)").matches
      : true,
  );
  const theming = ref(false);
  let themeTimer = 0;

  if (typeof window !== "undefined" && window.matchMedia) {
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onMqChange = (e: MediaQueryListEvent) => {
      systemDark.value = e.matches;
    };
    mq.addEventListener("change", onMqChange);
  }

  const resolvedTheme = computed<"dark" | "light">(() => {
    if (themeMode.value === "system") {
      return systemDark.value ? "dark" : "light";
    }
    return themeMode.value;
  });

  const savedDensity = readStorage("astralhub_density", "standard");
  const density = ref<DensityMode>(savedDensity === "compact" ? "compact" : "standard");

  const logForceDark = ref<boolean>(readStorage("astralhub_log_dark", "1") === "1");
  const logDetailed = ref<boolean>(readStorage("astralhub_log_detailed", "0") === "1");

  const activePage = ref<AppPage>("workbench");
  const activeModal = ref<ModalKind>(null);
  const settingsTab = ref<SettingsTab>("appearance");
  const editingGameId = ref<string | null>(null);

  const appVersion = ref<string>("v1.1.0");
  const saveState = ref<"idle" | "saving" | "saved">("idle");
  const saveTimeText = ref<string>("");

  const toasts = ref<ToastItem[]>([]);
  let toastSeq = 0;

  function setTheme(mode: ThemeMode) {
    themeMode.value = mode;
    writeStorage("astralhub_theme", mode);
    theming.value = true;
    if (themeTimer) window.clearTimeout(themeTimer);
    themeTimer = window.setTimeout(() => {
      theming.value = false;
    }, 260);
  }

  function setDensity(mode: DensityMode) {
    density.value = mode;
    writeStorage("astralhub_density", mode);
  }

  function toggleLogForceDark() {
    logForceDark.value = !logForceDark.value;
    writeStorage("astralhub_log_dark", logForceDark.value ? "1" : "0");
  }

  function toggleLogDetailed() {
    logDetailed.value = !logDetailed.value;
    writeStorage("astralhub_log_detailed", logDetailed.value ? "1" : "0");
  }

  function setSaveState(mode: "idle" | "saving" | "saved") {
    saveState.value = mode;
    if (mode === "saved") {
      const now = new Date();
      const hh = String(now.getHours()).padStart(2, "0");
      const mm = String(now.getMinutes()).padStart(2, "0");
      saveTimeText.value = `${hh}:${mm}`;
    }
  }

  function showToast(message: string, type: "info" | "warn" | "error" = "info") {
    const id = ++toastSeq;
    toasts.value.push({ id, message, type });
    if (toasts.value.length > 4) {
      toasts.value.shift();
    }
    window.setTimeout(() => {
      toasts.value = toasts.value.filter((t) => t.id !== id);
    }, type === "error" ? 4200 : 2800);
  }

  function openModal(kind: ModalKind) {
    activeModal.value = kind;
  }

  function closeModal() {
    activeModal.value = null;
  }

  function openSettings(tab: SettingsTab = "appearance") {
    settingsTab.value = tab;
    activeModal.value = "settings";
  }

  function openGameModal(gameId: string | null) {
    editingGameId.value = gameId;
    activeModal.value = "game";
  }

  async function initVersion() {
    const rootEl = document.getElementById("app");
    const injected = rootEl?.dataset.appVersion?.trim() || "";
    if (injected && !injected.includes("<!--")) {
      appVersion.value = injected.startsWith("v") ? injected : `v${injected}`;
    }
    try {
      const h = await transport.getHealth();
      if (h?.version) {
        appVersion.value = h.version.startsWith("v") ? h.version : `v${h.version}`;
      }
    } catch {
      // keep fallback version
    }
  }

  return {
    themeMode,
    resolvedTheme,
    theming,
    density,
    logForceDark,
    logDetailed,
    activePage,
    activeModal,
    settingsTab,
    editingGameId,
    appVersion,
    saveState,
    saveTimeText,
    toasts,
    setTheme,
    setDensity,
    toggleLogForceDark,
    toggleLogDetailed,
    setSaveState,
    showToast,
    openModal,
    closeModal,
    openSettings,
    openGameModal,
    initVersion,
  };
});
