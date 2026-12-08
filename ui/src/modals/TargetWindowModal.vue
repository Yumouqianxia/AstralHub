<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { transport, type LiveDesktopWindow, type YottaTargetItem } from "../api";
import { useAppStore } from "../stores/useAppStore";
import { useConsoleStore } from "../stores/useConsoleStore";
import { useFormStore } from "../stores/useFormStore";
import AppIcon from "../components/ui/AppIcon.vue";

const app = useAppStore();
const consoleStore = useConsoleStore();
const formStore = useFormStore();

const loadingTargets = ref(false);
const scanning = ref(false);
const saving = ref(false);
const liveWindows = ref<LiveDesktopWindow[]>([]);
const selectedWinIdx = ref<number | null>(null);

// Form fields — CRITICAL: windowTitle MUST preserve exact trailing spaces (e.g. "鸣潮  ")
const label = ref("");
const slot = ref("window-target");
const windowTitle = ref("");
const windowTitleMatch = ref<"exact" | "regex">("exact");
const windowClass = ref("");
const executable = ref("");
const captureBackend = ref<"wgc" | "gdi">("wgc");
const inputBackend = ref<"postmessage" | "sendinput">("postmessage");

const trailingSpacesCount = computed(() => {
  const m = windowTitle.value.match(/(\s+)$/);
  return m ? m[1]!.length : 0;
});

function parseProfile(t: YottaTargetItem) {
  try {
    return typeof t.profile === "string" ? JSON.parse(t.profile) : t.profile || {};
  } catch {
    return {};
  }
}

async function loadExistingTargets() {
  loadingTargets.value = true;
  try {
    await consoleStore.refreshTargets(true);
  } finally {
    loadingTargets.value = false;
  }
}

async function scanLiveWindows() {
  scanning.value = true;
  try {
    const res = await transport.scanWindows();
    liveWindows.value = res.windows;
    if (!liveWindows.value.length) {
      app.showToast("未扫描到可见窗口，请确认游戏已启动", "warn");
    }
  } catch (err) {
    app.showToast(`扫描窗口失败：${err instanceof Error ? err.message : String(err)}`, "error");
  } finally {
    scanning.value = false;
  }
}

function pickWindow(w: LiveDesktopWindow, idx: number) {
  selectedWinIdx.value = idx;
  if (!label.value.trim()) {
    label.value = consoleStore.activeGame?.name || w.title.trim();
  }
  if (!slot.value.trim()) {
    slot.value = "window-target";
  }
  // Preserve exact title including trailing spaces!
  windowTitle.value = w.title;
  windowTitleMatch.value = "exact";
  windowClass.value = w.className || "";
  executable.value = w.executable || "";
  app.showToast(`已填入窗口「${w.title.trim()}」信息`);
}

function editTarget(t: YottaTargetItem) {
  const prof = parseProfile(t);
  const appItem = (consoleStore.targetsCache.applications || []).find((a) => a.slot === prof.applicationSlot);
  label.value = t.label || "";
  slot.value = t.slot || "";
  // Preserve exact title including trailing spaces!
  windowTitle.value = prof.windowTitle || "";
  windowTitleMatch.value = prof.windowTitleMatch === "regex" ? "regex" : "exact";
  windowClass.value = prof.windowClass || "";
  executable.value = appItem?.executable || "";
  captureBackend.value = prof.captureBackend === "gdi" ? "gdi" : "wgc";
  inputBackend.value = prof.inputBackend === "sendinput" ? "sendinput" : "postmessage";
}

async function bindExistingSlot(targetSlot: string) {
  const wfIds = [...consoleStore.activeGameWorkflowIds];
  if (!wfIds.length) {
    app.showToast("当前游戏空间没有可绑定的工作流任务", "warn");
    return;
  }
  try {
    await consoleStore.flushSave();
    const res = await transport.bindTargetToWorkflows(wfIds, targetSlot);
    formStore.clearAllWorkflowForms();
    await consoleStore.pollOnce();
    app.showToast(`已将目标「${targetSlot}」绑定到当前游戏 ${res.boundCount || 0} 条工作流`);
    if (res.failures?.length) {
      app.showToast(`部分工作流绑定提示：${res.failures[0]}`, "warn");
    }
  } catch (err) {
    app.showToast(`绑定失败：${err instanceof Error ? err.message : String(err)}`, "error");
  }
}

async function saveAndBind() {
  if (!executable.value.trim()) {
    app.showToast("请先扫描选择游戏窗口或填写主程序 .exe 路径", "warn");
    return;
  }
  saving.value = true;
  try {
    await consoleStore.flushSave();
    const frozenWfIds = [...consoleStore.activeGameWorkflowIds];
    const res = await transport.saveDesktopTarget({
      label: label.value.trim(),
      slot: slot.value.trim(),
      windowTitle: windowTitle.value, // DO NOT TRIM!
      windowTitleMatch: windowTitleMatch.value,
      windowClass: windowClass.value.trim(),
      executable: executable.value.trim(),
      captureBackend: captureBackend.value,
      inputBackend: inputBackend.value,
      bindWorkflowIds: frozenWfIds,
    });
    formStore.clearAllWorkflowForms();
    await loadExistingTargets();
    await consoleStore.pollOnce();
    app.showToast(
      `目标「${res.slot}」已保存${res.boundCount ? `并绑定到 ${res.boundCount} 条工作流` : ""}`,
    );
    if (res.warning) {
      app.showToast(res.warning, "warn");
    }
    if (res.bindFailures?.length) {
      app.showToast(`部分绑定提示：${res.bindFailures[0]}`, "warn");
    }
  } catch (err) {
    app.showToast(`保存目标窗口失败：${err instanceof Error ? err.message : String(err)}`, "error");
  } finally {
    saving.value = false;
  }
}

async function deleteSlot(targetSlot: string) {
  if (!window.confirm(`确定删除目标窗口「${targetSlot}」吗？`)) return;
  try {
    await transport.deleteTarget(targetSlot);
    formStore.clearAllWorkflowForms();
    await loadExistingTargets();
    app.showToast(`已删除目标「${targetSlot}」`, "warn");
  } catch (err) {
    app.showToast(`删除失败：${err instanceof Error ? err.message : String(err)}`, "error");
  }
}

function visualizeTrailingSpaces(title: string): { main: string; spaces: string } {
  const m = title.match(/^(.*?)(\s+)$/);
  if (!m) return { main: title, spaces: "" };
  return { main: m[1]!, spaces: "·".repeat(m[2]!.length) };
}

onMounted(() => {
  void loadExistingTargets();
  void scanLiveWindows();
});
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="dlg split-dlg" style="--w: 820px; height: 600px" role="dialog" aria-label="目标窗口管理">
    <div class="dlg-h">
      <AppIcon name="monitor" />
      <div>
        <h3>目标窗口管理与绑定</h3>
        <p>扫描运行中的桌面游戏窗口并一键绑定到当前游戏空间的全部工作流（完整保留窗口标题尾部空格）</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <!-- Left: Scanned Live Desktop Windows -->
      <div class="tw-left">
        <div class="tw-lh">
          <span class="overline grow">运行中的桌面窗口</span>
          <button type="button" class="btn sm soft" :disabled="scanning" @click="scanLiveWindows">
            <AppIcon name="scan" size="xs" />
            <span>{{ scanning ? "扫描中…" : "重新扫描" }}</span>
          </button>
        </div>

        <div class="tw-list">
          <div v-if="scanning && !liveWindows.length" class="empty" style="padding: 20px">
            <p>正在扫描桌面窗口…</p>
          </div>
          <div v-else-if="!liveWindows.length" class="empty" style="padding: 20px">
            <p>未扫描到可见窗口，请确认游戏已启动后点击重新扫描。</p>
          </div>

          <button
            v-for="(w, idx) in liveWindows"
            :key="`${w.title}-${w.pid || idx}`"
            type="button"
            class="win-item"
            :class="{ on: selectedWinIdx === idx }"
            @click="pickWindow(w, idx)"
          >
            <span class="wi">{{ (w.processName || "W").slice(0, 2).toUpperCase() }}</span>
            <div class="wt">
              <span>{{ visualizeTrailingSpaces(w.title).main }}<span v-if="visualizeTrailingSpaces(w.title).spaces" class="ws-sp" title="尾部空格">{{ visualizeTrailingSpaces(w.title).spaces }}</span></span>
            </div>
            <div class="ws">{{ w.processName || "-" }} · {{ w.className || "Window" }}</div>
          </button>
        </div>
      </div>

      <!-- Right: Target Form + Existing Slots -->
      <div class="tw-right">
        <div>
          <div class="grp-h">
            <AppIcon name="sliders" size="sm" />
            <b>目标窗口配置</b>
            <span class="overline">DESKTOP TARGET</span>
          </div>

          <div class="f-grid">
            <div class="fld">
              <label>显示名称</label>
              <input v-model="label" class="input sm" placeholder="如 鸣潮" />
            </div>
            <div class="fld">
              <label>目标槽位 ID</label>
              <input v-model="slot" class="input sm mono" placeholder="window-target" />
            </div>
            <div class="fld full">
              <label class="row">
                <span>窗口标题（原样保留尾部空格）</span>
                <span v-if="trailingSpacesCount > 0" class="badge st-paused">
                  含 {{ trailingSpacesCount }} 个尾部空格（已保留）
                </span>
              </label>
              <input
                v-model="windowTitle"
                class="input sm mono"
                placeholder='例如 "鸣潮  "（请勿删除尾部空格）'
              />
            </div>
            <div class="fld">
              <label>标题匹配方式</label>
              <div class="sel sm">
                <select v-model="windowTitleMatch">
                  <option value="exact">精确匹配 (exact)</option>
                  <option value="regex">正则匹配 (regex)</option>
                </select>
                <AppIcon name="chev-d" size="xs" />
              </div>
            </div>
            <div class="fld">
              <label>窗口类名（可选）</label>
              <input v-model="windowClass" class="input sm mono" placeholder="UnrealWindow" />
            </div>
            <div class="fld full">
              <label>主程序路径 (.exe)</label>
              <input v-model="executable" class="input sm mono" placeholder="D:\...\Client-Win64-Shipping.exe" />
            </div>
            <div class="fld">
              <label>截图方式</label>
              <div class="sel sm">
                <select v-model="captureBackend">
                  <option value="wgc">WGC 后台截图（推荐）</option>
                  <option value="gdi">GDI 兼容模式</option>
                </select>
                <AppIcon name="chev-d" size="xs" />
              </div>
            </div>
            <div class="fld">
              <label>输入方式</label>
              <div class="sel sm">
                <select v-model="inputBackend">
                  <option value="postmessage">PostMessage 后台输入（推荐）</option>
                  <option value="sendinput">SendInput 前台输入</option>
                </select>
                <AppIcon name="chev-d" size="xs" />
              </div>
            </div>
          </div>
        </div>

        <!-- Existing Configured Targets -->
        <div>
          <div class="grp-h">
            <AppIcon name="layers" size="sm" />
            <b>已保存的目标槽位（{{ consoleStore.targetsCache.targets.length }}）</b>
          </div>

          <div class="grp-b">
            <div v-if="loadingTargets" class="empty" style="padding: 16px"><p>读取中…</p></div>
            <div v-else-if="!consoleStore.targetsCache.targets.length" class="empty" style="padding: 16px">
              <p>尚未配置任何目标窗口，请在左侧点击已运行的游戏窗口填入后保存。</p>
            </div>
            <div v-for="t in consoleStore.targetsCache.targets" :key="t.slot" class="plan-item">
              <span class="badge st-done">{{ t.slot }}</span>
              <div style="min-width: 0">
                <div class="pn">{{ t.label || t.slot }}</div>
                <div class="ps">
                  窗口："{{ parseProfile(t).windowTitle || "(未填)" }}" · {{ parseProfile(t).captureBackend || "wgc" }}/{{ parseProfile(t).inputBackend || "postmessage" }}
                </div>
              </div>
              <div class="row" style="gap: 4px">
                <button type="button" class="btn sm soft" @click="bindExistingSlot(t.slot)">绑定</button>
                <button type="button" class="btn sm ghost" @click="editTarget(t)">编辑</button>
                <button type="button" class="btn sm danger" @click="deleteSlot(t.slot)">删除</button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <div class="dlg-f">
      <div class="hint">
        <AppIcon name="info" size="xs" />
        <span>保存后将自动重载本地 Yotta 引擎并绑定当前游戏全部工作流</span>
      </div>
      <div class="r">
        <button type="button" class="btn secondary" @click="app.closeModal()">关闭</button>
        <button type="button" class="btn primary" :disabled="saving" @click="saveAndBind">
          {{ saving ? "保存并重载引擎中…" : "保存并绑定到当前游戏全部任务" }}
        </button>
      </div>
    </div>
  </div>
</template>
