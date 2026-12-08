<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useAppStore } from "../stores/useAppStore";
import { useMarketStore } from "../stores/useMarketStore";
import AppIcon from "../components/ui/AppIcon.vue";

const app = useAppStore();
const marketStore = useMarketStore();

const newName = ref("");
const newUrl = ref("");
const adding = ref(false);

onMounted(() => {
  void marketStore.loadSources();
});

async function onAddSource() {
  if (!newUrl.value.trim()) {
    app.showToast("请输入 HTTPS 订阅源地址", "warn");
    return;
  }
  adding.value = true;
  try {
    const ok = await marketStore.addSource(newName.value.trim(), newUrl.value.trim());
    if (ok) {
      newName.value = "";
      newUrl.value = "";
    }
  } finally {
    adding.value = false;
  }
}
</script>

<template>
  <div class="scrim" @click="app.closeModal()" />
  <div class="dlg" style="--w: 560px" role="dialog" aria-label="下载源与订阅源管理">
    <div class="dlg-h">
      <AppIcon name="globe" />
      <div>
        <h3>下载线路与订阅源</h3>
        <p>切换星枢官方市场下载线路（CNB 国内高速 / GitHub 国际源）或管理第三方订阅源</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="app.closeModal()">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <div class="set-sec">
        <span class="overline">星枢官方市场下载线路（均强制校验 Ed25519 签名）</span>
        <div class="route">
          <button
            type="button"
            :class="{ on: marketStore.officialMirror !== 'github' }"
            @click="marketStore.saveMirror('cnb')"
          >
            <b><AppIcon name="zap" size="xs" />腾讯 CNB 国内高速源</b>
            <small>推荐国内网络使用，下载稳定快速</small>
          </button>
          <button
            type="button"
            :class="{ on: marketStore.officialMirror === 'github' }"
            @click="marketStore.saveMirror('github')"
          >
            <b><AppIcon name="globe" size="xs" />GitHub 国际官方源</b>
            <small>直连 GitHub Releases，适合海外或代理环境</small>
          </button>
        </div>
      </div>

      <div class="set-sec">
        <span class="overline">第三方 HTTPS 订阅源</span>
        <div class="row">
          <input v-model="newName" class="input sm" style="max-width: 140px" placeholder="源名称（可选）" />
          <input v-model="newUrl" class="input sm mono" placeholder="https://.../catalog.json" />
          <button type="button" class="btn sm primary" :disabled="adding" @click="onAddSource">
            添加
          </button>
        </div>

        <div v-if="marketStore.customSources.length" style="display: flex; flex-direction: column; gap: 6px; margin-top: 6px">
          <div v-for="s in marketStore.customSources" :key="s.id" class="src-row">
            <div style="min-width: 0; flex: 1">
              <div class="row" style="gap: 6px">
                <span style="font-weight: 500">{{ s.name }}</span>
                <span class="tag trust-3rd">第三方</span>
              </div>
              <div class="mono muted ellipsis" style="font-size: 11px">{{ s.url }}</div>
            </div>
            <button type="button" class="btn sm danger" @click="marketStore.deleteSource(s.id)">移除</button>
          </div>
        </div>
        <div v-else class="muted" style="font-size: 12px; padding: 6px 2px">
          当前未添加第三方订阅源，仅使用星枢官方市场。
        </div>
      </div>
    </div>

    <div class="dlg-f">
      <div class="r">
        <button type="button" class="btn primary" @click="app.closeModal()">完成</button>
      </div>
    </div>
  </div>
</template>
