/* ==================== 星枢 · 执行通知与多渠道消息推送中心 ==================== */
(function () {
  let notifyOpen = false;
  let notifyConfig = null;
  let notifyTestState = {}; // channel -> { ok, text }
  let notifyDirty = false;

  const CHANNELS = [
    {
      id: "wecom",
      name: "企业微信",
      badge: "企微",
      badgeColor: "#2563EB",
      desc: "群机器人 Webhook，支持 Markdown 消息推送",
      fields: [
        { key: "webhook", label: "Webhook 地址", type: "text", placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..." },
      ],
    },
    {
      id: "dingtalk",
      name: "钉钉",
      badge: "钉钉",
      badgeColor: "#0284C7",
      desc: "群自定义机器人，支持加签安全校验",
      fields: [
        { key: "webhook", label: "Webhook 地址", type: "text", placeholder: "https://oapi.dingtalk.com/robot/send?access_token=..." },
        { key: "secret", label: "加签密钥（Secret，可选）", type: "password", placeholder: "SEC...（开启加签安全设置时填写）" },
      ],
    },
    {
      id: "feishu",
      name: "飞书",
      badge: "飞书",
      badgeColor: "#0D9488",
      desc: "群自定义机器人，支持签名校验",
      fields: [
        { key: "webhook", label: "Webhook 地址", type: "text", placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/..." },
        { key: "secret", label: "签名校验密钥（可选）", type: "password", placeholder: "开启飞书机器人签名校验时填写" },
      ],
    },
    {
      id: "webhook",
      name: "自定义 Webhook",
      badge: "HTTP",
      badgeColor: "#7C3AED",
      desc: "向任意第三方接口推送 JSON 或自定义模板（支持 {{title}} {{message}} {{game}} {{task}} {{level}} {{time}}）",
      fields: [
        { key: "method", label: "请求方式", type: "select", options: [{ value: "POST", label: "POST" }, { value: "PUT", label: "PUT" }] },
        { key: "url", label: "请求地址（URL）", type: "text", placeholder: "https://example.com/hook" },
        { key: "headersText", label: "自定义请求头（可选，每行 Key: Value）", type: "textarea", rows: 2, placeholder: "Authorization: Bearer your-token" },
        { key: "bodyTemplate", label: "自定义 Body 模板（留空发送默认标准 JSON）", type: "textarea", rows: 3, placeholder: '{"title":"{{title}}","content":"{{message}}","game":"{{game}}"}' },
      ],
    },
    {
      id: "bark",
      name: "Bark",
      badge: "Bark",
      badgeColor: "#EA580C",
      desc: "推送通知到 iPhone / iPad",
      fields: [
        { key: "serverUrl", label: "服务器地址", type: "text", placeholder: "https://api.day.app" },
        { key: "deviceKey", label: "Device Key", type: "password", placeholder: "在 Bark App 首页复制设备 Key" },
        { key: "group", label: "消息分组（可选）", type: "text", placeholder: "AstralHub" },
        {
          key: "level", label: "提醒级别", type: "select",
          options: [
            { value: "active", label: "默认即时提醒 (active)" },
            { value: "timeSensitive", label: "时效性提醒 · 可穿透专注模式 (timeSensitive)" },
            { value: "passive", label: "静默添加到通知列表 (passive)" },
            { value: "critical", label: "重要警告 (critical)" },
          ],
        },
        { key: "sound", label: "提示铃声（可选）", type: "text", placeholder: "留空使用默认铃声，如 minuet / alarm" },
        { key: "icon", label: "自定义图标 URL（可选）", type: "text", placeholder: "https://.../icon.png" },
      ],
    },
    {
      id: "pushplus",
      name: "PushPlus",
      badge: "PP",
      badgeColor: "#16A34A",
      desc: "微信公众号 / 群组推送",
      fields: [
        { key: "token", label: "Token", type: "password", placeholder: "在 pushplus.plus 官网获取用户 Token" },
        { key: "topic", label: "群组编码（可选）", type: "text", placeholder: "留空发送给自己，填写则推送到对应群组" },
      ],
    },
    {
      id: "discord",
      name: "Discord",
      badge: "DC",
      badgeColor: "#5865F2",
      desc: "频道 Webhook 通知",
      fields: [
        { key: "webhook", label: "Webhook URL", type: "text", placeholder: "https://discord.com/api/webhooks/..." },
        { key: "username", label: "机器人显示名（可选）", type: "text", placeholder: "星枢 · AstralHub" },
      ],
    },
    {
      id: "telegram",
      name: "Telegram",
      badge: "TG",
      badgeColor: "#0EA5E9",
      desc: "通过 Bot API 发送消息提醒",
      fields: [
        { key: "botToken", label: "Bot Token", type: "password", placeholder: "123456789:AA..." },
        { key: "chatId", label: "Chat ID", type: "text", placeholder: "用户或群组 Chat ID，如 123456789" },
      ],
    },
    {
      id: "smtp",
      name: "SMTP 邮件",
      badge: "Mail",
      badgeColor: "#D97706",
      desc: "支持 SSL 465 / STARTTLS 587 邮件提醒",
      fields: [
        { key: "host", label: "SMTP 服务器", type: "text", placeholder: "如 smtp.qq.com / smtp.163.com / smtp.gmail.com" },
        { key: "port", label: "端口", type: "number", placeholder: "587 或 465" },
        { key: "useTls", label: "启用 TLS / SSL 加密连接", type: "checkbox" },
        { key: "username", label: "登录账号（邮箱）", type: "text", placeholder: "yourname@example.com" },
        { key: "password", label: "密码 / 授权码", type: "password", placeholder: "QQ/163 邮箱请填写客户端授权码" },
        { key: "from", label: "发件人地址", type: "text", placeholder: "yourname@example.com" },
        { key: "to", label: "收件人地址（多个用英文逗号分隔）", type: "text", placeholder: "target@example.com" },
      ],
    },
  ];

  function defaultConfig() {
    return {
      triggers: { onQueueDone: true, onTaskDone: false, onError: true, onStopped: false },
      system: { enabled: true },
      wecom: { enabled: false, webhook: "" },
      dingtalk: { enabled: false, webhook: "", secret: "" },
      feishu: { enabled: false, webhook: "", secret: "" },
      webhook: { enabled: false, url: "", method: "POST", headers: {}, bodyTemplate: "" },
      bark: { enabled: false, serverUrl: "https://api.day.app", deviceKey: "", group: "AstralHub", sound: "", level: "active", icon: "", url: "" },
      pushplus: { enabled: false, token: "", topic: "" },
      discord: { enabled: false, webhook: "", username: "星枢 · AstralHub" },
      telegram: { enabled: false, botToken: "", chatId: "" },
      smtp: { enabled: false, host: "", port: 587, username: "", password: "", useTls: true, from: "", to: "" },
    };
  }

  function cloneConfig(src) {
    const base = defaultConfig();
    if (!src || typeof src !== "object") return base;
    for (const k of Object.keys(base)) {
      if (src[k] && typeof src[k] === "object") {
        base[k] = Object.assign({}, base[k], src[k]);
      }
    }
    if (base.webhook.headers && typeof base.webhook.headers === "object") {
      base.webhook.headers = Object.assign({}, base.webhook.headers);
    } else {
      base.webhook.headers = {};
    }
    return base;
  }

  function headersToText(obj) {
    if (!obj || typeof obj !== "object") return "";
    return Object.entries(obj).map(([k, v]) => `${k}: ${v}`).join("\n");
  }

  function textToHeaders(text) {
    const out = {};
    String(text || "").split(/\r?\n/).forEach(line => {
      const idx = line.indexOf(":");
      if (idx <= 0) return;
      const k = line.slice(0, idx).trim();
      const v = line.slice(idx + 1).trim();
      if (k) out[k] = v;
    });
    return out;
  }

  function updateRailBadge() {
    const btn = document.getElementById("btnNotifyPage");
    const dot = document.getElementById("notifyDot");
    if (btn) btn.classList.toggle("active", notifyOpen);
    if (!dot || !notifyConfig) return;
    const anyOn = Boolean(notifyConfig.system?.enabled) || CHANNELS.some(ch => Boolean(notifyConfig[ch.id]?.enabled));
    dot.classList.toggle("show", anyOn);
  }

  function updateDirtyUI() {
    const badge = document.getElementById("notifyDirtyBadge");
    if (badge) badge.style.display = notifyDirty ? "inline-flex" : "none";
  }

  async function loadNotifyConfig(silent = false) {
    try {
      const data = await api("/api/console/notifications");
      notifyConfig = cloneConfig(data.config);
      notifyDirty = false;
      updateRailBadge();
      if (notifyOpen) renderNotifyPage();
    } catch (e) {
      if (!notifyConfig) notifyConfig = defaultConfig();
      if (!silent) showToast("读取通知配置失败：" + e.message, "error");
    }
  }

  function renderNotifyPage() {
    const host = document.getElementById("notifyPageBody");
    if (!host) return;
    const cfg = notifyConfig || defaultConfig();
    const enabledList = [];
    if (cfg.system.enabled) enabledList.push("Windows 系统通知");
    CHANNELS.forEach(ch => { if (cfg[ch.id]?.enabled) enabledList.push(ch.name); });

    const triggerRow = (key, title, help) => `
      <div class="notify-toggle-row">
        <div class="notify-toggle-info">
          <div class="form-label">${escapeHtml(title)}</div>
          <div class="form-help">${escapeHtml(help)}</div>
        </div>
        <label class="sw">
          <input type="checkbox" ${cfg.triggers[key] ? "checked" : ""} onchange="window._notifyToggleTrigger('${key}', this.checked)">
          <span class="sw-track"><span class="sw-thumb"></span></span>
        </label>
      </div>
    `;

    const sysResult = notifyTestState.system;
    const sysResultHtml = sysResult
      ? `<div class="notify-test-msg ${sysResult.ok ? "ok" : "err"}">${escapeHtml(sysResult.text)}</div>`
      : "";

    const leftCol = `
      <div class="notify-side">
        <div class="group-card">
          <div class="group-head">
            <div class="group-title-wrap">
              <svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/></svg>
              <span class="group-title">触发时机</span>
            </div>
          </div>
          <div class="notify-card-pad">
            ${triggerRow("onQueueDone", "队列全部任务完成", "勾选的顺序队列全部跑完后发送总结提醒")}
            ${triggerRow("onError", "任务异常 / 失败", "遇到报错、卡住或未完成存档拦截时立即提醒")}
            ${triggerRow("onTaskDone", "单个任务完成", "多任务队列中每完成一项即推送一次")}
            ${triggerRow("onStopped", "任务暂停 / 手动停止", "任务被暂停或手动中止时发送通知")}
          </div>
        </div>

        <div class="group-card">
          <div class="group-head">
            <div class="group-title-wrap">
              <svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="3" y="4" width="18" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="18" x2="12" y2="21"/></svg>
              <span class="group-title">本地桌面通知</span>
            </div>
            <label class="sw">
              <input type="checkbox" ${cfg.system.enabled ? "checked" : ""} onchange="window._notifyToggleSystem(this.checked)">
              <span class="sw-track"><span class="sw-thumb"></span></span>
            </label>
          </div>
          <div class="notify-card-pad">
            <div class="form-help" style="margin-bottom:10px;">使用 Windows 原生系统托盘 / 操作中心通知提醒，无需额外网络配置，默认开启。</div>
            <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
              <button type="button" class="btn-accent-sm" onclick="window._notifyTestChannel('system')">发送系统测试通知</button>
            </div>
            ${sysResultHtml}
          </div>
        </div>

        <div class="group-card">
          <div class="group-head">
            <div class="group-title-wrap">
              <svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/></svg>
              <span class="group-title">已启用通道（${enabledList.length}）</span>
            </div>
          </div>
          <div class="notify-card-pad">
            ${enabledList.length
              ? `<div class="notify-chip-wrap">${enabledList.map(n => `<span class="notify-on-chip">${escapeHtml(n)}</span>`).join("")}</div>`
              : `<div class="form-help">当前未启用任何通知渠道，右侧打开对应开关即可展开配置。</div>`}
          </div>
        </div>
      </div>
    `;

    const channelCards = CHANNELS.map(ch => {
      const chCfg = cfg[ch.id] || {};
      const enabled = Boolean(chCfg.enabled);
      const testRes = notifyTestState[ch.id];
      const fieldsHtml = enabled ? `
        <div class="notify-fields">
          ${ch.fields.map(f => {
            let val = f.key === "headersText" ? headersToText(chCfg.headers) : (chCfg[f.key] ?? "");
            if (f.type === "checkbox") {
              return `
                <div class="notify-field-inline">
                  <label class="form-label" style="cursor:pointer;">${escapeHtml(f.label)}</label>
                  <label class="sw">
                    <input type="checkbox" ${val ? "checked" : ""} onchange="window._notifyFieldChange('${ch.id}','${f.key}', this.checked)">
                    <span class="sw-track"><span class="sw-thumb"></span></span>
                  </label>
                </div>
              `;
            }
            if (f.type === "select") {
              return `
                <div class="notify-field">
                  <label class="notify-field-label">${escapeHtml(f.label)}</label>
                  <select class="ctrl-select" onchange="window._notifyFieldChange('${ch.id}','${f.key}', this.value)">
                    ${f.options.map(opt => `<option value="${escapeHtml(opt.value)}" ${String(val) === String(opt.value) ? "selected" : ""}>${escapeHtml(opt.label)}</option>`).join("")}
                  </select>
                </div>
              `;
            }
            if (f.type === "textarea") {
              return `
                <div class="notify-field">
                  <label class="notify-field-label">${escapeHtml(f.label)}</label>
                  <textarea class="ctrl-input notify-textarea" rows="${f.rows || 3}" placeholder="${escapeHtml(f.placeholder || "")}" oninput="window._notifyFieldChange('${ch.id}','${f.key}', this.value)">${escapeHtml(val)}</textarea>
                </div>
              `;
            }
            return `
              <div class="notify-field">
                <label class="notify-field-label">${escapeHtml(f.label)}</label>
                <input class="ctrl-input" type="${f.type === "password" ? "password" : f.type === "number" ? "number" : "text"}"
                  value="${escapeHtml(val)}" placeholder="${escapeHtml(f.placeholder || "")}"
                  autocomplete="off"
                  oninput="window._notifyFieldChange('${ch.id}','${f.key}', ${f.type === "number" ? "Number(this.value || 0)" : "this.value"})">
              </div>
            `;
          }).join("")}
          <div class="notify-card-actions">
            <button type="button" class="btn-accent-sm" onclick="window._notifyTestChannel('${ch.id}')">测试此渠道</button>
            ${testRes ? `<span class="notify-test-msg ${testRes.ok ? "ok" : "err"}">${escapeHtml(testRes.text)}</span>` : ""}
          </div>
        </div>
      ` : "";

      return `
        <div class="group-card notify-ch-card ${enabled ? "enabled" : ""}">
          <div class="notify-ch-head">
            <div class="notify-ch-left">
              <span class="notify-ch-badge" style="--ch-clr:${ch.badgeColor};">${escapeHtml(ch.badge)}</span>
              <div class="notify-ch-meta">
                <div class="notify-ch-title">
                  <span>${escapeHtml(ch.name)}</span>
                  <span class="notify-ch-state ${enabled ? "on" : ""}">${enabled ? "已启用" : "未启用"}</span>
                </div>
                <div class="form-help">${escapeHtml(ch.desc)}</div>
              </div>
            </div>
            <label class="sw">
              <input type="checkbox" ${enabled ? "checked" : ""} onchange="window._notifyToggleChannel('${ch.id}', this.checked)">
              <span class="sw-track"><span class="sw-thumb"></span></span>
            </label>
          </div>
          ${fieldsHtml}
        </div>
      `;
    }).join("");

    host.innerHTML = `
      <div class="notify-grid">
        ${leftCol}
        <div class="notify-main">${channelCards}</div>
      </div>
    `;
    updateDirtyUI();
    updateRailBadge();
  }

  window._notifyToggleTrigger = function (key, checked) {
    if (!notifyConfig) notifyConfig = defaultConfig();
    notifyConfig.triggers[key] = Boolean(checked);
    notifyDirty = true;
    updateDirtyUI();
  };

  window._notifyToggleSystem = function (checked) {
    if (!notifyConfig) notifyConfig = defaultConfig();
    notifyConfig.system.enabled = Boolean(checked);
    notifyDirty = true;
    renderNotifyPage();
  };

  window._notifyToggleChannel = function (id, checked) {
    if (!notifyConfig) notifyConfig = defaultConfig();
    if (!notifyConfig[id]) notifyConfig[id] = {};
    notifyConfig[id].enabled = Boolean(checked);
    notifyDirty = true;
    renderNotifyPage();
  };

  window._notifyFieldChange = function (id, key, val) {
    if (!notifyConfig) notifyConfig = defaultConfig();
    if (!notifyConfig[id]) notifyConfig[id] = {};
    if (key === "headersText") {
      notifyConfig[id].headers = textToHeaders(val);
    } else {
      notifyConfig[id][key] = val;
    }
    notifyDirty = true;
    updateDirtyUI();
  };

  window.saveNotifySettings = async function () {
    if (!notifyConfig) return;
    try {
      const res = await api("/api/console/notifications", "POST", notifyConfig);
      notifyConfig = cloneConfig(res.config);
      notifyDirty = false;
      renderNotifyPage();
      showToast("通知配置已保存");
    } catch (e) {
      showToast("保存失败：" + e.message, "error");
    }
  };

  window._notifyTestChannel = async function (channelId) {
    if (!notifyConfig) notifyConfig = defaultConfig();
    try {
      const targetName = channelId === "system"
        ? "Windows 系统通知"
        : (CHANNELS.find(c => c.id === channelId)?.name || "全部已启用通道");
      showToast(`正在向「${targetName}」发送测试通知…`);
      const res = await api("/api/console/notifications/test", "POST", {
        channel: channelId || "",
        config: notifyConfig,
      });
      const list = Array.isArray(res.results) ? res.results : [];
      if (!list.length) {
        showToast("当前没有已启用的通知渠道", "warn");
        return;
      }
      let okCount = 0;
      let errMsgs = [];
      list.forEach(item => {
        if (item.ok) {
          okCount++;
          notifyTestState[item.channel] = { ok: true, text: `✓ 推送成功（${item.latencyMs}ms）` };
        } else {
          errMsgs.push(`${item.name}：${item.error || "发送失败"}`);
          notifyTestState[item.channel] = { ok: false, text: `✕ ${item.error || "发送失败"}` };
        }
      });
      renderNotifyPage();
      if (errMsgs.length === 0) {
        showToast(list.length === 1 ? `${list[0].name}测试通知已发送` : `全部 ${okCount} 个通道测试发送成功`);
      } else if (okCount > 0) {
        showToast(`成功 ${okCount} 个，失败 ${errMsgs.length} 个：${errMsgs[0]}`, "warn");
      } else {
        showToast(errMsgs[0], "error");
      }
    } catch (e) {
      showToast("测试通知请求失败：" + e.message, "error");
    }
  };

  window.openNotifyPage = async function () {
    if (notifyOpen) {
      window.closeNotifyPage();
      return;
    }
    notifyOpen = true;
    const ws = document.querySelector(".workspace-grid");
    const page = document.getElementById("notifyPage");
    if (ws) ws.classList.add("hidden");
    if (page) page.classList.remove("hidden");
    updateRailBadge();
    if (!notifyConfig) {
      await loadNotifyConfig(false);
    } else {
      renderNotifyPage();
    }
  };

  window.closeNotifyPage = function () {
    if (!notifyOpen) return;
    notifyOpen = false;
    const ws = document.querySelector(".workspace-grid");
    const page = document.getElementById("notifyPage");
    if (page) page.classList.add("hidden");
    if (ws) ws.classList.remove("hidden");
    updateRailBadge();
    if (typeof updateSegSlider === "function") updateSegSlider();
  };

  window.isNotifyPageOpen = function () {
    return notifyOpen;
  };

  window.initNotifyCenter = function () {
    void loadNotifyConfig(true);
  };
})();
