<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { useAppStore } from "../../stores/useAppStore";
import { useConsoleStore } from "../../stores/useConsoleStore";
import type { LogEntry } from "../../api";
import AppIcon from "../ui/AppIcon.vue";

const props = defineProps<{
  height: number;
  collapsed: boolean;
}>();

const emit = defineEmits<{
  "update:collapsed": [value: boolean];
}>();

const app = useAppStore();
const consoleStore = useConsoleStore();

const levelFilter = ref<"all" | "info" | "warn" | "error" | "debug">("all");
const searchQuery = ref("");
const autoScroll = ref(true);
const wrapLines = ref(true);
const hasNewBelow = ref(false);
const viewportRef = ref<HTMLElement | null>(null);

const allLogs = computed<LogEntry[]>(() => consoleStore.snapshot?.logs || []);

const counts = computed(() => {
  let err = 0;
  let warn = 0;
  for (const l of allLogs.value) {
    const lvl = (l.level || "info").toLowerCase();
    if (lvl === "error") err++;
    else if (lvl === "warn") warn++;
  }
  return { err, warn };
});

const visibleLogs = computed<LogEntry[]>(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return allLogs.value.filter((l) => {
    const lvl = (l.level || "info").toLowerCase();
    if (levelFilter.value === "debug") {
      if (lvl !== "debug") return false;
    } else if (levelFilter.value !== "all") {
      if (lvl !== levelFilter.value) return false;
    } else if (!app.logDetailed && lvl === "debug") {
      return false;
    }
    if (q && !l.text.toLowerCase().includes(q) && !l.time.includes(q)) {
      return false;
    }
    return true;
  });
});

const latestSummary = computed(() => {
  const nonDebug = allLogs.value.filter((l) => (l.level || "info").toLowerCase() !== "debug");
  const last = nonDebug[nonDebug.length - 1];
  if (consoleStore.snapshot?.status.running) {
    const t = consoleStore.activeRunningTask?.title || consoleStore.snapshot.status.activeTaskId || "";
    const stage = consoleStore.snapshot.status.activeStage || "";
    return [t, stage].filter(Boolean).join(" · ") || "运行中";
  }
  return last ? `[${last.time}] ${last.text}` : consoleStore.snapshot?.status.lastMessage || "就绪";
});

function levelLabel(lvl: string): string {
  switch ((lvl || "info").toLowerCase()) {
    case "error":
      return "ERR";
    case "warn":
      return "WARN";
    case "debug":
      return "DBG";
    default:
      return "INFO";
  }
}

type LogPart = { kind: "text" | "tok" | "mark"; text: string };

function tokenizeLogText(text: string): LogPart[] {
  const q = searchQuery.value.trim();
  const baseParts: LogPart[] = [];
  const tokenRe = /([「\[][^」\]]+[」\]])/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = tokenRe.exec(text)) !== null) {
    if (m.index > last) baseParts.push({ kind: "text", text: text.slice(last, m.index) });
    baseParts.push({ kind: "tok", text: m[1]! });
    last = tokenRe.lastIndex;
  }
  if (last < text.length) baseParts.push({ kind: "text", text: text.slice(last) });
  if (!q) return baseParts;

  const qLower = q.toLowerCase();
  const out: LogPart[] = [];
  for (const part of baseParts) {
    const lower = part.text.toLowerCase();
    let idx = 0;
    let pos = lower.indexOf(qLower, idx);
    if (pos < 0) {
      out.push(part);
      continue;
    }
    while (pos >= 0) {
      if (pos > idx) out.push({ kind: part.kind, text: part.text.slice(idx, pos) });
      out.push({ kind: "mark", text: part.text.slice(pos, pos + q.length) });
      idx = pos + q.length;
      pos = lower.indexOf(qLower, idx);
    }
    if (idx < part.text.length) out.push({ kind: part.kind, text: part.text.slice(idx) });
  }
  return out;
}

function scrollToBottom() {
  const el = viewportRef.value;
  if (!el) return;
  el.scrollTop = el.scrollHeight;
  hasNewBelow.value = false;
}

function onScroll() {
  const el = viewportRef.value;
  if (!el) return;
  const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 28;
  autoScroll.value = nearBottom;
  if (nearBottom) hasNewBelow.value = false;
}

watch(
  () => [visibleLogs.value.length, visibleLogs.value[visibleLogs.value.length - 1]?.id, props.collapsed],
  () => {
    if (props.collapsed) return;
    if (autoScroll.value) {
      void nextTick(scrollToBottom);
    } else {
      hasNewBelow.value = true;
    }
  },
);

watch(
  () => props.collapsed,
  (isCollapsed) => {
    if (!isCollapsed) {
      consoleStore.clearUnreadErrors();
      void nextTick(scrollToBottom);
    }
  },
);

function toggleDetailed() {
  app.toggleLogDetailed();
  if (app.logDetailed && levelFilter.value !== "all" && levelFilter.value !== "debug") {
    levelFilter.value = "all";
  }
  app.showToast(
    app.logDetailed ? "已开启详细日志（含 Yotta 节点步骤与底层调试）" : "已切换为精简工作日志",
  );
}

async function copyVisibleLogs() {
  if (!visibleLogs.value.length) {
    app.showToast("当前没有可复制的日志", "warn");
    return;
  }
  const txt = visibleLogs.value
    .map((l) => `[${l.time}] [${(l.level || "INFO").toUpperCase()}] ${l.text}`)
    .join("\n");
  try {
    await navigator.clipboard.writeText(txt);
    app.showToast(`已复制 ${visibleLogs.value.length} 条日志到剪贴板`);
  } catch {
    app.showToast("复制失败", "warn");
  }
}
</script>

<template>
  <section
    class="log"
    :class="{ collapsed, 'force-dark': app.logForceDark }"
    :style="{ height: collapsed ? '36px' : height + 'px' }"
  >
    <div class="log-bar">
      <button
        type="button"
        class="ttl"
        title="展开/折叠运行日志"
        @click="emit('update:collapsed', !collapsed)"
      >
        <AppIcon name="terminal" size="sm" />
        <span>运行日志</span>
        <span v-if="consoleStore.unreadErrors > 0 && collapsed" class="errcnt">
          {{ consoleStore.unreadErrors > 99 ? "99+" : consoleStore.unreadErrors }}
        </span>
      </button>

      <template v-if="collapsed">
        <span class="dot" :class="consoleStore.snapshot?.status.running ? 'run' : ''" />
        <span class="log-last">{{ latestSummary }}</span>
      </template>

      <template v-else>
        <div class="lvl lv-tools">
          <button type="button" :class="{ on: levelFilter === 'all' }" @click="levelFilter = 'all'">全部</button>
          <button type="button" :class="{ on: levelFilter === 'info' }" @click="levelFilter = 'info'">INFO</button>
          <button type="button" class="w" :class="{ on: levelFilter === 'warn' }" @click="levelFilter = 'warn'">
            WARN<span v-if="counts.warn" class="n">{{ counts.warn }}</span>
          </button>
          <button type="button" class="e" :class="{ on: levelFilter === 'error' }" @click="levelFilter = 'error'">
            ERR<span v-if="counts.err" class="n">{{ counts.err }}</span>
          </button>
          <button type="button" :class="{ on: levelFilter === 'debug' }" @click="levelFilter = 'debug'">DBG</button>
        </div>

        <div class="log-search lv-tools">
          <AppIcon name="search" size="xs" />
          <input v-model="searchQuery" type="text" placeholder="筛选日志…" />
        </div>

        <div class="grow" />

        <button
          type="button"
          class="tgl lv-hide"
          :class="{ on: app.logDetailed }"
          title="显示底层调试与 Yotta 节点步骤"
          @click="toggleDetailed"
        >
          <span>详细</span>
        </button>

        <button
          v-if="app.resolvedTheme === 'light'"
          type="button"
          class="tgl lv-hide"
          :class="{ on: app.logForceDark }"
          title="浅色模式下保持日志终端为深色"
          @click="app.toggleLogForceDark()"
        >
          <AppIcon name="moon" size="xs" />
          <span>深色终端</span>
        </button>

        <button
          type="button"
          class="ibtn sm lv-hide"
          :class="{ on: wrapLines }"
          title="自动换行"
          @click="wrapLines = !wrapLines"
        >
          <AppIcon name="wrap" size="xs" />
        </button>

        <button
          type="button"
          class="ibtn sm"
          title="导出完整诊断日志（含详细日志与 yotta.log）"
          @click="consoleStore.exportLogs()"
        >
          <AppIcon name="download" size="xs" />
        </button>

        <button type="button" class="ibtn sm" title="复制当前日志" @click="copyVisibleLogs">
          <AppIcon name="copy" size="xs" />
        </button>

        <button type="button" class="ibtn sm" title="清空日志" @click="consoleStore.clearLogs()">
          <AppIcon name="trash" size="xs" />
        </button>
      </template>

      <button
        type="button"
        class="ibtn sm"
        :title="collapsed ? '展开日志面板' : '折叠日志面板'"
        @click="emit('update:collapsed', !collapsed)"
      >
        <AppIcon :name="collapsed ? 'max' : 'min'" size="xs" />
      </button>
    </div>

    <div ref="viewportRef" class="log-vp" @scroll="onScroll">
      <div v-if="visibleLogs.length === 0" class="lr debug">
        <span class="t">--:--:--</span>
        <span class="l">INFO</span>
        <span class="m">
          暂无日志记录{{ !app.logDetailed ? "（可点击「详细」查看底层诊断输出）" : "" }}
        </span>
      </div>

      <div
        v-for="l in visibleLogs"
        :key="l.id"
        class="lr"
        :class="[(l.level || 'info').toLowerCase(), { nowrap: !wrapLines }]"
      >
        <span class="t">{{ l.time }}</span>
        <span class="l">{{ levelLabel(l.level) }}</span>
        <span class="m">
          <template v-for="(part, pi) in tokenizeLogText(l.text)" :key="pi">
            <span v-if="part.kind === 'tok'" class="tok">{{ part.text }}</span>
            <mark v-else-if="part.kind === 'mark'">{{ part.text }}</mark>
            <template v-else>{{ part.text }}</template>
          </template>
        </span>
      </div>

      <div v-if="consoleStore.snapshot?.status.running" class="cursor">▍</div>

      <button
        v-if="hasNewBelow && !autoScroll"
        type="button"
        class="newpill"
        @click="autoScroll = true; scrollToBottom()"
      >
        <AppIcon name="arrow-d" size="xs" />
        <span>回到底部</span>
      </button>
    </div>
  </section>
</template>
