<script setup lang="ts">
import { computed, ref, watch } from "vue";
import type { OptionDef, WorkflowVariable } from "../../api";
import { equivalentValue, useFormStore, type WorkflowFormState } from "../../stores/useFormStore";
import AppIcon from "../ui/AppIcon.vue";
import AppSwitch from "../ui/AppSwitch.vue";

interface StructuredField {
  key: string;
  label: string;
  help?: string;
  type: "boolean" | "select" | "integer" | "number" | "chips" | "text";
  default: unknown;
  min?: number;
  max?: number;
  step?: number;
  unit?: string;
  options?: OptionDef[];
}

interface StructuredSchema {
  title: string;
  subtitle: string;
  icon: string;
  overline: string;
  fields: StructuredField[];
}

const ECHO_SUBSTATS: OptionDef[] = [
  "暴击", "暴击伤害", "攻击百分比", "攻击", "共鸣效率",
  "普攻伤害", "重击伤害", "共鸣技能伤害", "共鸣解放伤害", "生命百分比", "防御百分比",
].map((v) => ({ value: v, label: v }));

const MAIN_STATS: OptionDef[] = [
  "暴击", "暴击伤害", "攻击", "共鸣效率", "生命", "防御",
  "冷凝伤害加成", "热熔伤害加成", "导电伤害加成", "气动伤害加成", "衍射伤害加成", "湮灭伤害加成", "治疗效果加成",
].map((v) => ({ value: v, label: v }));

const STRUCTURED_SCHEMAS: Record<string, StructuredSchema> = {
  farm_options: {
    title: "4C Boss 声骸刷取配置",
    subtitle: "支持全部 10 种特殊 Boss 机制、开场无敌等待与死亡重进",
    icon: "zap",
    overline: "BOSS FARM",
    fields: [
      {
        key: "Category", label: "Boss 来源分类", type: "select", default: "boss",
        options: [
          { value: "boss", label: "强敌讨伐（索拉指南 · 常规 4C）" },
          { value: "nightmare", label: "梦魇强敌（索拉指南 · 梦魇 4C）" },
          { value: "weekly", label: "战歌重奏（周本 Boss）" },
          { value: "manual", label: "原地手动站位刷（不传送）" },
        ],
      },
      { key: "Ordinal", label: "索拉指南列表序号", help: "从上往下第几个 Boss（从 1 开始）", type: "integer", default: 1, min: 1, max: 30 },
      {
        key: "Profile", label: "特殊 Boss 机制适配", help: "刷特定 Boss 时请选择对应机制，其余选通用即可", type: "select", default: "Other",
        options: [
          { value: "Other", label: "通用 Boss（默认）" },
          { value: "Nightmare: Hecate", label: "梦魇·赫卡忒（Nightmare: Hecate）" },
          { value: "Lorelei", label: "罗蕾莱（Lorelei · 自动切夜晚）" },
          { value: "Sentry Construct", label: "异构武装（Sentry Construct）" },
          { value: "Fallacy of No Return", label: "无归的谬误（Fallacy of No Return）" },
          { value: "Lioness of Glory", label: "荣耀狮像（Lioness of Glory）" },
          { value: "Lady of the Sea", label: "海之女（Lady of the Sea）" },
          { value: "Fenrico", label: "芬莱克（Fenrico）" },
          { value: "Nameless Explorer", label: "无名探索者（Nameless Explorer）" },
          { value: "Hyvatia", label: "希瓦蒂亚（Hyvatia）" },
        ],
      },
      { key: "Rounds", label: "刷取次数（轮）", type: "integer", default: 20, min: 1, max: 10000 },
      { key: "CombatWait", label: "战斗前等待秒数", help: "应对开场动画无敌帧，建议 0~6 秒", type: "integer", default: 0, min: 0, max: 30, unit: "秒" },
      {
        key: "Level", label: "副本难度等级", help: "适用于周本及部分可调等级副本", type: "select", default: 80,
        options: [
          { value: 50, label: "50 级" },
          { value: 60, label: "60 级" },
          { value: 70, label: "70 级" },
          { value: 80, label: "80 级（默认）" },
          { value: 90, label: "90 级" },
        ],
      },
      {
        key: "Pickup", label: "战后声骸拾取方式", type: "select", default: "yolo",
        options: [
          { value: "yolo", label: "YOLO 视觉寻路吸收（推荐）" },
          { value: "walk", label: "直线前进寻路吸收" },
          { value: "circle", label: "原地绕圈拾取" },
        ],
      },
    ],
  },
  enhance_options: {
    title: "声骸强化与双暴筛选",
    subtitle: "自动强化并按双暴 / 有效词条筛选，出货自动暂停",
    icon: "sparkle",
    overline: "ENHANCE",
    fields: [
      { key: "RequireDoubleCrit", label: "要求双暴（暴击 + 暴伤）", type: "boolean", default: true },
      { key: "ValidBeforeFirstCrit", label: "出首暴前要求有效词条", type: "boolean", default: true },
      { key: "FirstMustBeValid", label: "第一条副词条必须有效", type: "boolean", default: true },
      { key: "MinCombinedCrit", label: "最低双暴总分阈值", type: "number", default: 13.8, min: 0, max: 40, step: 0.1 },
      { key: "MinFirstCrit", label: "最低首暴分阈值", type: "number", default: 6.9, min: 0, max: 25, step: 0.1 },
      { key: "MinValidStats", label: "最少有效词条数", help: "范围 0 ~ 5 条", type: "integer", default: 3, min: 0, max: 5 },
      { key: "PauseAfterSuccess", label: "强化出货后自动暂停", help: "达标后暂停等待人工查看锁定", type: "boolean", default: true },
      { key: "ValidStats", label: "有效副词条列表", help: "点击切换参与判定的有效副词条", type: "chips", default: ["暴击", "暴击伤害", "攻击百分比"], options: ECHO_SUBSTATS },
    ],
  },
  change_options: {
    title: "0 级声骸主属性重构",
    subtitle: "请先在游戏内打开筛选好的声骸背包界面",
    icon: "sparkle",
    overline: "REFORGE",
    fields: [
      { key: "TargetStat", label: "目标主属性", type: "select", default: "暴击", options: MAIN_STATS },
      { key: "Limit", label: "最大重构次数", help: "填 0 表示处理全部 0 级声骸", type: "integer", default: 0, min: 0, max: 500 },
    ],
  },
  merge_five_options: {
    title: "数据坞五合一融合配置",
    subtitle: "选择融合模式；保留规则默认沿用当前配置",
    icon: "layers",
    overline: "MERGE",
    fields: [
      {
        key: "Mode", label: "融合方式", type: "select", default: "five-to-one",
        options: [
          { value: "five-to-one", label: "数据坞按套装五合一融合" },
          { value: "discarded", label: "弃置声骸批量融合（100/100 自动清包）" },
        ],
      },
    ],
  },
};

const props = defineProps<{
  workflowId: string;
  form: WorkflowFormState;
  variable: WorkflowVariable;
  value: unknown;
}>();

const formStore = useFormStore();
const schema = computed(() => STRUCTURED_SCHEMAS[props.variable.parameter.id] || null);
const disabled = computed(() => !!props.form.conflict);

const baseObj = computed<Record<string, unknown>>(() => {
  return props.value && typeof props.value === "object" && !Array.isArray(props.value)
    ? { ...(props.value as Record<string, unknown>) }
    : {};
});

const knownKeys = computed(() => new Set((schema.value?.fields || []).map((f) => f.key)));

const extraScalars = computed(() => {
  const list: Array<{ key: string; value: unknown }> = [];
  for (const [k, v] of Object.entries(baseObj.value)) {
    if (knownKeys.value.has(k)) continue;
    if (typeof v === "boolean" || typeof v === "number" || typeof v === "string") {
      list.push({ key: k, value: v });
    }
  }
  return list;
});

const nestedExtra = computed<Record<string, unknown>>(() => {
  const obj: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(baseObj.value)) {
    if (knownKeys.value.has(k)) continue;
    if (typeof v !== "boolean" && typeof v !== "number" && typeof v !== "string") {
      obj[k] = v;
    }
  }
  return obj;
});

const showAdvancedJson = computed(() => {
  if (props.variable.parameter.id === "merge_five_options") return false;
  return Object.keys(nestedExtra.value).length > 0 || (!schema.value && Object.keys(baseObj.value).length === 0);
});

const rawJsonText = ref("");
const jsonErr = ref("");

watch(
  [nestedExtra, () => props.value],
  () => {
    const src = Object.keys(nestedExtra.value).length > 0 ? nestedExtra.value : props.value ?? {};
    rawJsonText.value = JSON.stringify(src, null, 2);
    jsonErr.value = "";
  },
  { immediate: true },
);

function updateKey(key: string, nextVal: unknown, immediate = false) {
  const latest = formStore.getParameterValue(props.form, props.variable);
  const merged =
    latest && typeof latest === "object" && !Array.isArray(latest)
      ? { ...(latest as Record<string, unknown>) }
      : { ...baseObj.value };
  merged[key] = nextVal;
  formStore.commitWorkflowDraft(props.workflowId, props.variable, merged, { immediate });
}

function fieldValue(f: StructuredField): unknown {
  return Object.hasOwn(baseObj.value, f.key) ? baseObj.value[f.key] : f.default;
}

function isChipSelected(f: StructuredField, optVal: unknown): boolean {
  const arr = fieldValue(f);
  return Array.isArray(arr) && arr.some((v) => equivalentValue(v, optVal));
}

function toggleChip(f: StructuredField, optVal: unknown) {
  const arr = Array.isArray(fieldValue(f)) ? [...(fieldValue(f) as unknown[])] : [];
  const exists = arr.some((v) => equivalentValue(v, optVal));
  const next = exists ? arr.filter((v) => !equivalentValue(v, optVal)) : [...arr, optVal];
  updateKey(f.key, next, true);
}

function onSelectChange(f: StructuredField, e: Event) {
  const idx = Number((e.target as HTMLSelectElement).value);
  const opt = (f.options || [])[idx];
  if (opt) updateKey(f.key, opt.value, true);
}

function selectIndex(f: StructuredField): number {
  const val = fieldValue(f);
  const idx = (f.options || []).findIndex((o) => equivalentValue(o.value, val));
  return idx >= 0 ? idx : 0;
}

function onNumberChange(key: string, integer: boolean, e: Event) {
  const el = e.target as HTMLInputElement;
  const num = integer ? parseInt(el.value, 10) : Number(el.value);
  if (!Number.isFinite(num) || !el.checkValidity()) {
    formStore.markInvalid(props.workflowId, props.variable.parameter.id);
    el.reportValidity();
    return;
  }
  updateKey(key, num, false);
}

function onAdvancedJsonChange() {
  try {
    const parsed = JSON.parse(rawJsonText.value);
    jsonErr.value = "";
    if (schema.value || Object.keys(baseObj.value).length > 0) {
      const latest = formStore.getParameterValue(props.form, props.variable);
      const merged =
        latest && typeof latest === "object" && !Array.isArray(latest) && parsed && typeof parsed === "object"
          ? { ...(latest as Record<string, unknown>), ...(parsed as Record<string, unknown>) }
          : parsed;
      formStore.commitWorkflowDraft(props.workflowId, props.variable, merged);
    } else {
      formStore.commitWorkflowDraft(props.workflowId, props.variable, parsed);
    }
  } catch {
    jsonErr.value = "请输入有效的 JSON 格式";
  }
}

const cardTitle = computed(() => {
  if (schema.value) return schema.value.title;
  return String(props.variable.parameter.label || props.variable.parameter.id).replace(/\s*JSON\s*$/i, "").trim();
});
</script>

<template>
  <div>
    <div class="grp-h">
      <AppIcon :name="schema?.icon || 'sliders'" size="sm" />
      <b>{{ cardTitle }}</b>
      <span class="overline">{{ schema?.overline || "OPTIONS" }}</span>
    </div>
    <div v-if="schema?.subtitle || variable.parameter.description" class="grp-sub">
      {{ schema?.subtitle || variable.parameter.description }}
    </div>

    <div class="grp-b">
      <template v-if="schema">
        <div
          v-for="f in schema.fields"
          :key="f.key"
          class="frow"
          :class="{ stack: f.type === 'chips' }"
        >
          <div>
            <div class="fl">{{ f.label }}</div>
            <div v-if="f.help" class="fh">{{ f.help }}</div>
          </div>
          <div class="fc">
            <AppSwitch
              v-if="f.type === 'boolean'"
              :model-value="!!fieldValue(f)"
              :disabled="disabled"
              @update:model-value="(v) => updateKey(f.key, v, true)"
            />
            <div v-else-if="f.type === 'select'" class="sel">
              <select :value="selectIndex(f)" :disabled="disabled" @change="onSelectChange(f, $event)">
                <option v-for="(opt, idx) in f.options || []" :key="idx" :value="idx">
                  {{ opt.label }}
                </option>
              </select>
              <AppIcon name="chev-d" size="sm" />
            </div>
            <div v-else-if="f.type === 'integer' || f.type === 'number'" class="row" style="width: 100%; justify-content: flex-end">
              <input
                type="number"
                class="input mono"
                style="max-width: 130px"
                :value="String(fieldValue(f) ?? 0)"
                :min="f.min"
                :max="f.max"
                :step="f.step ?? (f.type === 'integer' ? 1 : 0.1)"
                :disabled="disabled"
                @change="onNumberChange(f.key, f.type === 'integer', $event)"
              />
              <span v-if="f.unit" class="muted" style="font-size: 11px">{{ f.unit }}</span>
            </div>
            <div v-else-if="f.type === 'chips'" class="chips">
              <button
                v-for="opt in f.options || []"
                :key="String(opt.value)"
                type="button"
                class="chip"
                :class="{ on: isChipSelected(f, opt.value) }"
                :disabled="disabled"
                @click="toggleChip(f, opt.value)"
              >
                {{ opt.label }}
              </button>
            </div>
            <input
              v-else
              type="text"
              class="input"
              :value="String(fieldValue(f) ?? '')"
              :disabled="disabled"
              @change="updateKey(f.key, ($event.target as HTMLInputElement).value)"
            />
          </div>
        </div>
      </template>

      <div v-for="extra in extraScalars" :key="extra.key" class="frow">
        <div class="fl">{{ extra.key }}</div>
        <div class="fc">
          <AppSwitch
            v-if="typeof extra.value === 'boolean'"
            :model-value="extra.value"
            :disabled="disabled"
            @update:model-value="(v) => updateKey(extra.key, v, true)"
          />
          <input
            v-else-if="typeof extra.value === 'number'"
            type="number"
            class="input mono"
            style="max-width: 130px"
            :value="extra.value"
            :step="Number.isInteger(extra.value) ? 1 : 0.1"
            :disabled="disabled"
            @change="onNumberChange(extra.key, Number.isInteger(extra.value), $event)"
          />
          <input
            v-else
            type="text"
            class="input"
            :value="String(extra.value)"
            :disabled="disabled"
            @change="updateKey(extra.key, ($event.target as HTMLInputElement).value)"
          />
        </div>
      </div>

      <details v-if="showAdvancedJson" style="border-top: 1px solid var(--border-subtle)">
        <summary style="padding: 10px 14px; font-size: 12px; color: var(--text-tertiary); cursor: pointer">
          高级扩展规则（JSON，可选）
        </summary>
        <div style="padding: 0 14px 12px">
          <textarea
            v-model="rawJsonText"
            class="input mono"
            rows="4"
            :disabled="disabled"
            @change="onAdvancedJsonChange"
          />
          <div v-if="jsonErr" style="margin-top: 4px; font-size: 11px; color: var(--danger)">
            {{ jsonErr }}
          </div>
        </div>
      </details>
    </div>
  </div>
</template>
