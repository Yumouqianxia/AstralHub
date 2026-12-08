<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useInboxStore } from "../../stores/useInboxStore";
import AppIcon from "../ui/AppIcon.vue";
import AppSwitch from "../ui/AppSwitch.vue";

const inboxStore = useInboxStore();
const expandedId = ref<string | null>(null);

interface ChannelFieldDef {
  key: string;
  label: string;
  type: "text" | "password" | "number" | "checkbox" | "select" | "textarea";
  placeholder?: string;
  full?: boolean;
  options?: Array<{ value: string; label: string }>;
}

interface ChannelDef {
  id: "wecom" | "dingtalk" | "feishu" | "webhook" | "bark" | "pushplus" | "discord" | "telegram" | "smtp";
  name: string;
  badge: string;
  color: string;
  desc: string;
  fields: ChannelFieldDef[];
}

const CHANNELS: ChannelDef[] = [
  {
    id: "wecom",
    name: "企业微信",
    badge: "企微",
    color: "#2563EB",
    desc: "群机器人 Webhook，支持 Markdown 消息推送",
    fields: [
      { key: "webhook", label: "Webhook 地址", type: "text", full: true, placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..." },
    ],
  },
  {
    id: "dingtalk",
    name: "钉钉",
    badge: "钉钉",
    color: "#0284C7",
    desc: "群自定义机器人，支持加签安全校验",
    fields: [
      { key: "webhook", label: "Webhook 地址", type: "text", full: true, placeholder: "https://oapi.dingtalk.com/robot/send?access_token=..." },
      { key: "secret", label: "加签密钥（Secret，可选）", type: "password", full: true, placeholder: "SEC..." },
    ],
  },
  {
    id: "feishu",
    name: "飞书",
    badge: "飞书",
    color: "#0D9488",
    desc: "群自定义机器人，支持签名校验",
    fields: [
      { key: "webhook", label: "Webhook 地址", type: "text", full: true, placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/..." },
      { key: "secret", label: "签名校验密钥（可选）", type: "password", full: true, placeholder: "开启飞书机器人签名校验时填写" },
    ],
  },
  {
    id: "webhook",
    name: "自定义 Webhook",
    badge: "HTTP",
    color: "#7C3AED",
    desc: "向任意第三方接口推送 JSON 或自定义模板（支持 {{title}} {{message}} {{game}} {{task}}）",
    fields: [
      { key: "method", label: "请求方式", type: "select", options: [{ value: "POST", label: "POST" }, { value: "PUT", label: "PUT" }] },
      { key: "url", label: "请求地址（URL）", type: "text", placeholder: "https://example.com/hook" },
      { key: "headersText", label: "自定义请求头（每行 Key: Value）", type: "textarea", full: true, placeholder: "Authorization: Bearer your-token" },
      { key: "bodyTemplate", label: "自定义 Body 模板（留空发送默认标准 JSON）", type: "textarea", full: true, placeholder: '{"title":"{{title}}","content":"{{message}}"}' },
    ],
  },
  {
    id: "bark",
    name: "Bark",
    badge: "Bark",
    color: "#EA580C",
    desc: "推送通知到 iPhone / iPad",
    fields: [
      { key: "serverUrl", label: "服务器地址", type: "text", placeholder: "https://api.day.app" },
      { key: "deviceKey", label: "Device Key", type: "password", placeholder: "在 Bark App 复制设备 Key" },
      { key: "group", label: "消息分组（可选）", type: "text", placeholder: "AstralHub" },
      {
        key: "level", label: "提醒级别", type: "select",
        options: [
          { value: "active", label: "默认即时提醒 (active)" },
          { value: "timeSensitive", label: "时效性提醒 (timeSensitive)" },
          { value: "passive", label: "静默通知 (passive)" },
          { value: "critical", label: "重要警告 (critical)" },
        ],
      },
      { key: "sound", label: "提示铃声（可选）", type: "text", placeholder: "留空使用默认铃声" },
      { key: "icon", label: "自定义图标 URL（可选）", type: "text", placeholder: "https://.../icon.png" },
    ],
  },
  {
    id: "pushplus",
    name: "PushPlus",
    badge: "PP",
    color: "#16A34A",
    desc: "微信公众号 / 群组推送",
    fields: [
      { key: "token", label: "Token", type: "password", placeholder: "在 pushplus.plus 获取 Token" },
      { key: "topic", label: "群组编码（可选）", type: "text", placeholder: "留空发送给自己" },
    ],
  },
  {
    id: "discord",
    name: "Discord",
    badge: "DC",
    color: "#5865F2",
    desc: "频道 Webhook 通知",
    fields: [
      { key: "webhook", label: "Webhook URL", type: "text", full: true, placeholder: "https://discord.com/api/webhooks/..." },
      { key: "username", label: "机器人显示名（可选）", type: "text", full: true, placeholder: "星枢 · AstralHub" },
    ],
  },
  {
    id: "telegram",
    name: "Telegram",
    badge: "TG",
    color: "#0EA5E9",
    desc: "通过 Bot API 发送消息提醒",
    fields: [
      { key: "botToken", label: "Bot Token", type: "password", placeholder: "123456789:AA..." },
      { key: "chatId", label: "Chat ID", type: "text", placeholder: "用户或群组 Chat ID" },
    ],
  },
  {
    id: "smtp",
    name: "SMTP 邮件",
    badge: "Mail",
    color: "#D97706",
    desc: "支持 SSL 465 / STARTTLS 587 邮件提醒",
    fields: [
      { key: "host", label: "SMTP 服务器", type: "text", placeholder: "smtp.qq.com" },
      { key: "port", label: "端口", type: "number", placeholder: "587" },
      { key: "useTls", label: "启用 TLS / SSL 加密连接", type: "checkbox", full: true },
      { key: "username", label: "登录账号（邮箱）", type: "text", placeholder: "yourname@example.com" },
      { key: "password", label: "密码 / 授权码", type: "password", placeholder: "客户端授权码" },
      { key: "from", label: "发件人地址", type: "text", placeholder: "yourname@example.com" },
      { key: "to", label: "收件人地址（逗号分隔）", type: "text", placeholder: "target@example.com" },
    ],
  },
];

onMounted(() => {
  if (!inboxStore.configLoaded) {
    void inboxStore.loadConfig(false);
  }
});

const enabledNames = computed(() => {
  const list: string[] = [];
  if (inboxStore.config.system.enabled) list.push("Windows 系统通知");
  for (const ch of CHANNELS) {
    if (inboxStore.config[ch.id].enabled) list.push(ch.name);
  }
  return list;
});

function headersToText(obj?: Record<string, string>): string {
  if (!obj) return "";
  return Object.entries(obj).map(([k, v]) => `${k}: ${v}`).join("\n");
}

function textToHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split(/\r?\n/)) {
    const idx = line.indexOf(":");
    if (idx <= 0) continue;
    const k = line.slice(0, idx).trim();
    const v = line.slice(idx + 1).trim();
    if (k) out[k] = v;
  }
  return out;
}

function getFieldValue(chId: ChannelDef["id"], key: string): unknown {
  const chCfg = inboxStore.config[chId] as Record<string, unknown>;
  if (key === "headersText") {
    return headersToText(chCfg.headers as Record<string, string> | undefined);
  }
  return chCfg[key] ?? "";
}

function setFieldValue(chId: ChannelDef["id"], key: string, val: unknown) {
  const chCfg = inboxStore.config[chId] as Record<string, unknown>;
  if (key === "headersText") {
    chCfg.headers = textToHeaders(String(val));
  } else {
    chCfg[key] = val;
  }
  inboxStore.markDirty();
}

function toggleMessage(id: string) {
  inboxStore.markRead(id);
  expandedId.value = expandedId.value === id ? null : id;
}
</script>

<template>
  <div class="page inbox">
    <!-- Top Toolbar -->
    <div class="ib-tools">
      <div class="seg lg">
        <button
          type="button"
          :class="{ on: inboxStore.activeTab === 'messages' }"
          @click="inboxStore.activeTab = 'messages'"
        >
          <AppIcon name="inbox" size="xs" />
          <span>消息记录</span>
          <span v-if="inboxStore.unreadCount" class="cnt">{{ inboxStore.unreadCount }}</span>
        </button>
        <button
          type="button"
          :class="{ on: inboxStore.activeTab === 'channels' }"
          @click="inboxStore.activeTab = 'channels'"
        >
          <AppIcon name="send" size="xs" />
          <span>推送渠道</span>
          <span class="cnt">{{ enabledNames.length }}</span>
        </button>
      </div>

      <template v-if="inboxStore.activeTab === 'messages'">
        <div class="seg">
          <button type="button" :class="{ on: inboxStore.filterKind === 'all' }" @click="inboxStore.filterKind = 'all'">全部</button>
          <button type="button" :class="{ on: inboxStore.filterKind === 'unread' }" @click="inboxStore.filterKind = 'unread'">未读</button>
          <button type="button" :class="{ on: inboxStore.filterKind === 'error' }" @click="inboxStore.filterKind = 'error'">异常</button>
          <button type="button" :class="{ on: inboxStore.filterKind === 'done' }" @click="inboxStore.filterKind = 'done'">完成</button>
          <button type="button" :class="{ on: inboxStore.filterKind === 'market' }" @click="inboxStore.filterKind = 'market'">市场</button>
        </div>
        <div class="grow" />
        <button type="button" class="btn sm ghost" @click="inboxStore.markAllRead()">全部已读</button>
        <button type="button" class="btn sm ghost" @click="inboxStore.clearMessages()">清空记录</button>
      </template>

      <template v-else>
        <span v-if="inboxStore.dirty" class="dirty">有未保存更改</span>
        <div class="grow" />
        <button
          type="button"
          class="btn sm secondary"
          @click="inboxStore.testChannel('', '全部已启用通道')"
        >
          <AppIcon name="send" size="xs" />
          <span>测试全部已启用</span>
        </button>
        <button
          type="button"
          class="btn sm primary"
          :disabled="inboxStore.saving"
          @click="inboxStore.saveConfig()"
        >
          <AppIcon name="save" size="xs" />
          <span>保存通知配置</span>
        </button>
      </template>
    </div>

    <!-- Tab 1: Observed Session Messages -->
    <div v-if="inboxStore.activeTab === 'messages'" class="ib-list">
      <div class="ib-day">本次会话实时观测事件（去重）</div>
      <div v-if="inboxStore.filteredMessages.length === 0" class="empty">
        <h3>暂无消息记录</h3>
        <p>任务执行完成、出现异常或扩展市场安装完成后，事件会自动汇总显示在这里。</p>
      </div>
      <div
        v-for="m in inboxStore.filteredMessages"
        :key="m.id"
        class="msg"
        :class="{ read: m.read }"
        @click="toggleMessage(m.id)"
      >
        <span class="ud" />
        <span
          class="mi"
          :class="m.kind === 'error' ? 'err' : m.kind === 'done' ? 'ok' : m.kind === 'market' ? 'ext' : 'sys'"
        >
          <AppIcon
            :name="m.kind === 'error' ? 'err' : m.kind === 'done' ? 'ok' : m.kind === 'market' ? 'store' : 'bell'"
            size="sm"
          />
        </span>
        <div class="mt">
          <span class="ellipsis">{{ m.title }}</span>
          <span v-if="m.game" class="pill-tag">{{ m.game }}</span>
        </div>
        <div class="mm">{{ m.time }}</div>
        <div class="md">{{ m.detail }}</div>
        <div v-if="expandedId === m.id" class="mx" @click.stop>
          <div style="font-size: 12px; color: var(--text-primary); word-break: break-word">{{ m.detail }}</div>
          <div class="row" style="font-size: 11px; color: var(--text-tertiary)">
            <span>记录时间：{{ m.time }}</span>
            <span v-if="m.game">· 空间：{{ m.game }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- Tab 2: Push Channels Config -->
    <div v-else class="ch-grid">
      <div class="ch-side">
        <!-- Triggers -->
        <div>
          <div class="grp-h">
            <AppIcon name="bell" size="sm" />
            <b>触发时机</b>
          </div>
          <div class="grp-b">
            <div class="frow">
              <div>
                <div class="fl">队列全部任务完成</div>
                <div class="fh">勾选的顺序队列全部跑完后发送总结提醒</div>
              </div>
              <div class="fc">
                <AppSwitch
                  :model-value="inboxStore.config.triggers.onQueueDone"
                  @update:model-value="(v) => { inboxStore.config.triggers.onQueueDone = v; inboxStore.markDirty(); }"
                />
              </div>
            </div>
            <div class="frow">
              <div>
                <div class="fl">任务异常 / 失败</div>
                <div class="fh">遇到报错或拦截时立即提醒</div>
              </div>
              <div class="fc">
                <AppSwitch
                  :model-value="inboxStore.config.triggers.onError"
                  @update:model-value="(v) => { inboxStore.config.triggers.onError = v; inboxStore.markDirty(); }"
                />
              </div>
            </div>
            <div class="frow">
              <div>
                <div class="fl">单个任务完成</div>
                <div class="fh">多任务队列中每完成一项即推送一次</div>
              </div>
              <div class="fc">
                <AppSwitch
                  :model-value="inboxStore.config.triggers.onTaskDone"
                  @update:model-value="(v) => { inboxStore.config.triggers.onTaskDone = v; inboxStore.markDirty(); }"
                />
              </div>
            </div>
            <div class="frow">
              <div>
                <div class="fl">任务暂停 / 手动停止</div>
                <div class="fh">任务被暂停或手动中止时发送通知</div>
              </div>
              <div class="fc">
                <AppSwitch
                  :model-value="inboxStore.config.triggers.onStopped"
                  @update:model-value="(v) => { inboxStore.config.triggers.onStopped = v; inboxStore.markDirty(); }"
                />
              </div>
            </div>
          </div>
        </div>

        <!-- Local System Notification -->
        <div>
          <div class="grp-h">
            <AppIcon name="monitor" size="sm" />
            <b>本地桌面通知</b>
          </div>
          <div class="grp-b">
            <div class="frow">
              <div>
                <div class="fl">Windows 系统通知</div>
                <div class="fh">无需网络配置，默认开启</div>
              </div>
              <div class="fc">
                <AppSwitch
                  :model-value="inboxStore.config.system.enabled"
                  @update:model-value="(v) => { inboxStore.config.system.enabled = v; inboxStore.markDirty(); }"
                />
              </div>
            </div>
            <div style="padding: 10px 14px; display: flex; flex-direction: column; gap: 6px">
              <button
                type="button"
                class="btn sm soft"
                style="align-self: flex-start"
                @click="inboxStore.testChannel('system', 'Windows 系统通知')"
              >
                发送系统测试通知
              </button>
              <div
                v-if="inboxStore.testState.system"
                style="font-size: 11.5px"
                :style="{ color: inboxStore.testState.system.ok ? 'var(--success)' : 'var(--danger)' }"
              >
                {{ inboxStore.testState.system.text }}
              </div>
            </div>
          </div>
        </div>

        <!-- Summary -->
        <div>
          <div class="grp-h">
            <AppIcon name="ok" size="sm" />
            <b>已启用通道（{{ enabledNames.length }}）</b>
          </div>
          <div class="grp-b" style="padding: 10px 12px">
            <div v-if="enabledNames.length" class="chips">
              <span v-for="n in enabledNames" :key="n" class="chip on">{{ n }}</span>
            </div>
            <div v-else class="muted" style="font-size: 12px">
              当前未启用任何通知渠道，在右侧打开对应开关即可配置。
            </div>
          </div>
        </div>
      </div>

      <!-- 9 External Channels -->
      <div class="grp-b">
        <div v-for="ch in CHANNELS" :key="ch.id" class="ch-row">
          <span class="ch-badge" :style="{ '--cc': ch.color }">{{ ch.badge }}</span>
          <div class="cn">
            <span>{{ ch.name }}</span>
            <span class="badge" :class="inboxStore.config[ch.id].enabled ? 'st-done' : 'st-idle'">
              {{ inboxStore.config[ch.id].enabled ? "已启用" : "未启用" }}
            </span>
          </div>
          <AppSwitch
            :model-value="inboxStore.config[ch.id].enabled"
            @update:model-value="(v) => { inboxStore.config[ch.id].enabled = v; inboxStore.markDirty(); }"
          />
          <div class="cd">{{ ch.desc }}</div>

          <div v-if="inboxStore.config[ch.id].enabled" class="ch-cfg">
            <div
              v-for="f in ch.fields"
              :key="f.key"
              class="fld"
              :class="{ full: f.full }"
            >
              <template v-if="f.type === 'checkbox'">
                <div class="row" style="justify-content: space-between; padding: 4px 0">
                  <label style="font-size: 12px; color: var(--text-secondary)">{{ f.label }}</label>
                  <AppSwitch
                    :model-value="Boolean(getFieldValue(ch.id, f.key))"
                    @update:model-value="(v) => setFieldValue(ch.id, f.key, v)"
                  />
                </div>
              </template>
              <template v-else>
                <label>{{ f.label }}</label>
                <div v-if="f.type === 'select'" class="sel sm">
                  <select
                    :value="String(getFieldValue(ch.id, f.key))"
                    @change="setFieldValue(ch.id, f.key, ($event.target as HTMLSelectElement).value)"
                  >
                    <option v-for="opt in f.options || []" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </option>
                  </select>
                  <AppIcon name="chev-d" size="xs" />
                </div>
                <textarea
                  v-else-if="f.type === 'textarea'"
                  class="input sm"
                  rows="2"
                  :placeholder="f.placeholder"
                  :value="String(getFieldValue(ch.id, f.key))"
                  @input="setFieldValue(ch.id, f.key, ($event.target as HTMLTextAreaElement).value)"
                />
                <input
                  v-else
                  class="input sm"
                  :type="f.type"
                  autocomplete="off"
                  :placeholder="f.placeholder"
                  :value="String(getFieldValue(ch.id, f.key))"
                  @input="setFieldValue(ch.id, f.key, f.type === 'number' ? Number(($event.target as HTMLInputElement).value || 0) : ($event.target as HTMLInputElement).value)"
                />
              </template>
            </div>

            <div class="fld full row" style="padding-top: 4px">
              <button
                type="button"
                class="btn sm soft"
                @click="inboxStore.testChannel(ch.id, ch.name)"
              >
                测试此渠道
              </button>
              <span
                v-if="inboxStore.testState[ch.id]"
                style="font-size: 11.5px"
                :style="{ color: inboxStore.testState[ch.id]!.ok ? 'var(--success)' : 'var(--danger)' }"
              >
                {{ inboxStore.testState[ch.id]!.text }}
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
