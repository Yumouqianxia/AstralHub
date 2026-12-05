/* ============================================================================
 * 星枢 · AstralHub — Workflow Parameters & Global/Keybind Settings Renderer
 * Restores full Obsidian / Porcelain UI components:
 *   - Emerald pill switches (.sw)
 *   - Interactive press-to-bind keycaps (.keybind-box / .kbd-cap)
 *   - Multi-select stat chips (.chip-group / .chip-toggle)
 *   - Structured visual forms for JSON workflow options (zero raw JSON walls)
 *   - Debounced auto-save synced with Header saveIndicator
 * ============================================================================ */

const workflowForms = new Map();
let yottaTargetsCache = { loaded: false, loading: false, targets: [], applications: [] };

async function refreshYottaTargets(force = false) {
  if (yottaTargetsCache.loading) return yottaTargetsCache;
  if (yottaTargetsCache.loaded && !force) return yottaTargetsCache;
  yottaTargetsCache.loading = true;
  try {
    const data = await api("/api/console/yotta/targets");
    yottaTargetsCache.targets = data.targets || [];
    yottaTargetsCache.applications = data.applications || [];
    yottaTargetsCache.loaded = true;
  } catch {
    // keep previous cache
  } finally {
    yottaTargetsCache.loading = false;
  }
  return yottaTargetsCache;
}

function retryErroredFormsOnReconnect() {
  for (const [id, form] of workflowForms.entries()) {
    if (!form.data) workflowForms.delete(id);
  }
  if (!pluginSettings.snapshot && pluginSettings.error) {
    pluginSettings.catalog = null;
    pluginSettings.error = "";
  }
  yottaTargetsCache.loaded = false;
  void refreshYottaTargets(true);
}

/* ==================== SVG Icons ==================== */
const ICONS = {
  sliders: `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><line x1="4" y1="21" x2="4" y2="14"/><line x1="4" y1="10" x2="4" y2="3"/><line x1="12" y1="21" x2="12" y2="12"/><line x1="12" y1="8" x2="12" y2="3"/><line x1="20" y1="21" x2="20" y2="16"/><line x1="20" y1="12" x2="20" y2="3"/><line x1="1" y1="14" x2="7" y2="14"/><line x1="9" y1="8" x2="15" y2="8"/><line x1="17" y1="16" x2="23" y2="16"/></svg>`,
  star:    `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>`,
  swords:  `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="14.5 17.5 3 6 3 3 6 3 17.5 14.5"/><line x1="13" y1="19" x2="19" y2="13"/><line x1="16" y1="16" x2="20" y2="20"/><line x1="19" y1="21" x2="21" y2="19"/><polyline points="14.5 6.5 18 3 21 3 21 6 17.5 9.5"/><line x1="5" y1="14" x2="9" y2="18"/><line x1="7" y1="17" x2="4" y2="20"/><line x1="3" y1="19" x2="5" y2="21"/></svg>`,
  keys:    `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="16" rx="2"/><path d="M6 8h.01M10 8h.01M14 8h.01M18 8h.01M8 12h.01M12 12h.01M16 12h.01M7 16h10"/></svg>`,
  shield:  `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg>`,
  radar:   `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M19.07 4.93A10 10 0 0 0 6.99 3.34"/><path d="M4 6h.01"/><path d="M2.29 9.62A10 10 0 1 0 21.31 8.35"/><path d="M16.24 7.76A6 6 0 1 0 8.23 16.67"/><path d="M12 18h.01"/><path d="M17.99 11.66A6 6 0 0 1 15.77 16.67"/><circle cx="12" cy="12" r="2"/><path d="m13.41 10.59 5.66-5.66"/></svg>`,
  gift:    `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 12 20 22 4 22 4 12"/><rect x="2" y="7" width="20" height="5"/><line x1="12" y1="22" x2="12" y2="7"/><path d="M12 7H7.5a2.5 2.5 0 0 1 0-5C11 2 12 7 12 7z"/><path d="M12 7h4.5a2.5 2.5 0 0 0 0-5C13 2 12 7 12 7z"/></svg>`,
  layers:  `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/></svg>`,
  sparkle: `<svg class="group-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m12 3-1.912 5.813a2 2 0 0 1-1.275 1.275L3 12l5.813 1.912a2 2 0 0 1 1.275 1.275L12 21l1.912-5.813a2 2 0 0 1 1.275-1.275L21 12l-5.813-1.912a2 2 0 0 1-1.275-1.275L12 3Z"/></svg>`,
  refresh: `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/></svg>`,
  chevron: `<svg class="collapse-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>`,
};

function pickGroupMeta(title, hintId = "") {
  const s = (String(hintId) + " " + String(title)).toLowerCase();
  if (s.includes("key") || s.includes("按键") || s.includes("热键") || s.includes("快捷")) {
    return { icon: ICONS.keys, overline: "KEYBINDS" };
  }
  if (s.includes("guard") || s.includes("防打断") || s.includes("复活") || s.includes("月卡")) {
    return { icon: ICONS.shield, overline: "GUARD" };
  }
  if (s.includes("trigger") || s.includes("常驻") || s.includes("触发") || s.includes("后台")) {
    return { icon: ICONS.radar, overline: "TRIGGERS" };
  }
  if (s.includes("char") || s.includes("combat") || s.includes("战斗") || s.includes("角色") || s.includes("boss") || s.includes("farm")) {
    return { icon: ICONS.swords, overline: "COMBAT" };
  }
  if (s.includes("reward") || s.includes("领奖") || s.includes("奖励") || s.includes("活跃") || s.includes("日常")) {
    return { icon: ICONS.gift, overline: "REWARDS" };
  }
  if (s.includes("enhance") || s.includes("强化") || s.includes("双暴") || s.includes("重构") || s.includes("change")) {
    return { icon: ICONS.sparkle, overline: "ECHO" };
  }
  if (s.includes("merge") || s.includes("融合") || s.includes("声骸") || s.includes("体力") || s.includes("stamina")) {
    return { icon: ICONS.layers, overline: "OPTIONS" };
  }
  return { icon: ICONS.sliders, overline: "PARAMETERS" };
}

/* ==================== UI Component Builders ==================== */
function createGroupCard(title, subtitle = "", overline = "PARAMETERS", iconSvg = ICONS.sliders) {
  const card = document.createElement("section");
  card.className = "group-card";
  const head = document.createElement("div");
  head.className = "group-head";

  const left = document.createElement("div");
  const wrap = document.createElement("div");
  wrap.className = "group-title-wrap";
  wrap.innerHTML = iconSvg;
  const t = document.createElement("span");
  t.className = "group-title";
  t.textContent = title;
  wrap.appendChild(t);
  left.appendChild(wrap);

  if (subtitle) {
    const sub = document.createElement("div");
    sub.className = "group-sub";
    sub.textContent = subtitle;
    left.appendChild(sub);
  }
  head.appendChild(left);

  if (overline) {
    const ov = document.createElement("span");
    ov.className = "overline";
    ov.textContent = overline;
    head.appendChild(ov);
  }

  const body = document.createElement("div");
  card.append(head, body);
  return { card, head, body };
}

function createFormRow(parent, label, detail, control, { stack = false } = {}) {
  const row = document.createElement("div");
  row.className = stack ? "form-row row-stack" : "form-row";
  if (control && control.matches && control.matches("input, select, textarea")) {
    control.setAttribute("aria-label", label);
  }
  const info = document.createElement("div");
  info.className = "form-info";
  const title = document.createElement("div");
  title.className = "form-label";
  title.textContent = label;
  info.appendChild(title);
  if (detail) {
    const help = document.createElement("div");
    help.className = "form-help";
    help.textContent = detail;
    info.appendChild(help);
  }
  const holder = document.createElement("div");
  holder.className = "form-ctrl";
  if (control) holder.appendChild(control);
  row.append(info, holder);
  parent.appendChild(row);
  return row;
}

function createSwitch(checked, disabled, onChange) {
  const label = document.createElement("label");
  label.className = "sw";
  const input = document.createElement("input");
  input.type = "checkbox";
  input.checked = !!checked;
  input.disabled = !!disabled;
  input.addEventListener("change", () => onChange(input.checked));
  const track = document.createElement("span");
  track.className = "sw-track";
  const thumb = document.createElement("span");
  thumb.className = "sw-thumb";
  track.appendChild(thumb);
  label.append(input, track);
  return label;
}

function createSelect(options, value, disabled, onChange) {
  const sel = document.createElement("select");
  sel.className = "ctrl-select";
  sel.disabled = !!disabled;
  const list = [...options];
  let matchedIdx = list.findIndex(opt => equivalentValue(opt.value, value));
  if (matchedIdx < 0 && value !== undefined && value !== null && value !== "") {
    list.push({ value, label: String(value) });
    matchedIdx = list.length - 1;
  }
  list.forEach((opt, idx) => sel.add(new Option(opt.label, String(idx))));
  sel.value = matchedIdx >= 0 ? String(matchedIdx) : "0";
  sel.addEventListener("change", () => {
    const chosen = list[Number(sel.value)];
    if (chosen) onChange(chosen.value);
  });
  return sel;
}

function createNumberInput(value, { min = null, max = null, step = 1, integer = false, unit = "", disabled = false }, onChange, onInvalid) {
  const input = document.createElement("input");
  input.type = "number";
  input.className = "ctrl-input tnum";
  input.value = value ?? 0;
  input.step = String(step);
  if (min != null) input.min = String(min);
  if (max != null) input.max = String(max);
  input.disabled = !!disabled;
  input.addEventListener("change", () => {
    const num = integer ? parseInt(input.value, 10) : Number(input.value);
    if (!Number.isFinite(num) || !input.checkValidity()) {
      if (onInvalid) onInvalid();
      input.reportValidity();
      return;
    }
    onChange(num);
  });
  if (!unit) return input;
  const wrap = document.createElement("div");
  wrap.style.cssText = "display:inline-flex;align-items:center;gap:6px;";
  const suffix = document.createElement("span");
  suffix.className = "form-help tnum";
  suffix.style.marginTop = "0";
  suffix.textContent = unit;
  wrap.append(input, suffix);
  return wrap;
}

function createTextInput(value, { placeholder = "", required = false, disabled = false }, onChange) {
  const input = document.createElement("input");
  input.type = "text";
  input.className = "ctrl-input";
  input.value = value ?? "";
  if (placeholder) input.placeholder = placeholder;
  input.required = !!required;
  input.disabled = !!disabled;
  input.addEventListener("change", () => onChange(input.value));
  return input;
}

function createChipGroup(options, selectedValues, disabled, onChange) {
  const wrap = document.createElement("div");
  wrap.className = "chip-group";
  const current = Array.isArray(selectedValues) ? [...selectedValues] : [];
  const allOptions = [...options];
  for (const val of current) {
    if (!allOptions.some(opt => equivalentValue(opt.value, val))) {
      allOptions.push({ value: val, label: String(val) });
    }
  }
  for (const opt of allOptions) {
    const active = current.some(v => equivalentValue(v, opt.value));
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "chip-toggle" + (active ? " active" : "");
    btn.disabled = !!disabled;
    btn.textContent = opt.label;
    btn.addEventListener("click", () => {
      const next = active
        ? current.filter(v => !equivalentValue(v, opt.value))
        : [...current, opt.value];
      onChange(next);
    });
    wrap.appendChild(btn);
  }
  return wrap;
}

function normalizeRecordedKey(e) {
  const raw = e.key || "";
  if (raw === "Escape") return null;
  if (["Control", "Shift", "Alt", "Meta", "Process", "Dead"].includes(raw)) return "";
  if (raw === " ") return "space";
  if (/^F([1-9]|1[0-2])$/i.test(raw)) return raw.toLowerCase();
  if (raw.length === 1) return raw.toLowerCase();
  const map = {
    Tab: "tab",
    Enter: "enter",
    Backspace: "backspace",
    Delete: "delete",
    Insert: "insert",
    Home: "home",
    End: "end",
    PageUp: "pageup",
    PageDown: "pagedown",
    ArrowUp: "up",
    ArrowDown: "down",
    ArrowLeft: "left",
    ArrowRight: "right",
    CapsLock: "capslock",
  };
  return map[raw] || raw.toLowerCase();
}

function formatKeyCap(val) {
  const s = String(val ?? "").trim();
  if (!s) return "未绑定";
  if (s === " ") return "SPACE";
  return s.toUpperCase();
}

function createKeybindBox(value, disabled, onChange) {
  const box = document.createElement("button");
  box.type = "button";
  box.className = "keybind-box";
  box.disabled = !!disabled;

  const cap = document.createElement("span");
  cap.className = "kbd-cap";
  cap.textContent = formatKeyCap(value);

  const hint = document.createElement("span");
  hint.className = "keybind-hint";
  hint.textContent = "点击修改";

  box.append(cap, hint);

  let recording = false;
  const stopRecording = (restoreText = true) => {
    if (!recording) return;
    recording = false;
    box.classList.remove("recording");
    if (restoreText) hint.textContent = "点击修改";
    window.removeEventListener("keydown", onKeyDown, true);
    window.removeEventListener("mousedown", onOutsideClick, true);
  };

  const onOutsideClick = (e) => {
    if (!box.contains(e.target)) stopRecording(true);
  };

  const onKeyDown = (e) => {
    e.preventDefault();
    e.stopPropagation();
    const mapped = normalizeRecordedKey(e);
    if (mapped === null) {
      stopRecording(true);
      return;
    }
    if (!mapped) return;
    stopRecording(false);
    cap.textContent = formatKeyCap(mapped);
    hint.textContent = "已更新";
    if (mapped !== String(value ?? "").toLowerCase()) {
      onChange(mapped);
    } else {
      setTimeout(() => { hint.textContent = "点击修改"; }, 900);
    }
  };

  box.addEventListener("click", (e) => {
    e.preventDefault();
    if (disabled) return;
    if (recording) {
      stopRecording(true);
      return;
    }
    recording = true;
    box.classList.add("recording");
    hint.textContent = "请按键…";
    window.addEventListener("keydown", onKeyDown, true);
    window.addEventListener("mousedown", onOutsideClick, true);
  });

  return box;
}

function createInlineBanner(message, { error = false, actionLabel = "", onAction = null } = {}) {
  const bar = document.createElement("div");
  bar.className = "inline-banner" + (error ? " err" : "");
  const span = document.createElement("span");
  span.textContent = message;
  bar.appendChild(span);
  if (actionLabel && onAction) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "btn-accent-sm";
    btn.textContent = actionLabel;
    btn.addEventListener("click", onAction);
    bar.appendChild(btn);
  }
  return bar;
}

function createEmptyCard(text, actionLabel = "", onAction = null) {
  const box = document.createElement("div");
  box.className = "group-card";
  const inner = document.createElement("div");
  inner.className = "empty-state";
  inner.style.padding = "32px 24px";
  const p = document.createElement("p");
  p.textContent = text;
  inner.appendChild(p);
  if (actionLabel && onAction) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "btn-accent-sm";
    btn.textContent = actionLabel;
    btn.addEventListener("click", onAction);
    inner.appendChild(btn);
  }
  box.appendChild(inner);
  return box;
}

/* ==================== Structured Schemas for Workflow JSON Options ==================== */
const ECHO_SUBSTATS = [
  "暴击", "暴击伤害", "攻击百分比", "攻击", "共鸣效率",
  "普攻伤害", "重击伤害", "共鸣技能伤害", "共鸣解放伤害", "生命百分比", "防御百分比",
].map(v => ({ value: v, label: v }));

const MAIN_STATS = [
  "暴击", "暴击伤害", "攻击", "共鸣效率", "生命", "防御",
  "冷凝伤害加成", "热熔伤害加成", "导电伤害加成", "气动伤害加成", "衍射伤害加成", "湮灭伤害加成", "治疗效果加成",
].map(v => ({ value: v, label: v }));

const STRUCTURED_JSON_SCHEMAS = {
  farm_options: {
    title: "4C Boss 声骸刷取配置",
    subtitle: "支持全部 10 种特殊 Boss 机制、开场无敌等待与死亡重进",
    icon: ICONS.swords,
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
    icon: ICONS.sparkle,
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
    icon: ICONS.sparkle,
    overline: "REFORGE",
    fields: [
      { key: "TargetStat", label: "目标主属性", type: "select", default: "暴击", options: MAIN_STATS },
      { key: "Limit", label: "最大重构次数", help: "填 0 表示处理全部 0 级声骸", type: "integer", default: 0, min: 0, max: 500 },
    ],
  },

  merge_five_options: {
    title: "数据坞五合一融合配置",
    subtitle: "选择融合模式；保留规则默认沿用当前配置",
    icon: ICONS.layers,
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

/* ==================== Workflow Parameters State & API ==================== */
function workflowParamPath(id) {
  return "/api/console/yotta/workflows/" + encodeURIComponent(id) + "/parameters";
}

function currentWorkflowArea(id) {
  if (activeTab !== "task") return null;
  const area = document.getElementById("workflowParameters");
  return area?.dataset.workflowId === id ? area : null;
}

function equivalentValue(a, b) {
  return JSON.stringify(a) === JSON.stringify(b);
}

function parameterValue(form, variable) {
  const id = variable.parameter.id;
  if (form.draft.has(id)) return form.draft.get(id);
  if (Object.hasOwn(form.data.values || {}, id)) return form.data.values[id];
  return variable.default;
}

function refreshWorkflowForm(id, form = { draft: new Map(), invalid: new Set(), saveTimer: null }) {
  workflowForms.set(id, form);
  form.loading = true;
  form.error = "";
  api(workflowParamPath(id)).then(data => {
    form.data = data;
    const fields = new Set([
      ...(data.variables || []).map(v => v.parameter.id),
      ...(data.targets || []).map(t => "@target/" + t.id),
    ]);
    for (const key of form.draft.keys()) {
      if (!fields.has(key)) form.draft.delete(key);
    }
  }).catch(error => {
    form.error = error.message;
  }).finally(() => {
    form.loading = false;
    const area = currentWorkflowArea(id);
    if (area) renderWorkflowParameters(area, id);
  });
  return form;
}

function scheduleWorkflowParamSave(id, delayMs = 360) {
  const form = workflowForms.get(id);
  if (!form) return;
  if (form.saveTimer) clearTimeout(form.saveTimer);
  if (!form.draft.size) {
    setSaveState("saved");
    return;
  }
  setSaveState("saving");
  form.saveTimer = setTimeout(() => {
    form.saveTimer = null;
    saveWorkflowParameters(id).catch(err => {
      showToast("保存参数失败：" + err.message, "error");
    });
  }, delayMs);
}

function commitWorkflowDraft(id, form, variable, newValue, { immediate = false, rerender = false } = {}) {
  const pid = variable.parameter.id;
  form.invalid.delete(pid);
  const saved = Object.hasOwn(form.data.values || {}, pid) ? form.data.values[pid] : variable.default;
  if (equivalentValue(saved, newValue)) form.draft.delete(pid);
  else form.draft.set(pid, newValue);

  if (rerender) {
    const area = currentWorkflowArea(id);
    if (area) renderWorkflowParameters(area, id);
  }
  scheduleWorkflowParamSave(id, immediate ? 140 : 360);
}

function saveWorkflowParameters(id) {
  const form = workflowForms.get(id);
  if (!form) return Promise.resolve();
  if (form.saveTimer) {
    clearTimeout(form.saveTimer);
    form.saveTimer = null;
  }
  if (form.saving) return form.saving;
  if (form.invalid.size) return Promise.reject(new Error("请先修正无效的任务参数。"));
  if (form.conflict) return Promise.reject(new Error("任务参数已在别处更新，请先重新读取。"));
  if (!form.draft.size) return Promise.resolve();

  const revision = form.data.revision;
  const values = Object.fromEntries(form.draft);
  setSaveState("saving");

  form.saving = api(workflowParamPath(id), "PATCH", { revision, values }).then(data => {
    form.data = data;
    for (const key of Object.keys(values)) {
      if (equivalentValue(form.draft.get(key), values[key])) {
        form.draft.delete(key);
      }
    }
    form.error = "";
    form.conflict = false;
    if (!form.draft.size) setSaveState("saved");
  }).catch(error => {
    form.error = error.message;
    form.conflict = error.status === 409;
    setSaveState("idle");
    const area = currentWorkflowArea(id);
    if (area) renderWorkflowParameters(area, id);
    throw error;
  }).finally(() => {
    form.saving = null;
    if (form.draft.size && !form.conflict && !form.error) {
      scheduleWorkflowParamSave(id, 180);
    }
  });
  return form.saving;
}

async function saveQueuedWorkflowParameters(tasks) {
  for (const task of tasks) {
    if (task.source === "workflow") await saveWorkflowParameters(task.workflowId);
  }
}

/* ==================== Smart Visibility & Structured JSON Rendering ==================== */
function shouldShowWorkflowVariable(variable, form, byID) {
  const param = variable.parameter;
  if (param.visibleWhen) {
    const dep = byID.get(param.visibleWhen.parameterId);
    if (!dep || !equivalentValue(parameterValue(form, dep), param.visibleWhen.equals)) return false;
    return true;
  }
  // Smart linkage for WuWa multi-mode workflows so unused option cards stay hidden
  if (param.id === "farm_options" && byID.has("echo_mode")) {
    const mode = String(parameterValue(form, byID.get("echo_mode")) || "").toLowerCase();
    if (mode.startsWith("nightmare")) return false;
  }
  if (byID.has("manage_mode")) {
    const mode = String(parameterValue(form, byID.get("manage_mode")) || "").toLowerCase();
    if (param.id === "merge_five_options" && mode !== "merge_five") return false;
    if (param.id === "enhance_options" && mode !== "enhance") return false;
    if (param.id === "change_options" && mode !== "change") return false;
  }
  return true;
}

function isPlainObject(v) {
  return v !== null && typeof v === "object" && !Array.isArray(v);
}

function cleanParamLabel(label) {
  return String(label || "").replace(/\s*JSON\s*$/i, "").trim();
}

function renderStructuredJsonCard(area, id, form, variable, rawVal) {
  const param = variable.parameter;
  const schema = STRUCTURED_JSON_SCHEMAS[param.id];
  const baseObj = isPlainObject(rawVal) ? { ...rawVal } : {};
  const disabled = !!form.conflict;

  const updateKey = (key, nextFieldVal, { immediate = false, rerender = false } = {}) => {
    const latest = parameterValue(form, variable);
    const merged = isPlainObject(latest) ? { ...latest } : { ...baseObj };
    merged[key] = nextFieldVal;
    commitWorkflowDraft(id, form, variable, merged, { immediate, rerender });
  };

  if (schema) {
    const { card, body } = createGroupCard(schema.title, schema.subtitle || param.description || "", schema.overline, schema.icon);
    const knownKeys = new Set();

    for (const f of schema.fields) {
      knownKeys.add(f.key);
      const val = Object.hasOwn(baseObj, f.key) ? baseObj[f.key] : f.default;
      let ctrl = null;
      let stack = false;

      if (f.type === "boolean") {
        ctrl = createSwitch(val, disabled, v => updateKey(f.key, v, { immediate: true }));
      } else if (f.type === "select") {
        ctrl = createSelect(f.options || [], val, disabled, v => updateKey(f.key, v, { immediate: true }));
      } else if (f.type === "integer" || f.type === "number") {
        ctrl = createNumberInput(val, {
          min: f.min, max: f.max, step: f.step ?? (f.type === "integer" ? 1 : 0.1),
          integer: f.type === "integer", unit: f.unit || "", disabled,
        }, v => updateKey(f.key, v), () => form.invalid.add(param.id));
      } else if (f.type === "chips") {
        stack = true;
        ctrl = createChipGroup(f.options || [], val, disabled, v => updateKey(f.key, v, { immediate: true, rerender: true }));
      } else {
        ctrl = createTextInput(val, { disabled }, v => updateKey(f.key, v));
      }
      createFormRow(body, f.label, f.help || "", ctrl, { stack });
    }

    // Preserve any extra fields cleanly (scalar fields rendered directly, nested objects tucked into optional details)
    const nestedExtra = {};
    for (const [k, v] of Object.entries(baseObj)) {
      if (knownKeys.has(k)) continue;
      if (typeof v === "boolean") {
        createFormRow(body, k, "", createSwitch(v, disabled, nv => updateKey(k, nv, { immediate: true })));
      } else if (typeof v === "number") {
        createFormRow(body, k, "", createNumberInput(v, { step: Number.isInteger(v) ? 1 : 0.1, disabled }, nv => updateKey(k, nv)));
      } else if (typeof v === "string") {
        createFormRow(body, k, "", createTextInput(v, { disabled }, nv => updateKey(k, nv)));
      } else {
        nestedExtra[k] = v;
      }
    }

    if (Object.keys(nestedExtra).length > 0 && param.id !== "merge_five_options") {
      appendAdvancedJsonDrawer(body, nestedExtra, disabled, parsed => {
        const latest = parameterValue(form, variable);
        const merged = isPlainObject(latest) ? { ...latest, ...parsed } : { ...baseObj, ...parsed };
        commitWorkflowDraft(id, form, variable, merged);
      });
    }

    area.appendChild(card);
    return;
  }

  // Generic structured fallback for any unknown workflow's JSON object parameter
  const title = cleanParamLabel(param.label) || param.id;
  const meta = pickGroupMeta(title, param.id);
  const { card, body } = createGroupCard(title, param.description || "", meta.overline, meta.icon);

  if (isPlainObject(rawVal) && Object.keys(baseObj).length > 0) {
    const nestedExtra = {};
    for (const [k, v] of Object.entries(baseObj)) {
      if (typeof v === "boolean") {
        createFormRow(body, k, "", createSwitch(v, disabled, nv => updateKey(k, nv, { immediate: true })));
      } else if (typeof v === "number") {
        createFormRow(body, k, "", createNumberInput(v, { step: Number.isInteger(v) ? 1 : 0.1, disabled }, nv => updateKey(k, nv)));
      } else if (typeof v === "string") {
        createFormRow(body, k, "", createTextInput(v, { disabled }, nv => updateKey(k, nv)));
      } else if (Array.isArray(v) && v.every(item => typeof item === "string")) {
        const ctrl = createTextInput(v.join("、"), { placeholder: "用逗号或顿号分隔", disabled }, str => {
          const arr = str.split(/[,，、\s]+/).map(x => x.trim()).filter(Boolean);
          updateKey(k, arr);
        });
        createFormRow(body, k, "多项可用逗号或顿号分隔", ctrl);
      } else {
        nestedExtra[k] = v;
      }
    }
    if (Object.keys(nestedExtra).length > 0) {
      appendAdvancedJsonDrawer(body, nestedExtra, disabled, parsed => {
        const latest = parameterValue(form, variable);
        const merged = isPlainObject(latest) ? { ...latest, ...parsed } : { ...baseObj, ...parsed };
        commitWorkflowDraft(id, form, variable, merged);
      });
    }
  } else {
    appendAdvancedJsonDrawer(body, rawVal, disabled, parsed => {
      commitWorkflowDraft(id, form, variable, parsed);
    }, { openByDefault: false, label: "高级数据结构（点击展开编辑）" });
  }

  area.appendChild(card);
}

function appendAdvancedJsonDrawer(parent, valueObj, disabled, onParsed, { openByDefault = false, label = "高级扩展规则（可选）" } = {}) {
  const details = document.createElement("details");
  details.className = "card-collapse";
  details.open = openByDefault;
  details.style.borderTop = "1px solid var(--line-1)";

  const summary = document.createElement("summary");
  summary.className = "group-head";
  summary.style.padding = "10px 16px";
  summary.innerHTML = `<span class="form-help" style="margin:0;">${escapeHtml(label)}</span>${ICONS.chevron}`;

  const wrap = document.createElement("div");
  wrap.style.padding = "0 16px 12px";
  const ta = document.createElement("textarea");
  ta.className = "ctrl-input";
  ta.style.cssText = "height:auto;min-height:76px;padding:8px 10px;font-family:var(--font-mono);font-size:12px;line-height:1.5;resize:vertical;";
  ta.value = JSON.stringify(valueObj ?? {}, null, 2);
  ta.disabled = !!disabled;
  ta.addEventListener("change", () => {
    try {
      const parsed = JSON.parse(ta.value);
      ta.setCustomValidity("");
      onParsed(parsed);
    } catch {
      ta.setCustomValidity("请输入有效的 JSON 格式");
      ta.reportValidity();
    }
  });
  wrap.appendChild(ta);
  details.append(summary, wrap);
  parent.appendChild(details);
}

function buildWorkflowControl(param, variable, value, disabled, onChange, onInvalid) {
  if (param.control === "select") {
    return {
      control: createSelect(param.options || [], value, disabled, onChange),
      stack: false,
      isModeSelector: true,
    };
  }
  if (param.control === "multiselect") {
    return {
      control: createChipGroup(param.options || [], value, disabled, onChange),
      stack: true,
      isModeSelector: false,
    };
  }
  if (typeof value === "boolean") {
    return {
      control: createSwitch(value, disabled, onChange),
      stack: false,
      isModeSelector: true,
    };
  }
  if (typeof value === "number") {
    const isDurationMs = String(variable.type || "").includes("duration-milliseconds") || /_ms$/i.test(param.id);
    const isInt = String(variable.type || "").includes("int") || isDurationMs || Number.isInteger(variable.default);
    return {
      control: createNumberInput(value, {
        min: param.minimum ?? null,
        max: param.maximum ?? null,
        step: isInt ? 1 : 0.1,
        integer: isInt,
        unit: isDurationMs ? "ms" : "",
        disabled,
      }, onChange, onInvalid),
      stack: false,
      isModeSelector: false,
    };
  }
  return {
    control: createTextInput(value, { required: !!param.required, disabled }, onChange),
    stack: false,
    isModeSelector: false,
  };
}

function isRedundantGroupTitle(blockTitle, groupTitle) {
  if (!blockTitle || !groupTitle) return false;
  const a = blockTitle.replace(/[（(].*?[）)]/g, "").trim();
  const b = groupTitle.replace(/[（(].*?[）)]/g, "").trim();
  return a === b || blockTitle.includes(b) || groupTitle.includes(a);
}

function renderWorkflowParameters(area, id, taskObj = null) {
  const wsBody = document.getElementById("wsBody");
  const prevScroll = wsBody ? wsBody.scrollTop : 0;

  area.dataset.workflowId = id;
  const form = workflowForms.get(id) || refreshWorkflowForm(id);
  area.replaceChildren();

  if (form.loading && !form.data) {
    area.appendChild(createEmptyCard("正在读取任务参数…"));
    return;
  }
  if (!form.data) {
    area.appendChild(createEmptyCard(form.error || "暂时无法读取任务参数，请确认本地 Yotta 引擎已在线。", "重试读取", () => {
      refreshWorkflowForm(id, form);
      renderWorkflowParameters(area, id, taskObj);
    }));
    return;
  }

  if (form.conflict) {
    area.appendChild(createInlineBanner("该任务参数已在 Yotta 引擎中更新，请重新读取后再修改。", {
      actionLabel: "重新读取参数",
      onAction: () => {
        form.conflict = false;
        form.invalid.clear();
        form.draft.clear();
        refreshWorkflowForm(id, form);
        renderWorkflowParameters(area, id, taskObj);
      },
    }));
  } else if (form.error) {
    area.appendChild(createInlineBanner("参数同步提示：" + form.error, { error: true }));
  }

  const variables = form.data.variables || [];
  const blocks = form.data.blocks || [];
  const targets = form.data.targets || [];

  if (targets.length > 0) {
    if (!yottaTargetsCache.loaded && !yottaTargetsCache.loading) {
      void refreshYottaTargets(true).then(() => {
        const liveArea = currentWorkflowArea(id);
        if (liveArea) renderWorkflowParameters(liveArea, id, taskObj);
      });
    }
    const desktopTargets = (yottaTargetsCache.targets || []).filter(t => t.targetKind === "desktop-window" || !t.targetKind);
    const { card: targetCard, head: targetHead, body: targetBody } = createGroupCard(
      "目标窗口绑定",
      "选择此任务运行所绑定的本地游戏窗口目标",
      "TARGET",
      ICONS.radar
    );
    const cfgBtn = document.createElement("button");
    cfgBtn.type = "button";
    cfgBtn.className = "btn-accent-sm";
    cfgBtn.textContent = "配置目标窗口";
    cfgBtn.addEventListener("click", () => openTargetModal());
    const ov = targetHead.querySelector(".overline");
    if (ov) ov.replaceWith(cfgBtn);
    else targetHead.appendChild(cfgBtn);

    let hasMissingTarget = false;
    for (const role of targets) {
      const key = "@target/" + role.id;
      const curSlot = form.draft.has(key)
        ? form.draft.get(key)
        : (Object.hasOwn(form.data.values || {}, key) ? form.data.values[key] : "");
      if (!curSlot) hasMissingTarget = true;

      const opts = [{ value: "", label: desktopTargets.length ? "— 请选择目标窗口 —" : "— 尚未配置目标窗口（请点右上角配置）—" }];
      for (const dt of desktopTargets) {
        let winHint = "";
        try {
          const p = typeof dt.profile === "string" ? JSON.parse(dt.profile) : (dt.profile || {});
          if (p.windowTitle) winHint = ` · ${p.windowTitle.trim()}`;
        } catch {}
        opts.push({ value: dt.slot, label: `${dt.label || dt.slot} (${dt.slot}${winHint})` });
      }
      const sel = createSelect(opts, curSlot || "", !!form.conflict, nextSlot => {
        form.invalid.delete(key);
        const saved = Object.hasOwn(form.data.values || {}, key) ? form.data.values[key] : "";
        if (equivalentValue(saved, nextSlot)) form.draft.delete(key);
        else form.draft.set(key, nextSlot);
        renderWorkflowParameters(area, id, taskObj);
        scheduleWorkflowParamSave(id, 120);
      });
      createFormRow(targetBody, role.name || role.id, `目标槽位：${role.id}（${role.kind || "desktop-window"}）`, sel);
    }
    if (hasMissingTarget) {
      area.appendChild(createInlineBanner("当前任务尚未绑定游戏窗口目标，启动前请先选择已有目标或点击「配置目标窗口」一键扫描绑定。", {
        actionLabel: "配置目标窗口",
        onAction: () => openTargetModal(),
      }));
    }
    area.appendChild(targetCard);
  }

  if (!variables.length) {
    if (!targets.length) area.appendChild(createEmptyCard("这条任务开箱即用，暂无需要调整的运行参数。"));
    return;
  }

  const byID = new Map(variables.map(v => [v.parameter.id, v]));
  const hasDependencies = new Set();
  for (const v of variables) {
    if (v.parameter.visibleWhen?.parameterId) hasDependencies.add(v.parameter.visibleWhen.parameterId);
  }
  if (byID.has("echo_mode")) hasDependencies.add("echo_mode");
  if (byID.has("manage_mode")) hasDependencies.add("manage_mode");

  const ordered = [
    ...blocks.map(block => ({ order: block.order || 0, kind: "block", block })),
    ...variables.map(variable => ({ order: variable.parameter.order || 0, kind: "var", variable })),
  ].sort((a, b) => a.order - b.order);

  const fallbackTitle = taskObj?.title || "运行参数";
  const fallbackSub = taskObj ? taskDescription(taskObj) : "";

  let currentCard = null;
  let currentGroupName = "";
  let pendingBlockTitle = "";
  let pendingBlockSub = "";

  const ensureCard = (title, subtitle, hintId = "") => {
    const cleanTitle = (title || fallbackTitle).replace(/（对齐\s*ok-ww[^）]*）/gi, "").trim();
    const meta = pickGroupMeta(cleanTitle, hintId);
    currentCard = createGroupCard(cleanTitle, subtitle || "", meta.overline, meta.icon);
    area.appendChild(currentCard.card);
    currentGroupName = cleanTitle;
  };

  for (const entry of ordered) {
    if (entry.kind === "block") {
      if (entry.block.kind === "separator") {
        currentCard = null;
        currentGroupName = "";
        pendingBlockTitle = "";
        pendingBlockSub = "";
      } else {
        pendingBlockTitle = entry.block.label || "";
        pendingBlockSub = entry.block.description || "";
        currentCard = null;
        currentGroupName = "";
      }
      continue;
    }

    const variable = entry.variable;
    const param = variable.parameter;
    if (!shouldShowWorkflowVariable(variable, form, byID)) continue;

    const val = parameterValue(form, variable);
    const isJsonObject = String(variable.type || "").includes("json")
      || STRUCTURED_JSON_SCHEMAS[param.id]
      || (val !== null && typeof val === "object" && !Array.isArray(val));

    if (isJsonObject) {
      // Structured JSON options get their own dedicated polished card
      currentCard = null;
      currentGroupName = "";
      pendingBlockTitle = "";
      pendingBlockSub = "";
      renderStructuredJsonCard(area, id, form, variable, val);
      continue;
    }

    // Decide card grouping without duplicate titles
    if (!currentCard) {
      const title = pendingBlockTitle || param.group || fallbackTitle;
      const sub = pendingBlockTitle ? pendingBlockSub : (param.group ? "" : fallbackSub);
      ensureCard(title, sub, param.id);
      pendingBlockTitle = "";
      pendingBlockSub = "";
    } else if (param.group && !isRedundantGroupTitle(currentGroupName, param.group)) {
      ensureCard(param.group, "", param.id);
    }

    const triggersRelayout = hasDependencies.has(param.id) || param.control === "multiselect";
    const { control, stack, isModeSelector } = buildWorkflowControl(
      param,
      variable,
      val,
      !!form.conflict,
      newVal => {
        commitWorkflowDraft(id, form, variable, newVal, {
          immediate: isModeSelector || param.control === "multiselect",
          rerender: triggersRelayout,
        });
      },
      () => { form.invalid.add(param.id); }
    );

    createFormRow(currentCard.body, cleanParamLabel(param.label) || param.id, param.description || "", control, { stack });
  }

  if (wsBody) wsBody.scrollTop = prevScroll;
}

/* ==================== Global & Keybinds (Yotta Plugin Panel) ==================== */
const pluginSettings = {
  catalog: null,
  selectedId: "",
  snapshot: null,
  loading: false,
  saving: false,
  error: "",
};

function localePanelLabel(key) {
  return pluginSettings.catalog?.messages?.zh?.[key]
    || pluginSettings.catalog?.messages?.en?.[key]
    || key
    || "";
}

function activePanel() {
  return pluginSettings.catalog?.panels?.find(panel => panel.id === pluginSettings.selectedId);
}

function splitParenHint(label) {
  const m = String(label || "").match(/^(.+?)[（(]([^）)]+)[）)]$/);
  if (!m) return { title: label, hint: "" };
  return { title: m[1].trim(), hint: m[2].trim() };
}

function isKeybindComponent(component, groupId = "") {
  const id = String(component.id || "").toLowerCase();
  const field = String(component.field || "").toLowerCase();
  const gid = String(groupId || "").toLowerCase();
  return id.startsWith("key-") || field.startsWith("key-") || field.startsWith("key_") || gid.includes("key");
}

async function ensurePluginCatalogLoaded() {
  if (pluginSettings.catalog || pluginSettings.loading) return;
  try {
    const cat = await api("/api/console/yotta/plugin-panels");
    pluginSettings.catalog = cat;
    const panels = cat.panels || [];
    if (!activePanel() && panels.length) {
      pluginSettings.selectedId = panels[0].id;
    }
    if (typeof renderTaskList === "function") renderTaskList();
  } catch {
    // ignore until engine is ready
  }
}

async function refreshPluginSettings(id = "") {
  if (pluginSettings.loading || pluginSettings.saving) return;
  pluginSettings.loading = true;
  pluginSettings.error = "";
  if (id) pluginSettings.selectedId = id;
  if (activeTab === "global") renderWorkspace();
  try {
    if (!id || !pluginSettings.catalog) {
      pluginSettings.catalog = await api("/api/console/yotta/plugin-panels");
    }
    const panels = pluginSettings.catalog.panels || [];
    if (!activePanel()) pluginSettings.selectedId = panels[0]?.id || "";
    if (pluginSettings.selectedId) {
      pluginSettings.snapshot = await api("/api/console/yotta/plugin-panels/" + encodeURIComponent(pluginSettings.selectedId));
    } else {
      pluginSettings.snapshot = null;
    }
  } catch (error) {
    pluginSettings.error = error.message;
  } finally {
    pluginSettings.loading = false;
    if (typeof renderTaskList === "function") renderTaskList();
    if (activeTab === "global") renderWorkspace();
  }
}

async function sendPluginSetting(component, value, toastMsg = "") {
  if (pluginSettings.loading || pluginSettings.saving || !pluginSettings.snapshot) return;
  const id = pluginSettings.selectedId;
  const snapshot = pluginSettings.snapshot;
  pluginSettings.saving = true;
  pluginSettings.error = "";
  setSaveState("saving");
  try {
    const result = await api("/api/console/yotta/plugin-panels/" + encodeURIComponent(id) + "/events", "POST", {
      sessionId: snapshot.sessionId,
      eventId: crypto.randomUUID(),
      componentId: component.id,
      name: component.event,
      revision: snapshot.controlRevisions?.[component.id] ?? 0,
      value,
    });
    pluginSettings.snapshot = result.snapshot;
    setSaveState("saved");
    if (toastMsg) showToast(toastMsg);
  } catch (error) {
    pluginSettings.error = error.message;
    pluginSettings.snapshot = null;
    setSaveState("idle");
    showToast("保存失败：" + error.message, "error");
  } finally {
    pluginSettings.saving = false;
    if (activeTab === "global") renderWorkspace();
  }
}

function findResetComponent(components) {
  for (const c of components || []) {
    if (c.kind === "button" && c.event && String(c.id || "").includes("reset")) return c;
    if (c.children) {
      const found = findResetComponent(c.children);
      if (found) return found;
    }
  }
  return null;
}

function renderPluginComponents(parent, components, snapshot, groupId = "") {
  const locked = pluginSettings.saving || ["stale", "unavailable", "ended"].includes(snapshot.status);

  for (const component of components || []) {
    const rawLabel = localePanelLabel(component.titleKey);

    if (component.kind === "group") {
      const meta = pickGroupMeta(rawLabel, component.id);
      const { card, body } = createGroupCard(rawLabel, "", meta.overline, meta.icon);
      renderPluginComponents(body, component.children || [], snapshot, component.id);
      if (body.querySelector(".form-row")) parent.appendChild(card);
      continue;
    }

    if (!["toggle", "input", "select"].includes(component.kind) || !component.event) continue;

    const value = snapshot.values?.[component.field];
    const { title, hint } = splitParenHint(rawLabel);

    let control = null;
    let helpText = hint;

    if (component.kind === "toggle") {
      control = createSwitch(value === true, locked, checked => sendPluginSetting(component, checked));
    } else if (component.kind === "select") {
      const opts = (component.options || []).map(o => ({
        value: o.value,
        label: localePanelLabel(o.labelKey) || String(o.value),
      }));
      control = createSelect(opts, value ?? "", locked, v => sendPluginSetting(component, v));
    } else if (isKeybindComponent(component, groupId)) {
      helpText = hint ? `${hint} · 点击键帽后按下目标按键` : "点击键帽后按下目标按键";
      control = createKeybindBox(value ?? "", locked, key => sendPluginSetting(component, key, `已将「${title}」修改为 ${key.toUpperCase()}`));
    } else {
      control = createTextInput(value ?? "", { disabled: locked }, v => sendPluginSetting(component, v));
    }

    createFormRow(parent, title, helpText, control);
  }
}

function renderPluginSettings(body, actions) {
  const prevScroll = body.scrollTop;
  body.replaceChildren();
  actions.replaceChildren();

  const panels = pluginSettings.catalog?.panels || [];
  if (panels.length > 1) {
    const picker = document.createElement("select");
    picker.className = "ctrl-select";
    picker.setAttribute("aria-label", "选择插件配置面板");
    for (const panel of panels) {
      picker.add(new Option(localePanelLabel(panel.definition.titleKey) || panel.ownerName, panel.id));
    }
    picker.value = pluginSettings.selectedId;
    picker.disabled = pluginSettings.loading || pluginSettings.saving;
    picker.addEventListener("change", () => refreshPluginSettings(picker.value));
    actions.appendChild(picker);
  }

  const panel = activePanel();
  const resetComp = panel ? findResetComponent(panel.definition.components) : null;
  if (resetComp && pluginSettings.snapshot) {
    const resetBtn = document.createElement("button");
    resetBtn.type = "button";
    resetBtn.className = "btn-ghost-sm";
    resetBtn.textContent = localePanelLabel(resetComp.titleKey) || "恢复默认";
    resetBtn.disabled = pluginSettings.loading || pluginSettings.saving;
    resetBtn.addEventListener("click", () => {
      if (confirm("确定恢复该插件的全部配置项与按键为默认值吗？")) {
        sendPluginSetting(resetComp, true, "已恢复默认配置");
      }
    });
    actions.appendChild(resetBtn);
  }

  const refreshBtn = document.createElement("button");
  refreshBtn.type = "button";
  refreshBtn.className = "icon-btn";
  refreshBtn.title = "刷新插件配置";
  refreshBtn.innerHTML = ICONS.refresh;
  refreshBtn.disabled = pluginSettings.loading || pluginSettings.saving;
  refreshBtn.addEventListener("click", () => refreshPluginSettings());
  actions.appendChild(refreshBtn);

  if (!pluginSettings.catalog && !pluginSettings.error && !pluginSettings.loading) {
    body.appendChild(createEmptyCard("正在读取插件配置…"));
    void refreshPluginSettings();
    return;
  }

  if (pluginSettings.loading && !pluginSettings.snapshot) {
    body.appendChild(createEmptyCard("正在同步插件配置…"));
    return;
  }

  if (pluginSettings.error) {
    body.appendChild(createInlineBanner(pluginSettings.error, {
      error: true,
      actionLabel: "重新读取",
      onAction: () => refreshPluginSettings(),
    }));
  }

  if (!panels.length) {
    body.appendChild(createEmptyCard("当前未检测到提供配置面板的本地插件。", "重试刷新", () => refreshPluginSettings()));
    return;
  }

  if (pluginSettings.snapshot && panel) {
    renderPluginComponents(body, panel.definition.components, pluginSettings.snapshot);
    if (!body.querySelector(".group-card")) {
      body.appendChild(createEmptyCard("当前插件面板没有可修改的配置项。"));
    }
  }

  body.scrollTop = prevScroll;
}
