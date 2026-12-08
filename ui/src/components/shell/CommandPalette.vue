<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useAppStore } from "../../stores/useAppStore";
import { useConsoleStore } from "../../stores/useConsoleStore";
import { useMarketStore } from "../../stores/useMarketStore";
import AppIcon from "../ui/AppIcon.vue";

interface CommandItem {
  id: string;
  group: string;
  label: string;
  icon: string;
  shortcut?: string;
  run: () => void;
}

const app = useAppStore();
const consoleStore = useConsoleStore();
const marketStore = useMarketStore();

const query = ref("");
const activeIdx = ref(0);
const inputRef = ref<HTMLInputElement | null>(null);

const commands = computed<CommandItem[]>(() => {
  const list: CommandItem[] = [
    {
      id: "start-all",
      group: "执行控制",
      label: "按顺序启动已勾选任务",
      icon: "play",
      run: () => {
        app.activePage = "workbench";
        void consoleStore.startAll();
      },
    },
    {
      id: "stop-run",
      group: "执行控制",
      label: "停止当前运行中的任务",
      icon: "stop",
      run: () => void consoleStore.stopRun(),
    },
    {
      id: "bind-target",
      group: "工作台",
      label: "绑定游戏目标窗口",
      icon: "monitor",
      run: () => app.openModal("target"),
    },
    {
      id: "mount-task",
      group: "工作台",
      label: "挂载本地工作流 / 导入文件",
      icon: "plus",
      run: () => app.openModal("mount"),
    },
    {
      id: "export-logs",
      group: "工作台",
      label: "导出完整诊断日志",
      icon: "download",
      run: () => void consoleStore.exportLogs(),
    },
    {
      id: "open-market",
      group: "导航",
      label: "打开扩展市场",
      icon: "store",
      run: () => {
        app.activePage = "market";
        void marketStore.loadCatalog(false, !!marketStore.catalog);
      },
    },
    {
      id: "open-inbox",
      group: "导航",
      label: "打开通知中心",
      icon: "bell",
      run: () => {
        app.activePage = "inbox";
      },
    },
    {
      id: "open-flow",
      group: "导航",
      label: "打开轻流程（BETA 预览）",
      icon: "flow",
      run: () => {
        app.activePage = "flow";
      },
    },
    {
      id: "open-settings",
      group: "系统",
      label: "系统设置（外观 / 引擎 / 更新）",
      icon: "gear",
      run: () => app.openSettings("appearance"),
    },
    {
      id: "toggle-theme",
      group: "系统",
      label: app.resolvedTheme === "dark" ? "切换至浅色「瓷白清青」" : "切换至深色「星夜暮紫」",
      icon: app.resolvedTheme === "dark" ? "sun" : "moon",
      run: () => app.setTheme(app.resolvedTheme === "dark" ? "light" : "dark"),
    },
  ];

  for (const g of consoleStore.games) {
    list.push({
      id: `space-${g.id}`,
      group: "游戏空间",
      label: `切换到「${g.name}」`,
      icon: "layers",
      run: () => {
        consoleStore.selectGame(g.id);
        app.activePage = "workbench";
      },
    });
  }

  for (const t of consoleStore.activeGame?.tasks || []) {
    list.push({
      id: `task-${t.id}`,
      group: "当前空间任务",
      label: t.title || t.id,
      icon: t.mode === "daemon" ? "radar" : "script",
      run: () => {
        consoleStore.selectTask(t.id);
        app.activePage = "workbench";
      },
    });
  }

  return list;
});

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase();
  if (!q) return commands.value;
  return commands.value.filter(
    (c) => c.label.toLowerCase().includes(q) || c.group.toLowerCase().includes(q),
  );
});

watch(filtered, () => {
  activeIdx.value = 0;
});

function execute(item?: CommandItem) {
  if (!item) return;
  app.closeModal();
  item.run();
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === "ArrowDown") {
    e.preventDefault();
    if (filtered.value.length) activeIdx.value = (activeIdx.value + 1) % filtered.value.length;
  } else if (e.key === "ArrowUp") {
    e.preventDefault();
    if (filtered.value.length) activeIdx.value = (activeIdx.value - 1 + filtered.value.length) % filtered.value.length;
  } else if (e.key === "Enter") {
    e.preventDefault();
    execute(filtered.value[activeIdx.value]);
  } else if (e.key === "Escape") {
    e.preventDefault();
    app.closeModal();
  }
}

onMounted(() => {
  void nextTick(() => inputRef.value?.focus());
});
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="palette" role="dialog" aria-label="命令面板" @keydown="onKeyDown">
    <div class="ph">
      <AppIcon name="search" />
      <input
        ref="inputRef"
        v-model="query"
        type="text"
        placeholder="输入任务、游戏空间或操作命令…"
      />
      <span class="kbd">ESC</span>
    </div>
    <div class="pl">
      <template v-if="filtered.length">
        <button
          v-for="(item, idx) in filtered"
          :key="item.id"
          type="button"
          class="pi"
          :class="{ on: idx === activeIdx }"
          @mouseenter="activeIdx = idx"
          @click="execute(item)"
        >
          <AppIcon :name="item.icon" size="sm" />
          <span>{{ item.label }}</span>
          <span class="kbd">{{ item.group }}</span>
        </button>
      </template>
      <div v-else class="empty" style="padding: 24px">
        <p>没有匹配的命令或任务</p>
      </div>
    </div>
    <div class="pf">
      <span>↑↓ 选择</span>
      <span>Enter 执行</span>
      <span>Esc 关闭</span>
    </div>
  </div>
</template>
