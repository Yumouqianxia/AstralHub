<script setup lang="ts">
import { computed } from "vue";
import type { FieldDef, TaskState } from "../../api";
import { useConsoleStore } from "../../stores/useConsoleStore";
import AppIcon from "../ui/AppIcon.vue";
import AppSwitch from "../ui/AppSwitch.vue";

const props = defineProps<{
  task: TaskState;
}>();

const consoleStore = useConsoleStore();
const schema = computed(() => consoleStore.schemaMap[props.task.pluginTask || props.task.id] || null);

const visibleFields = computed<FieldDef[]>(() => {
  if (!schema.value) return [];
  return schema.value.fields.filter((f) => {
    if (!f.visibleWhen) return true;
    const cur = props.task.params[f.visibleWhen.field];
    return cur === f.visibleWhen.equals;
  });
});

function fieldVal(f: FieldDef): unknown {
  return props.task.params[f.key] !== undefined ? props.task.params[f.key] : f.default;
}

function updateField(f: FieldDef, rawVal: unknown) {
  if (f.type === "boolean") props.task.params[f.key] = Boolean(rawVal);
  else if (f.type === "integer") props.task.params[f.key] = parseInt(String(rawVal), 10) || 0;
  else if (f.type === "number") props.task.params[f.key] = parseFloat(String(rawVal)) || 0;
  else if (f.type === "select" && typeof f.default === "number") props.task.params[f.key] = Number(rawVal);
  else props.task.params[f.key] = rawVal;
  consoleStore.scheduleSave();
}
</script>

<template>
  <div v-if="schema">
    <div class="grp-h">
      <AppIcon name="sparkle" size="sm" />
      <b>{{ schema.title }}</b>
      <span class="overline">PARAMETERS</span>
    </div>
    <div v-if="schema.subtitle" class="grp-sub">{{ schema.subtitle }}</div>

    <div class="grp-b">
      <div v-if="visibleFields.length === 0" class="empty" style="padding: 20px">
        <p>该任务开箱即用，暂无额外参数。</p>
      </div>
      <div v-for="f in visibleFields" :key="f.key" class="frow">
        <div>
          <div class="fl">{{ f.label }}</div>
          <div v-if="f.description" class="fh">{{ f.description }}</div>
        </div>
        <div class="fc">
          <AppSwitch
            v-if="f.type === 'boolean'"
            :model-value="Boolean(fieldVal(f))"
            @update:model-value="(v) => updateField(f, v)"
          />
          <div v-else-if="f.type === 'select'" class="sel">
            <select
              :value="String(fieldVal(f))"
              @change="updateField(f, ($event.target as HTMLSelectElement).value)"
            >
              <option v-for="opt in f.options || []" :key="String(opt.value)" :value="String(opt.value)">
                {{ opt.label }}
              </option>
            </select>
            <AppIcon name="chev-d" size="sm" />
          </div>
          <input
            v-else-if="f.type === 'integer' || f.type === 'number'"
            type="number"
            class="input mono"
            style="max-width: 130px"
            :value="String(fieldVal(f) ?? 0)"
            :min="f.min"
            :max="f.max"
            :step="f.step ?? (f.type === 'integer' ? 1 : 0.1)"
            @change="updateField(f, ($event.target as HTMLInputElement).value)"
          />
          <input
            v-else
            type="text"
            class="input"
            :value="String(fieldVal(f) ?? '')"
            @change="updateField(f, ($event.target as HTMLInputElement).value)"
          />
        </div>
      </div>
    </div>
  </div>
</template>
