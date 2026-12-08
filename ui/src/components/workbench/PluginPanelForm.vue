<script setup lang="ts">
import { computed } from "vue";
import type { PluginPanelComponent } from "../../api";
import { useFormStore } from "../../stores/useFormStore";
import AppIcon from "../ui/AppIcon.vue";
import AppSwitch from "../ui/AppSwitch.vue";
import KeybindBox from "../ui/KeybindBox.vue";

const formStore = useFormStore();

const panel = computed(() => formStore.activePluginPanel());
const snapshot = computed(() => formStore.pluginSnapshot);
const locked = computed(
  () =>
    formStore.pluginSaving ||
    ["stale", "unavailable", "ended"].includes(snapshot.value?.status || ""),
);

interface RenderGroup {
  id: string;
  title: string;
  items: PluginPanelComponent[];
}

const groups = computed<RenderGroup[]>(() => {
  const comps = panel.value?.definition?.components || [];
  const out: RenderGroup[] = [];
  const loose: PluginPanelComponent[] = [];

  for (const c of comps) {
    if (c.kind === "group") {
      const children = (c.children || []).filter(
        (ch) => ["toggle", "input", "select"].includes(ch.kind) && !!ch.event,
      );
      if (children.length > 0) {
        out.push({
          id: c.id,
          title: formStore.localePanelLabel(c.titleKey) || c.id,
          items: children,
        });
      }
    } else if (["toggle", "input", "select"].includes(c.kind) && c.event) {
      loose.push(c);
    }
  }
  if (loose.length > 0) {
    out.unshift({
      id: "general",
      title: formStore.localePanelLabel(panel.value?.definition?.titleKey) || "插件配置",
      items: loose,
    });
  }
  return out;
});

function splitParenHint(label: string): { title: string; hint: string } {
  const m = label.match(/^(.+?)[（(]([^）)]+)[）)]$/);
  if (!m) return { title: label, hint: "" };
  return { title: m[1]!.trim(), hint: m[2]!.trim() };
}

function isKeybind(comp: PluginPanelComponent, groupId: string): boolean {
  const id = (comp.id || "").toLowerCase();
  const field = (comp.field || "").toLowerCase();
  const gid = groupId.toLowerCase();
  return id.startsWith("key-") || field.startsWith("key-") || field.startsWith("key_") || gid.includes("key");
}

function compLabel(comp: PluginPanelComponent) {
  return splitParenHint(formStore.localePanelLabel(comp.titleKey) || comp.id);
}

function compValue(comp: PluginPanelComponent): unknown {
  if (!comp.field || !snapshot.value) return undefined;
  return snapshot.value.values?.[comp.field];
}

function selectOptionIdx(comp: PluginPanelComponent): number {
  const val = compValue(comp);
  const idx = (comp.options || []).findIndex((o) => JSON.stringify(o.value) === JSON.stringify(val));
  return idx >= 0 ? idx : 0;
}

function onSelectOption(comp: PluginPanelComponent, e: Event) {
  const idx = Number((e.target as HTMLSelectElement).value);
  const opt = (comp.options || [])[idx];
  if (opt) {
    void formStore.sendPluginSetting(comp, opt.value);
  }
}
</script>

<template>
  <div v-if="formStore.pluginLoading && !snapshot" class="empty">
    <p>正在同步插件配置…</p>
  </div>

  <template v-else>
    <div v-if="formStore.pluginError" class="banner err">
      <AppIcon name="err" size="sm" />
      <span>{{ formStore.pluginError }}</span>
      <button type="button" class="btn sm soft" @click="formStore.refreshPluginSettings()">重新读取</button>
    </div>

    <div v-if="!panel || !snapshot" class="empty">
      <p>当前未检测到提供配置面板的本地插件。</p>
      <button type="button" class="btn sm soft" @click="formStore.refreshPluginSettings()">重试刷新</button>
    </div>

    <div v-else-if="groups.length === 0" class="empty">
      <p>当前插件面板没有可修改的配置项。</p>
    </div>

    <div v-for="grp in groups" :key="grp.id">
      <div class="grp-h">
        <AppIcon :name="grp.id.toLowerCase().includes('key') ? 'keyboard' : 'sliders'" size="sm" />
        <b>{{ grp.title }}</b>
        <span class="overline">{{ grp.id.toLowerCase().includes("key") ? "KEYBINDS" : "PLUGIN" }}</span>
      </div>

      <div class="grp-b">
        <div v-for="comp in grp.items" :key="comp.id" class="frow">
          <div>
            <div class="fl">{{ compLabel(comp).title }}</div>
            <div v-if="compLabel(comp).hint || isKeybind(comp, grp.id)" class="fh">
              <template v-if="isKeybind(comp, grp.id)">
                {{ compLabel(comp).hint ? `${compLabel(comp).hint} · 点击键帽后按下目标按键` : "点击键帽后按下目标按键" }}
              </template>
              <template v-else>{{ compLabel(comp).hint }}</template>
            </div>
          </div>

          <div class="fc">
            <AppSwitch
              v-if="comp.kind === 'toggle'"
              :model-value="compValue(comp) === true"
              :disabled="locked"
              @update:model-value="(v) => formStore.sendPluginSetting(comp, v)"
            />

            <div v-else-if="comp.kind === 'select'" class="sel">
              <select
                :value="selectOptionIdx(comp)"
                :disabled="locked"
                @change="onSelectOption(comp, $event)"
              >
                <option
                  v-for="(opt, oIdx) in comp.options || []"
                  :key="oIdx"
                  :value="oIdx"
                >
                  {{ formStore.localePanelLabel(opt.labelKey) || String(opt.value) }}
                </option>
              </select>
              <AppIcon name="chev-d" size="sm" />
            </div>

            <KeybindBox
              v-else-if="isKeybind(comp, grp.id)"
              :model-value="String(compValue(comp) ?? '')"
              :disabled="locked"
              @update:model-value="(key) => formStore.sendPluginSetting(comp, key, `已将「${compLabel(comp).title}」修改为 ${key.toUpperCase()}`)"
            />

            <input
              v-else
              type="text"
              class="input"
              :value="String(compValue(comp) ?? '')"
              :disabled="locked"
              @change="formStore.sendPluginSetting(comp, ($event.target as HTMLInputElement).value)"
            />
          </div>
        </div>
      </div>
    </div>
  </template>
</template>
