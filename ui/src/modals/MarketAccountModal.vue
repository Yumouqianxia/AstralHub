<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import { transport } from "../api";
import { useAppStore } from "../stores/useAppStore";
import { useMarketStore } from "../stores/useMarketStore";
import AppIcon from "../components/ui/AppIcon.vue";

const app = useAppStore();
const marketStore = useMarketStore();

const tokenInput = ref("");
const busy = ref(false);
const avatarFailed = ref(false);

onMounted(() => {
  void marketStore.loadAccount();
});

onBeforeUnmount(() => {
  marketStore.stopDevicePolling();
  marketStore.openPublishAfterLogin = false;
});

function close() {
  marketStore.stopDevicePolling();
  marketStore.openPublishAfterLogin = false;
  app.closeModal();
}

async function onLoginToken() {
  if (!tokenInput.value.trim()) {
    app.showToast("请先粘贴 GitHub Token", "warn");
    return;
  }
  busy.value = true;
  try {
    await marketStore.loginWithToken(tokenInput.value.trim());
    tokenInput.value = "";
  } finally {
    busy.value = false;
  }
}

async function onLoginGHCLI() {
  busy.value = true;
  try {
    await marketStore.loginWithGHCLI();
  } finally {
    busy.value = false;
  }
}

function safeGitHubUrl(raw?: string): string {
  try {
    const u = new URL(String(raw || "").trim());
    if (u.protocol === "https:" && (u.hostname === "github.com" || u.hostname.endsWith(".github.com"))) {
      return u.href;
    }
  } catch {}
  return "";
}

function goPublish() {
  app.closeModal();
  void marketStore.openPublishModal();
}
</script>

<template>
  <div class="scrim" @click="close" />
  <div class="dlg" style="--w: 480px" role="dialog" aria-label="GitHub 账号管理">
    <div class="dlg-h">
      <AppIcon name="user" />
      <div>
        <h3>GitHub 发布账号</h3>
        <p>用于向星枢官方扩展市场提交工作流或插件</p>
      </div>
      <button type="button" class="ibtn" title="关闭" @click="close">
        <AppIcon name="x" size="sm" />
      </button>
    </div>

    <div class="dlg-b">
      <template v-if="marketStore.account?.loggedIn">
        <div class="src-row" style="padding: 14px">
          <span class="avatar lg">
            <img
              v-if="marketStore.account.avatarUrl && !avatarFailed"
              :src="transport.getMarketAvatarUrl(marketStore.account.login || '')"
              alt=""
              @error="avatarFailed = true"
            />
            <span v-else>{{ (marketStore.account.login || "U").slice(0, 1).toUpperCase() }}</span>
          </span>
          <div style="flex: 1; min-width: 0">
            <div class="row" style="gap: 6px">
              <strong style="font-size: 14px">{{ marketStore.account.name || marketStore.account.login }}</strong>
              <span class="tag" :class="marketStore.account.isMaintainer ? 'trust-off' : ''">
                {{ marketStore.account.isMaintainer ? "官方维护者" : "社区贡献者" }}
              </span>
            </div>
            <div class="muted mono" style="font-size: 12px">@{{ marketStore.account.login }}</div>
          </div>
          <button type="button" class="btn sm danger" @click="marketStore.logoutAccount()">退出登录</button>
        </div>

        <div class="row" style="justify-content: flex-end">
          <button type="button" class="btn primary" @click="goPublish">前往发布扩展</button>
        </div>
      </template>

      <template v-else>
        <div class="sec" style="font-size: 12.5px">
          使用 GitHub 账号登录后，即可在星枢内直接上传工作流或插件并提交至官方扩展市场。
        </div>

        <div v-if="marketStore.deviceFlow" class="grp-b" style="padding: 12px 14px; display: flex; flex-direction: column; gap: 10px">
          <div class="sec" style="font-size: 12px">请在浏览器中打开授权页面并输入下方授权码：</div>
          <div class="devcode">{{ marketStore.deviceFlow.userCode }}</div>
          <div class="row" style="justify-content: space-between; font-size: 12px">
            <a
              v-if="safeGitHubUrl(marketStore.deviceFlow.verificationUri)"
              :href="safeGitHubUrl(marketStore.deviceFlow.verificationUri)"
              target="_blank"
              rel="noopener noreferrer"
              style="color: var(--accent-text); text-decoration: none"
            >
              打开 GitHub 授权页 →
            </a>
            <span v-else />
            <span class="muted">等待确认授权中…</span>
          </div>
        </div>

        <button
          v-else-if="marketStore.account?.deviceFlowEnabled"
          type="button"
          class="btn primary block"
          @click="marketStore.startDeviceLogin()"
        >
          <AppIcon name="ext" size="xs" />
          <span>浏览器授权登录 GitHub</span>
        </button>

        <button
          v-if="marketStore.account?.ghCliAvailable"
          type="button"
          class="btn soft block"
          :disabled="busy"
          @click="onLoginGHCLI"
        >
          <AppIcon name="terminal" size="xs" />
          <span>从本机 GitHub CLI 一键登录</span>
        </button>

        <div class="grp-b" style="padding: 12px 14px; display: flex; flex-direction: column; gap: 8px">
          <div class="row" style="justify-content: space-between">
            <span style="font-size: 12.5px; font-weight: 600">使用 GitHub Token 登录</span>
            <a
              href="https://github.com/settings/tokens/new?scopes=public_repo,read:user&description=AstralHub-Market"
              target="_blank"
              rel="noopener noreferrer"
              style="font-size: 11.5px; color: var(--accent-text); text-decoration: none"
            >
              创建 Token →
            </a>
          </div>
          <div class="row">
            <input
              v-model="tokenInput"
              type="password"
              class="input sm"
              placeholder="粘贴 ghp_... 或 github_pat_..."
            />
            <button type="button" class="btn sm primary" :disabled="busy" @click="onLoginToken">登录</button>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
