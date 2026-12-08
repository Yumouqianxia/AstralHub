import { computed, ref } from "vue";
import { defineStore } from "pinia";
import { transport, type ChannelTestResult, type NotificationConfig } from "../api";
import { useAppStore } from "./useAppStore";

export interface InboxMessageItem {
  id: string;
  kind: "done" | "error" | "warn" | "market" | "system";
  title: string;
  detail: string;
  time: string;
  game?: string;
  read: boolean;
}

export interface ChannelTestState {
  ok: boolean;
  text: string;
}

export function createDefaultNotificationConfig(): NotificationConfig {
  return {
    triggers: { onQueueDone: true, onTaskDone: false, onError: true, onStopped: false },
    system: { enabled: true },
    wecom: { enabled: false, webhook: "" },
    dingtalk: { enabled: false, webhook: "", secret: "" },
    feishu: { enabled: false, webhook: "", secret: "" },
    webhook: { enabled: false, url: "", method: "POST", headers: {}, bodyTemplate: "" },
    bark: {
      enabled: false,
      serverUrl: "https://api.day.app",
      deviceKey: "",
      group: "AstralHub",
      sound: "",
      level: "active",
      icon: "",
      url: "",
    },
    pushplus: { enabled: false, token: "", topic: "" },
    discord: { enabled: false, webhook: "", username: "星枢 · AstralHub" },
    telegram: { enabled: false, botToken: "", chatId: "" },
    smtp: {
      enabled: false,
      host: "",
      port: 587,
      username: "",
      password: "",
      useTls: true,
      from: "",
      to: "",
    },
  };
}

function cloneConfig(src?: Partial<NotificationConfig> | null): NotificationConfig {
  const base = createDefaultNotificationConfig();
  if (!src || typeof src !== "object") return base;
  return {
    triggers: { ...base.triggers, ...(src.triggers || {}) },
    system: { ...base.system, ...(src.system || {}) },
    wecom: { ...base.wecom, ...(src.wecom || {}) },
    dingtalk: { ...base.dingtalk, ...(src.dingtalk || {}) },
    feishu: { ...base.feishu, ...(src.feishu || {}) },
    webhook: {
      ...base.webhook,
      ...(src.webhook || {}),
      headers: { ...(src.webhook?.headers || {}) },
    },
    bark: { ...base.bark, ...(src.bark || {}) },
    pushplus: { ...base.pushplus, ...(src.pushplus || {}) },
    discord: { ...base.discord, ...(src.discord || {}) },
    telegram: { ...base.telegram, ...(src.telegram || {}) },
    smtp: { ...base.smtp, ...(src.smtp || {}) },
  };
}

export const useInboxStore = defineStore("inbox", () => {
  const activeTab = ref<"messages" | "channels">("messages");
  const filterKind = ref<"all" | "unread" | "error" | "done" | "market">("all");
  const messages = ref<InboxMessageItem[]>([]);
  const seenKeys = new Set<string>();

  const config = ref<NotificationConfig>(createDefaultNotificationConfig());
  const configLoaded = ref(false);
  const dirty = ref(false);
  const saving = ref(false);
  const testState = ref<Record<string, ChannelTestState>>({});

  const unreadCount = computed(() => messages.value.filter((m) => !m.read).length);

  const filteredMessages = computed(() => {
    return messages.value.filter((m) => {
      if (filterKind.value === "unread") return !m.read;
      if (filterKind.value === "error") return m.kind === "error" || m.kind === "warn";
      if (filterKind.value === "done") return m.kind === "done";
      if (filterKind.value === "market") return m.kind === "market";
      return true;
    });
  });

  function pushObservedEvent(item: Omit<InboxMessageItem, "read">) {
    if (seenKeys.has(item.id)) return;
    seenKeys.add(item.id);
    messages.value.unshift({ ...item, read: false });
    if (messages.value.length > 120) {
      messages.value.pop();
    }
  }

  function markRead(id: string) {
    const item = messages.value.find((m) => m.id === id);
    if (item) item.read = true;
  }

  function markAllRead() {
    messages.value.forEach((m) => {
      m.read = true;
    });
  }

  function clearMessages() {
    messages.value = [];
    seenKeys.clear();
  }

  async function loadConfig(silent = false) {
    try {
      const res = await transport.getNotifications();
      config.value = cloneConfig(res.config);
      configLoaded.value = true;
      dirty.value = false;
    } catch (err) {
      if (!silent) {
        useAppStore().showToast(`读取通知配置失败：${err instanceof Error ? err.message : String(err)}`, "error");
      }
    }
  }

  function markDirty() {
    dirty.value = true;
  }

  async function saveConfig() {
    const app = useAppStore();
    saving.value = true;
    try {
      const res = await transport.saveNotifications(config.value);
      config.value = cloneConfig(res.config);
      dirty.value = false;
      app.showToast("通知配置已保存");
    } catch (err) {
      app.showToast(`保存失败：${err instanceof Error ? err.message : String(err)}`, "error");
    } finally {
      saving.value = false;
    }
  }

  async function testChannel(channelId: string, label: string) {
    const app = useAppStore();
    app.showToast(`正在向「${label}」发送测试通知…`);
    try {
      const res = await transport.testNotifications(channelId, config.value);
      const list: ChannelTestResult[] = Array.isArray(res.results) ? res.results : [];
      if (list.length === 0) {
        app.showToast("当前没有已启用的通知渠道", "warn");
        return;
      }
      let okCount = 0;
      const errors: string[] = [];
      for (const item of list) {
        if (item.ok) {
          okCount++;
          testState.value[item.channel] = { ok: true, text: `✓ 推送成功（${item.latencyMs}ms）` };
        } else {
          const msg = item.error || "发送失败";
          errors.push(`${item.name}：${msg}`);
          testState.value[item.channel] = { ok: false, text: `✕ ${msg}` };
        }
      }
      if (errors.length === 0) {
        app.showToast(list.length === 1 ? `${list[0]!.name}测试通知已发送` : `全部 ${okCount} 个通道测试发送成功`);
      } else if (okCount > 0) {
        app.showToast(`成功 ${okCount} 个，失败 ${errors.length} 个：${errors[0]}`, "warn");
      } else {
        app.showToast(errors[0] || "测试发送失败", "error");
      }
    } catch (err) {
      app.showToast(`测试通知请求失败：${err instanceof Error ? err.message : String(err)}`, "error");
    }
  }

  return {
    activeTab,
    filterKind,
    messages,
    filteredMessages,
    unreadCount,
    config,
    configLoaded,
    dirty,
    saving,
    testState,
    pushObservedEvent,
    markRead,
    markAllRead,
    clearMessages,
    loadConfig,
    markDirty,
    saveConfig,
    testChannel,
  };
});
