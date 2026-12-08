<script setup lang="ts">
import { computed, watch } from "vue";
import type { TaskState, WorkflowParamBlock, WorkflowVariable } from "../../api";
import { useAppStore } from "../../stores/useAppStore";
import { equivalentValue, useFormStore } from "../../stores/useFormStore";
import AppIcon from "../ui/AppIcon.vue";
import AppSwitch from "../ui/AppSwitch.vue";
import StructuredJsonCard from "./StructuredJsonCard.vue";

const props = defineProps<{
  task: TaskState;
}>();

const app = useAppStore();
const formStore = useFormStore();

const workflowId = computed(() => props.task.workflowId || "");
const form = computed(() => (workflowId.value ? formStore.ensureForm(workflowId.value) : null));

watch(
  workflowId,
  (id) => {
    if (!id) return;
    const f = formStore.ensureForm(id);
    if (!f.data && !f.loading) {
      void formStore.refreshWorkflowForm(id);
    }
  },
  { immediate: true },
);

const hasMissingTarget = computed(() => {
  const f = form.value;
  if (!f?.data?.targets?.length) return false;
  return f.data.targets.some((role) => {
    const key = `@target/${role.id}`;
    const cur = Object.hasOwn(f.draft, key)
      ? f.draft[key]
      : Object.hasOwn(f.data?.values || {}, key)
        ? f.data?.values[key]
        : "";
    return !cur;
  });
});

const STRUCTURED_IDS = new Set(["farm_options", "enhance_options", "change_options", "merge_five_options"]);

function shouldShowVariable(variable: WorkflowVariable, byId: Map<string, WorkflowVariable>): boolean {
  const f = form.value;
  if (!f) return true;
  const param = variable.parameter;
  if (param.visibleWhen) {
    const dep = byId.get(param.visibleWhen.parameterId);
    if (!dep || !equivalentValue(formStore.getParameterValue(f, dep), param.visibleWhen.equals)) {
      return false;
    }
    return true;
  }
  if (param.id === "farm_options" && byId.has("echo_mode")) {
    const mode = String(formStore.getParameterValue(f, byId.get("echo_mode")!) || "").toLowerCase();
    if (mode.startsWith("nightmare")) return false;
  }
  if (byId.has("manage_mode")) {
    const mode = String(formStore.getParameterValue(f, byId.get("manage_mode")!) || "").toLowerCase();
    if (param.id === "merge_five_options" && mode !== "merge_five") return false;
    if (param.id === "enhance_options" && mode !== "enhance") return false;
    if (param.id === "change_options" && mode !== "change") return false;
  }
  return true;
}

type RenderGroup =
  | { kind: "json"; key: string; variable: WorkflowVariable }
  | { kind: "card"; key: string; title: string; subtitle: string; items: WorkflowVariable[] };

const renderGroups = computed<RenderGroup[]>(() => {
  const f = form.value;
  if (!f?.data) return [];
  const variables = f.data.variables || [];
  const blocks = f.data.blocks || [];
  const byId = new Map(variables.map((v) => [v.parameter.id, v]));

  const ordered: Array<{ order: number; kind: "block"; block: WorkflowParamBlock } | { order: number; kind: "var"; variable: WorkflowVariable }> = [
    ...blocks.map((block) => ({ order: block.order || 0, kind: "block" as const, block })),
    ...variables.map((variable) => ({ order: variable.parameter.order || 0, kind: "var" as const, variable })),
  ].sort((a, b) => a.order - b.order);

  const out: RenderGroup[] = [];
  let currentCard: Extract<RenderGroup, { kind: "card" }> | null = null;
  let pendingTitle = "";
  let pendingSub = "";

  for (const entry of ordered) {
    if (entry.kind === "block") {
      currentCard = null;
      if (entry.block.kind === "separator") {
        pendingTitle = "";
        pendingSub = "";
      } else {
        pendingTitle = entry.block.label || "";
        pendingSub = entry.block.description || "";
      }
      continue;
    }

    const v = entry.variable;
    if (!shouldShowVariable(v, byId)) continue;
    const val = formStore.getParameterValue(f, v);
    const isJson =
      String(v.type || "").includes("json") ||
      STRUCTURED_IDS.has(v.parameter.id) ||
      (val !== null && typeof val === "object" && !Array.isArray(val));

    if (isJson) {
      currentCard = null;
      pendingTitle = "";
      pendingSub = "";
      out.push({ kind: "json", key: `json-${v.parameter.id}`, variable: v });
      continue;
    }

    const groupTitle = (pendingTitle || v.parameter.group || props.task.title || "运行参数")
      .replace(/（对齐\s*ok-ww[^）]*）/gi, "")
      .trim();

    if (!currentCard || (v.parameter.group && currentCard.title !== groupTitle)) {
      currentCard = {
        kind: "card",
        key: `card-${out.length}-${groupTitle}`,
        title: groupTitle,
        subtitle: pendingTitle ? pendingSub : "",
        items: [],
      };
      out.push(currentCard);
      pendingTitle = "";
      pendingSub = "";
    }
    currentCard.items.push(v);
  }
  return out;
});

function reloadConflict() {
  if (!workflowId.value) return;
  void formStore.refreshWorkflowForm(workflowId.value, true);
}

function cleanLabel(v: WorkflowVariable): string {
  return String(v.parameter.label || v.parameter.id).replace(/\s*JSON\s*$/i, "").trim();
}

function getVal(v: WorkflowVariable): unknown {
  return form.value ? formStore.getParameterValue(form.value, v) : v.default;
}

function selectIdx(v: WorkflowVariable): number {
  const val = getVal(v);
  const idx = (v.parameter.options || []).findIndex((o) => equivalentValue(o.value, val));
  return idx >= 0 ? idx : 0;
}

function onSelect(v: WorkflowVariable, e: Event) {
  const idx = Number((e.target as HTMLSelectElement).value);
  const opt = (v.parameter.options || [])[idx];
  if (opt) {
    formStore.commitWorkflowDraft(workflowId.value, v, opt.value, { immediate: true });
  }
}

function toggleMulti(v: WorkflowVariable, optVal: unknown) {
  const cur = Array.isArray(getVal(v)) ? [...(getVal(v) as unknown[])] : [];
  const exists = cur.some((x) => equivalentValue(x, optVal));
  const next = exists ? cur.filter((x) => !equivalentValue(x, optVal)) : [...cur, optVal];
  formStore.commitWorkflowDraft(workflowId.value, v, next, { immediate: true });
}

function isMultiOn(v: WorkflowVariable, optVal: unknown): boolean {
  const cur = getVal(v);
  return Array.isArray(cur) && cur.some((x) => equivalentValue(x, optVal));
}

function isDurationMs(v: WorkflowVariable): boolean {
  return String(v.type || "").includes("duration-milliseconds") || /_ms$/i.test(v.parameter.id);
}

function isIntVar(v: WorkflowVariable): boolean {
  return String(v.type || "").includes("int") || isDurationMs(v) || Number.isInteger(v.default);
}

function onNumChange(v: WorkflowVariable, e: Event) {
  const el = e.target as HTMLInputElement;
  const num = isIntVar(v) ? parseInt(el.value, 10) : Number(el.value);
  if (!Number.isFinite(num) || !el.checkValidity()) {
    formStore.markInvalid(workflowId.value, v.parameter.id);
    el.reportValidity();
    return;
  }
  formStore.commitWorkflowDraft(workflowId.value, v, num);
}
</script>

<template>
  <template v-if="form">
    <div v-if="form.loading && !form.data" class="empty">
      <p>正在读取任务参数…</p>
    </div>

    <div v-else-if="!form.data" class="empty">
      <p>{{ form.error || "暂时无法读取任务参数，请确认本地 Yotta 引擎已在线。" }}</p>
      <button type="button" class="btn sm soft" @click="formStore.refreshWorkflowForm(workflowId)">
        重试读取
      </button>
    </div>

    <template v-else>
      <div v-if="form.conflict" class="banner warn">
        <AppIcon name="alert" size="sm" />
        <span>该任务参数已在 Yotta 引擎中更新，自动保存已暂停，请重新读取后再修改。</span>
        <button type="button" class="btn sm soft" @click="reloadConflict">重新读取参数</button>
      </div>
      <div v-else-if="form.error" class="banner err">
        <AppIcon name="err" size="sm" />
        <span>参数同步提示：{{ form.error }}</span>
      </div>

      <div v-if="hasMissingTarget" class="banner warn">
        <AppIcon name="monitor" size="sm" />
        <span>当前任务尚未绑定游戏目标窗口，请点击「配置目标窗口」统一扫描并一键绑定。</span>
        <button type="button" class="btn sm soft" @click="app.openModal('target')">配置目标窗口</button>
      </div>

      <div v-if="renderGroups.length === 0" class="empty" style="padding: 24px">
        <p>这条任务开箱即用，暂无需要调整的运行参数。</p>
      </div>

      <template v-for="grp in renderGroups" :key="grp.key">
        <StructuredJsonCard
          v-if="grp.kind === 'json'"
          :workflow-id="workflowId"
          :form="form"
          :variable="grp.variable"
          :value="getVal(grp.variable)"
        />

        <div v-else>
          <div class="grp-h">
            <AppIcon name="sliders" size="sm" />
            <b>{{ grp.title }}</b>
            <span class="overline">PARAMETERS</span>
          </div>
          <div v-if="grp.subtitle" class="grp-sub">{{ grp.subtitle }}</div>

          <div class="grp-b">
            <div
              v-for="v in grp.items"
              :key="v.parameter.id"
              class="frow"
              :class="{ stack: v.parameter.control === 'multiselect' }"
            >
              <div>
                <div class="fl">{{ cleanLabel(v) }}</div>
                <div v-if="v.parameter.description" class="fh">{{ v.parameter.description }}</div>
              </div>

              <div class="fc">
                <div v-if="v.parameter.control === 'select'" class="sel">
                  <select :value="selectIdx(v)" :disabled="form.conflict" @change="onSelect(v, $event)">
                    <option v-for="(opt, idx) in v.parameter.options || []" :key="idx" :value="idx">
                      {{ opt.label }}
                    </option>
                  </select>
                  <AppIcon name="chev-d" size="sm" />
                </div>

                <div v-else-if="v.parameter.control === 'multiselect'" class="chips">
                  <button
                    v-for="opt in v.parameter.options || []"
                    :key="String(opt.value)"
                    type="button"
                    class="chip"
                    :class="{ on: isMultiOn(v, opt.value) }"
                    :disabled="form.conflict"
                    @click="toggleMulti(v, opt.value)"
                  >
                    {{ opt.label }}
                  </button>
                </div>

                <AppSwitch
                  v-else-if="typeof getVal(v) === 'boolean'"
                  :model-value="Boolean(getVal(v))"
                  :disabled="form.conflict"
                  @update:model-value="(val) => formStore.commitWorkflowDraft(workflowId, v, val, { immediate: true })"
                />

                <div v-else-if="typeof getVal(v) === 'number'" class="row" style="width: 100%; justify-content: flex-end">
                  <input
                    type="number"
                    class="input mono"
                    style="max-width: 130px"
                    :value="String(getVal(v) ?? 0)"
                    :min="v.parameter.minimum"
                    :max="v.parameter.maximum"
                    :step="isIntVar(v) ? 1 : 0.1"
                    :disabled="form.conflict"
                    @change="onNumChange(v, $event)"
                  />
                  <span v-if="isDurationMs(v)" class="muted" style="font-size: 11px">ms</span>
                </div>

                <input
                  v-else
                  type="text"
                  class="input"
                  :value="String(getVal(v) ?? '')"
                  :required="!!v.parameter.required"
                  :disabled="form.conflict"
                  @change="formStore.commitWorkflowDraft(workflowId, v, ($event.target as HTMLInputElement).value)"
                />
              </div>
            </div>
          </div>
        </div>
      </template>
    </template>
  </template>
</template>
