/* ==================== 星枢 · 官方与社区扩展市场 ==================== */
(function () {
  let marketOpen = false;
  let marketData = null;
  let marketLoading = false;
  let marketFilterGame = "all";
  let marketFilterKind = "all";
  let marketSearch = "";
  let marketPollTimer = null;
  let marketPollingJobId = "";
  let marketLastLoadErr = "";
  let pendingPlan = null;
  let lastHandledTerminalJobId = "";
  let dismissedJobId = "";
  let bodyDelegationBound = false;

  function fmtSize(bytes) {
    const n = Number(bytes || 0);
    if (n <= 0) return "—";
    if (n >= 1024 * 1024) return (n / (1024 * 1024)).toFixed(1) + " MB";
    if (n >= 1024) return (n / 1024).toFixed(1) + " KB";
    return n + " B";
  }

  function kindMeta(kind) {
    switch (kind) {
      case "bundle":   return { label: "一键包", cls: "mkt-kind-bundle" };
      case "plugin":   return { label: "插件", cls: "mkt-kind-plugin" };
      case "workflow": return { label: "工作流", cls: "mkt-kind-workflow" };
      default:         return { label: kind || "扩展", cls: "" };
    }
  }

  function updateRailBadge() {
    const btn = document.getElementById("btnMarketPage");
    const dot = document.getElementById("marketDot");
    if (btn) btn.classList.toggle("active", marketOpen);
    if (dot && marketData && Array.isArray(marketData.entries)) {
      const hasUpd = marketData.entries.some(
        e => e.status === "update_available" && e.installedVersion &&
             e.installedVersion !== "本地已导入" && e.installedVersion !== "部分已装"
      );
      dot.classList.toggle("show", hasUpd);
    }
  }

  function isJobRunning(job) {
    if (!job) return false;
    return job.state && job.state !== "done" && job.state !== "error";
  }

  async function handleJobTerminal(j) {
    if (!j || j.id === lastHandledTerminalJobId) return;
    lastHandledTerminalJobId = j.id;
    if (j.state === "done") {
      showToast(j.message || "扩展安装完成");
      if (j.snapshot && typeof snap !== "undefined") {
        snap = j.snapshot;
        if (typeof renderAll === "function") renderAll();
      }
      if (typeof loadYottaCatalogSilent === "function") loadYottaCatalogSilent();
      await loadMarketCatalog(false, true);
    } else if (j.state === "error") {
      showToast(j.message || "扩展安装失败", "error");
      if (typeof loadYottaCatalogSilent === "function") loadYottaCatalogSilent();
      await loadMarketCatalog(false, true);
    }
  }

  function stopJobPolling() {
    if (marketPollTimer) {
      clearTimeout(marketPollTimer);
      marketPollTimer = null;
    }
    marketPollingJobId = "";
  }

  function ensureJobPolling(job) {
    if (!isJobRunning(job)) {
      stopJobPolling();
      return;
    }
    const targetId = job.id;
    if (marketPollTimer && marketPollingJobId === targetId) return;
    stopJobPolling();
    marketPollingJobId = targetId;

    const tick = async () => {
      if (marketPollingJobId !== targetId) return;
      try {
        const j = await api("/api/console/market/jobs/" + encodeURIComponent(targetId));
        if (marketData) marketData.activeJob = j;
        renderJobBanner(j);
        if (!isJobRunning(j)) {
          stopJobPolling();
          await handleJobTerminal(j);
          return;
        }
      } catch {
        // Retry once after backoff on transient local restart hiccup.
      }
      if (marketPollingJobId === targetId) {
        marketPollTimer = setTimeout(tick, 450);
      }
    };
    marketPollTimer = setTimeout(tick, 450);
  }

  function renderJobBanner(job) {
    const el = document.getElementById("marketJobBanner");
    if (!el) return;
    if (!job || (!isJobRunning(job) && job.id && job.id === dismissedJobId)) {
      el.classList.add("hidden");
      el.innerHTML = "";
      return;
    }
    el.classList.remove("hidden");
    const running = isJobRunning(job);
    const pct = Math.max(0, Math.min(100, Number(job.percent || 0)));
    const stateCls = job.state === "done" ? "done" : job.state === "error" ? "error" : "running";
    const metaRight = running && job.totalDownloadBytes > 0
      ? `${fmtSize(job.downloadedBytes)} / ${fmtSize(job.totalDownloadBytes)} · ${pct}%`
      : (job.state === "done" ? "已完成" : job.state === "error" ? "失败" : `${pct}%`);
    const warnsHtml = (job.warnings && job.warnings.length)
      ? `<div class="mkt-job-warns">${job.warnings.map(w => `<div>⚠ ${escapeHtml(w)}</div>`).join("")}</div>`
      : "";
    el.innerHTML = `
      <div class="mkt-job-card ${stateCls}">
        <div class="mkt-job-top">
          <div class="mkt-job-title">
            <span class="mkt-job-dot"></span>
            <strong>${escapeHtml(job.entryName || job.entryId)}</strong>
            <span class="mkt-job-msg">${escapeHtml(job.message || "")}</span>
          </div>
          <div class="mkt-job-right">
            <span class="tnum">${escapeHtml(metaRight)}</span>
            ${!running ? `<button type="button" class="btn-ghost-sm" style="height:24px;padding:0 8px;" onclick="window._marketDismissJob()">关闭提示</button>` : ""}
          </div>
        </div>
        <div class="upd-bar"><div class="upd-bar-fill" style="width:${pct}%;"></div></div>
        ${warnsHtml}
      </div>
    `;
  }

  window._marketDismissJob = function () {
    if (marketData?.activeJob?.id) dismissedJobId = marketData.activeJob.id;
    if (marketData) marketData.activeJob = null;
    renderJobBanner(null);
  };

  async function loadMarketCatalog(forceRefresh = false, silent = false) {
    if (marketLoading) return;
    marketLoading = true;
    if (!silent && marketOpen) renderMarketPage();
    try {
      const q = forceRefresh ? "?refresh=1" : "";
      const data = await api("/api/console/market/catalog" + q);
      marketData = data;
      marketLastLoadErr = "";
      updateRailBadge();
      if (data.activeJob) {
        if (isJobRunning(data.activeJob)) {
          ensureJobPolling(data.activeJob);
        } else if (marketPollingJobId === data.activeJob.id) {
          stopJobPolling();
          await handleJobTerminal(data.activeJob);
        }
      }
    } catch (e) {
      marketLastLoadErr = e.message || "网络错误";
      if (!silent) showToast("拉取扩展市场失败：" + marketLastLoadErr, "error");
    } finally {
      marketLoading = false;
      if (marketOpen) renderMarketPage();
    }
  }

  function bindMarketDelegation() {
    if (bodyDelegationBound) return;
    const body = document.getElementById("marketPageBody");
    const srcList = document.getElementById("mktSourcesList");
    if (body) {
      body.addEventListener("click", (ev) => {
        const gameBtn = ev.target.closest("[data-mkt-game]");
        if (gameBtn) {
          marketFilterGame = gameBtn.dataset.mktGame || "all";
          renderMarketPage();
          return;
        }
        const kindBtn = ev.target.closest("[data-mkt-kind]");
        if (kindBtn) {
          marketFilterKind = kindBtn.dataset.mktKind || "all";
          renderMarketPage();
          return;
        }
        const actBtn = ev.target.closest("[data-mkt-install-entry]");
        if (actBtn && !actBtn.disabled) {
          void openPlanModal(actBtn.dataset.mktInstallSource || "", actBtn.dataset.mktInstallEntry || "");
        }
      });
      body.addEventListener("input", (ev) => {
        if (ev.target && ev.target.id === "marketSearchInput") {
          marketSearch = ev.target.value || "";
          renderMarketGridOnly();
        }
      });
    }
    if (srcList) {
      srcList.addEventListener("click", (ev) => {
        const delBtn = ev.target.closest("[data-mkt-del-source]");
        if (delBtn) {
          void deleteCustomSource(delBtn.dataset.mktDelSource || "");
        }
      });
    }
    bodyDelegationBound = true;
  }

  function computeFilteredEntries() {
    const allEntries = marketData?.entries || [];
    const filtered = allEntries.filter(e => {
      if (marketFilterGame !== "all" && (e.gameKey || "other") !== marketFilterGame) return false;
      if (marketFilterKind !== "all" && e.kind !== marketFilterKind) return false;
      if (marketSearch.trim()) {
        const q = marketSearch.trim().toLowerCase();
        const hay = `${e.name} ${e.summary} ${e.author} ${e.gameName} ${(e.tags || []).join(" ")} ${e.id}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
    const kindWeight = { bundle: 0, plugin: 1, workflow: 2 };
    filtered.sort((a, b) => {
      if (a.trustedOfficial !== b.trustedOfficial) return a.trustedOfficial ? -1 : 1;
      const wa = kindWeight[a.kind] ?? 9;
      const wb = kindWeight[b.kind] ?? 9;
      if (wa !== wb) return wa - wb;
      return (a.name || "").localeCompare(b.name || "", "zh-Hans");
    });
    return filtered;
  }

  function renderMarketGridOnly() {
    const gridHost = document.getElementById("marketGridHost");
    if (!gridHost) return;
    const filtered = computeFilteredEntries();
    const running = isJobRunning(marketData?.activeJob);
    const engineOffline = !marketData?.engineOnline;
    gridHost.innerHTML = filtered.length
      ? filtered.map(e => renderEntryCard(e, running, engineOffline)).join("")
      : `<div class="mkt-empty" style="grid-column:1/-1;">没有符合当前筛选条件的扩展</div>`;
  }

  function renderMarketPage() {
    bindMarketDelegation();
    const body = document.getElementById("marketPageBody");
    if (!body) return;

    renderJobBanner(marketData?.activeJob || null);

    if (marketLoading && !marketData) {
      body.innerHTML = `<div class="mkt-empty">正在加载扩展列表…</div>`;
      return;
    }
    if (marketLastLoadErr && !marketData) {
      body.innerHTML = `<div class="mkt-empty">加载失败：${escapeHtml(marketLastLoadErr)}</div>`;
      return;
    }

    const sources = marketData?.sources || [];
    const allEntries = marketData?.entries || [];
    const gameMap = new Map();
    allEntries.forEach(e => {
      const k = e.gameKey || "other";
      if (!gameMap.has(k)) gameMap.set(k, e.gameName || k);
    });

    const sourceErrors = sources.filter(s => s.error);
    const errBanner = sourceErrors.length
      ? `<div class="mkt-warn-banner">${sourceErrors.map(s => `<div>⚠ 「${escapeHtml(s.name)}」连接失败：${escapeHtml(s.error)}</div>`).join("")}</div>`
      : "";

    const engineWarn = marketData && !marketData.engineOnline
      ? `<div class="mkt-warn-banner">⚠ 本地 Yotta 引擎当前未在线，请等待右上角引擎连接就绪后再安装。</div>`
      : "";

    // Primary navigation: Games
    const gameTabs = [
      `<button type="button" class="mkt-game-tab ${marketFilterGame === "all" ? "active" : ""}" data-mkt-game="all">全部游戏</button>`,
      ...Array.from(gameMap.entries()).map(([k, name]) =>
        `<button type="button" class="mkt-game-tab ${marketFilterGame === k ? "active" : ""}" data-mkt-game="${escapeHtml(k)}">${escapeHtml(name)}</button>`
      ),
    ].join("");

    // Secondary filter: Types
    const kinds = [
      ["all", "全部"],
      ["bundle", "一键包"],
      ["plugin", "插件"],
      ["workflow", "工作流"],
    ];
    const kindPills = kinds.map(([k, lbl]) =>
      `<button type="button" class="mkt-pill ${marketFilterKind === k ? "active" : ""}" data-mkt-kind="${k}">${lbl}</button>`
    ).join("");

    body.innerHTML = `
      <div class="mkt-container">
        ${engineWarn}
        ${errBanner}
        <div class="mkt-toolbar">
          <div class="mkt-primary-bar">
            <div class="mkt-game-tabs">${gameTabs}</div>
            <input id="marketSearchInput" class="ctrl-input mkt-search" placeholder="搜索扩展名称、作者或标签…" value="${escapeHtml(marketSearch)}">
          </div>
          <div class="mkt-secondary-bar">
            <div class="mkt-pills">${kindPills}</div>
          </div>
        </div>
        <div id="marketGridHost" class="mkt-grid"></div>
      </div>
    `;
    renderMarketGridOnly();
  }

  function renderEntryCard(e, jobRunning, engineOffline) {
    const km = kindMeta(e.kind);
    const trustHtml = e.trustedOfficial
      ? `<span class="mkt-trust official">官方</span>`
      : `<span class="mkt-trust community" title="第三方订阅源：${escapeHtml(e.sourceName)}">第三方</span>`;

    let statusBadge = "";
    let actionHtml = "";
    const disabled = jobRunning || engineOffline || e.status === "revoked";

    if (e.status === "installed") {
      statusBadge = `<span class="mkt-st ok">已安装</span>`;
      actionHtml = `<span class="mkt-latest-lbl">已是最新版本</span>`;
    } else if (e.status === "update_available") {
      const hasExactOldVer = e.installedVersion && e.installedVersion !== "本地已导入" && e.installedVersion !== "部分已装";
      const badgeTxt = hasExactOldVer ? `v${e.installedVersion} → v${e.version}` : "可更新";
      statusBadge = `<span class="mkt-st upd">${escapeHtml(badgeTxt)}</span>`;
      actionHtml = `<button type="button" class="btn-modal-primary mkt-act-btn" ${disabled ? "disabled" : ""}
        data-mkt-install-source="${escapeHtml(e.sourceId)}"
        data-mkt-install-entry="${escapeHtml(e.id)}">更新</button>`;
    } else if (e.status === "revoked") {
      statusBadge = `<span class="mkt-st revoked">已下架</span>`;
      actionHtml = `<span class="mkt-latest-lbl">不可用</span>`;
    } else {
      actionHtml = `<button type="button" class="btn-modal-primary mkt-act-btn" ${disabled ? "disabled" : ""}
        data-mkt-install-source="${escapeHtml(e.sourceId)}"
        data-mkt-install-entry="${escapeHtml(e.id)}">安装</button>`;
    }

    const sizeText = e.artifact ? fmtSize(e.artifact.size) : (e.includes ? `含 ${e.includes.length} 项` : "—");
    const deps = [];
    if (Array.isArray(e.requires) && e.requires.length) {
      deps.push("依赖：" + e.requires.map(d => `${d.id} v${d.version}`).join("、"));
    }
    if (Array.isArray(e.includes) && e.includes.length) {
      deps.push("包含：" + e.includes.map(d => d.id).join("、"));
    }
    const depsHtml = deps.length
      ? `<div class="mkt-card-deps">${deps.map(x => `<div>${escapeHtml(x)}</div>`).join("")}</div>`
      : "";
    const changelogHtml = e.changelog
      ? `<details class="mkt-changelog"><summary>更新说明</summary><div class="mkt-changelog-body">${escapeHtml(e.changelog)}</div></details>`
      : "";
    const tagsHtml = (e.tags && e.tags.length)
      ? `<div class="mkt-tags">${e.tags.map(t => `<span class="mkt-tag">${escapeHtml(t)}</span>`).join("")}</div>`
      : "";

    return `
      <article class="group-card mkt-card ${e.kind === "bundle" ? "is-bundle" : ""}">
        <div class="mkt-card-head">
          <div class="mkt-card-badges">
            <span class="mkt-game-tag">${escapeHtml(e.gameName || e.gameKey)}</span>
            <span class="mkt-kind ${km.cls}">${km.label}</span>
            ${trustHtml}
          </div>
          ${statusBadge}
        </div>
        <div class="mkt-card-title-row">
          <h3 class="mkt-card-title">${escapeHtml(e.name)}</h3>
          <span class="mkt-ver tnum">v${escapeHtml(e.version)}</span>
        </div>
        <p class="mkt-card-summary">${escapeHtml(e.summary || "")}</p>
        ${tagsHtml}
        ${depsHtml}
        ${changelogHtml}
        <div class="mkt-card-foot">
          <div class="mkt-card-meta">
            <span>${escapeHtml(e.author || "—")}</span>
            <span>·</span>
            <span class="tnum">${escapeHtml(sizeText)}</span>
          </div>
          ${actionHtml}
        </div>
      </article>
    `;
  }

  /* ==================== Pre-Install Plan & Risk Modal ==================== */
  async function openPlanModal(sourceId, entryId) {
    try {
      const plan = await api("/api/console/market/plan", "POST", {
        sourceId,
        entryId,
        targetGameId: "",
      });
      pendingPlan = plan;
      renderPlanModal(plan);
      document.getElementById("marketPlanModalBackdrop").classList.add("open");
    } catch (e) {
      showToast("解析依赖计划失败：" + e.message, "error");
    }
  }

  function renderPlanModal(plan) {
    const title = document.getElementById("mktPlanTitle");
    const body = document.getElementById("mktPlanBody");
    const btnConfirm = document.getElementById("btnMktPlanConfirm");
    if (!body || !title || !btnConfirm) return;

    title.textContent = `安装确认 · ${plan.entryName} v${plan.entryVersion}`;

    const actionLabels = {
      install: { text: "新安装", cls: "ok" },
      update:  { text: "原地升级", cls: "upd" },
      skip:    { text: "已是最新（跳过）", cls: "skip" },
    };

    const itemsHtml = (plan.items || []).map(it => {
      const act = actionLabels[it.action] || { text: it.action, cls: "" };
      const verLine = it.installedVersion
        ? `${escapeHtml(it.installedVersion)} → v${escapeHtml(it.version)}`
        : `v${escapeHtml(it.version)}`;
      const extraHint = (it.kind === "workflow" && it.existingTaskId)
        ? `<span class="mkt-plan-hint">将原地替换并自动保留原有参数</span>`
        : "";
      return `
        <div class="mkt-plan-item">
          <div class="mkt-plan-item-left">
            <span class="mkt-kind ${kindMeta(it.kind).cls}">${kindMeta(it.kind).label}</span>
            <div>
              <div class="mkt-plan-name">${escapeHtml(it.name)} <span class="tnum" style="color:var(--text-3);font-weight:400;">${verLine}</span></div>
              <div class="mkt-plan-sha tnum" style="word-break:break-all;">SHA-256: ${escapeHtml(it.sha256 || "")} · ${fmtSize(it.size)} ${extraHint}</div>
            </div>
          </div>
          <span class="mkt-plan-act ${act.cls}">${act.text}</span>
        </div>
      `;
    }).join("");

    const activeCount = (plan.items || []).filter(i => i.action !== "skip").length;
    const summaryText = activeCount === 0
      ? "所有组件均已处于最新状态，点击确认可跳过重复下载。"
      : `将下载 ${activeCount} 项文件（共 ${fmtSize(plan.totalDownloadBytes)}），全部通过 SHA-256 校验后再执行安装` +
        (plan.needsRestart ? "；插件导入完成后将自动重载本地 Yotta 引擎 1 次。" : "；纯工作流部署，无需重启引擎。");

    let riskHtml = "";
    if (plan.requiresRiskConfirm) {
      riskHtml = `
        <div class="mkt-risk-box">
          <div class="mkt-risk-title">⚠ 第三方可执行插件安全提示</div>
          <div class="mkt-risk-desc">
            该扩展来自非官方订阅源「<strong>${escapeHtml(plan.sourceName)}</strong>」，包含可执行的 <code>.ynp</code> 插件程序，安装后将以本机用户权限运行。请务必确认作者与来源可信，并核对上方 SHA-256 摘要。
          </div>
          <label class="mkt-risk-check">
            <input id="mktRiskCheckbox" type="checkbox" onchange="window._marketSyncRiskConfirm()">
            <span>我已核实该第三方来源可信，并自愿承担安装风险</span>
          </label>
        </div>
      `;
    }

    body.innerHTML = `
      <div class="mkt-plan-summary">${escapeHtml(summaryText)}</div>
      <div class="mkt-plan-list">${itemsHtml}</div>
      ${riskHtml}
    `;

    btnConfirm.disabled = !!plan.requiresRiskConfirm;
    btnConfirm.textContent = activeCount === 0 ? "确认（无需下载）" : (plan.needsRestart ? "下载安装并自动重载引擎" : "开始下载并安装");
  }

  window._marketSyncRiskConfirm = function () {
    const cb = document.getElementById("mktRiskCheckbox");
    const btn = document.getElementById("btnMktPlanConfirm");
    if (btn) btn.disabled = !(cb && cb.checked);
  };

  window.closeMarketPlanModal = function () {
    document.getElementById("marketPlanModalBackdrop").classList.remove("open");
    pendingPlan = null;
  };

  window.confirmMarketInstall = async function () {
    if (!pendingPlan) return;
    const confirmExec = !!(pendingPlan.requiresRiskConfirm && document.getElementById("mktRiskCheckbox")?.checked);
    const req = {
      sourceId: pendingPlan.sourceId,
      entryId: pendingPlan.entryId,
      targetGameId: pendingPlan.targetGameId || "",
      planId: pendingPlan.planId || "",
      confirmThirdPartyExec: confirmExec,
    };
    try {
      const job = await api("/api/console/market/install", "POST", req);
      window.closeMarketPlanModal();
      if (marketData) marketData.activeJob = job;
      renderJobBanner(job);
      renderMarketPage();
      ensureJobPolling(job);
      showToast(`已开始安装「${job.entryName}」`);
    } catch (e) {
      showToast("启动安装失败：" + e.message, "error");
    }
  };

  /* ==================== Custom Sources & Mirror Modal ==================== */
  window.openMarketSourcesModal = async function () {
    bindMarketDelegation();
    try {
      const res = await api("/api/console/market/sources");
      const sel = document.getElementById("mktMirrorSel");
      if (sel && res.officialMirror) sel.value = res.officialMirror;
      renderSourcesModal(res.sources || []);
      document.getElementById("marketSourcesModalBackdrop").classList.add("open");
    } catch (e) {
      showToast("读取设置失败：" + e.message, "error");
    }
  };

  window.saveMarketMirrorSetting = async function (mirror) {
    try {
      await api("/api/console/market/config", "POST", { officialMirror: mirror });
      showToast(mirror === "github" ? "已切换为国际线路" : "已切换为国内线路");
      await loadMarketCatalog(true, true);
    } catch (e) {
      showToast("保存线路失败：" + e.message, "error");
    }
  };

  window.closeMarketSourcesModal = function () {
    document.getElementById("marketSourcesModalBackdrop").classList.remove("open");
  };

  function renderSourcesModal(customSources) {
    const list = document.getElementById("mktSourcesList");
    if (!list) return;
    if (!customSources || !customSources.length) {
      list.innerHTML = "";
      return;
    }
    const rows = customSources.map(s => `
      <div class="mkt-src-row">
        <div class="mkt-src-info">
          <div class="mkt-src-name">${escapeHtml(s.name)} <span class="mkt-trust community">第三方</span></div>
          <div class="mkt-src-url tnum">${escapeHtml(s.url)}</div>
        </div>
        <button type="button" class="btn-danger-sm" data-mkt-del-source="${escapeHtml(s.id)}">移除</button>
      </div>
    `);
    list.innerHTML = rows.join("");
  }

  window.addMarketCustomSource = async function () {
    const nameEl = document.getElementById("mktSrcNameInp");
    const urlEl = document.getElementById("mktSrcUrlInp");
    const btn = document.getElementById("btnMktAddSrc");
    const url = (urlEl?.value || "").trim();
    const name = (nameEl?.value || "").trim();
    if (!url) {
      showToast("请输入 HTTPS 订阅源地址", "warn");
      return;
    }
    if (btn) btn.disabled = true;
    try {
      const res = await api("/api/console/market/sources", "POST", { name, url });
      if (nameEl) nameEl.value = "";
      if (urlEl) urlEl.value = "";
      renderSourcesModal(res.sources || []);
      showToast(`已添加第三方订阅源「${res.source?.name || name}」`);
      await loadMarketCatalog(true, true);
    } catch (e) {
      showToast(e.message, "error");
    } finally {
      if (btn) btn.disabled = false;
    }
  };

  async function deleteCustomSource(id) {
    try {
      const res = await api("/api/console/market/sources/" + encodeURIComponent(id), "DELETE");
      renderSourcesModal(res.sources || []);
      showToast("已移除第三方订阅源");
      await loadMarketCatalog(true, true);
    } catch (e) {
      showToast("移除失败：" + e.message, "error");
    }
  }

  /* ==================== Account Login & One-Click Publish ==================== */
  let marketAccount = null;
  let devicePollTimer = null;
  let deviceFlowState = null;
  let openPublishAfterLogin = false;

  let inspectedPkg = null;
  let publishJob = null;
  let publishPollTimer = null;

  function safeGitHubUrl(u) {
    try {
      const parsed = new URL(String(u || "").trim());
      if (parsed.protocol === "https:" && (parsed.hostname === "github.com" || parsed.hostname.endsWith(".github.com"))) {
        return parsed.href;
      }
    } catch {}
    return "";
  }

  function avatarHtml(acc, size) {
    const initial = escapeHtml((acc?.login || "U").slice(0, 1).toUpperCase());
    const imgCls = size === "lg" ? "mkt-acct-avatar-lg" : "mkt-acct-avatar";
    const fbCls = size === "lg" ? "mkt-acct-avatar-fallback lg" : "mkt-acct-avatar-fallback sm";
    if (!acc?.avatarUrl) {
      return `<span class="${fbCls}">${initial}</span>`;
    }
    const src = "/api/console/market/account/avatar?u=" + encodeURIComponent(acc.login || "");
    return `<img class="${imgCls}" src="${src}" alt="" onerror="this.style.display='none';if(this.nextElementSibling)this.nextElementSibling.style.display='inline-flex';"><span class="${fbCls}" style="display:none;">${initial}</span>`;
  }

  function updateAccountButton() {
    const btn = document.getElementById("btnMarketAccount");
    if (!btn) return;
    if (marketAccount && marketAccount.loggedIn) {
      btn.innerHTML = `${avatarHtml(marketAccount, "sm")}<span>@${escapeHtml(marketAccount.login)}</span>`;
      btn.title = marketAccount.isMaintainer ? "官方维护者 · 点击管理账号" : "社区贡献者 · 点击管理账号";
    } else {
      btn.textContent = "登录账号";
      btn.title = "登录 GitHub 账号以发布扩展";
    }
  }

  async function loadMarketAccount() {
    try {
      marketAccount = await api("/api/console/market/account");
      updateAccountButton();
    } catch {}
  }

  function stopDevicePolling() {
    if (devicePollTimer) {
      clearTimeout(devicePollTimer);
      devicePollTimer = null;
    }
    deviceFlowState = null;
  }

  window.openMarketAccountModal = async function () {
    await loadMarketAccount();
    renderAccountModal();
    document.getElementById("marketAccountModalBackdrop").classList.add("open");
  };

  window.closeMarketAccountModal = function () {
    stopDevicePolling();
    openPublishAfterLogin = false;
    document.getElementById("marketAccountModalBackdrop").classList.remove("open");
  };

  function renderAccountModal() {
    const body = document.getElementById("mktAccountBody");
    if (!body) return;
    const acc = marketAccount || {};
    if (acc.loggedIn) {
      const roleBadge = acc.isMaintainer
        ? `<span class="mkt-trust official">官方维护者</span>`
        : `<span class="mkt-game-tag">社区贡献者</span>`;
      body.innerHTML = `
        <div class="mkt-acct-hero">
          <div class="mkt-acct-hero-left">
            ${avatarHtml(acc, "lg")}
            <div>
              <div style="font-size:14px;font-weight:600;color:var(--text-1);display:flex;align-items:center;gap:8px;">
                <span>${escapeHtml(acc.name || acc.login)}</span>
                ${roleBadge}
              </div>
              <div style="font-size:12px;color:var(--text-3);margin-top:2px;">@${escapeHtml(acc.login)}</div>
            </div>
          </div>
          <button type="button" class="btn-danger-sm" onclick="logoutMarketAccount()">退出登录</button>
        </div>
        <div style="display:flex;justify-content:flex-end;">
          <button type="button" class="btn-modal-primary" onclick="closeMarketAccountModal(); openMarketPublishModal();">前往发布扩展</button>
        </div>
      `;
      return;
    }

    let deviceHtml = "";
    if (deviceFlowState) {
      const uri = safeGitHubUrl(deviceFlowState.verificationUri);
      deviceHtml = `
        <div class="group-card" style="padding:12px 14px;display:flex;flex-direction:column;gap:8px;">
          <div style="font-size:12.5px;color:var(--text-2);">请在浏览器中打开授权页面并输入下方授权码：</div>
          <div class="mkt-device-code">${escapeHtml(deviceFlowState.userCode)}</div>
          <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;">
            ${uri ? `<a href="${escapeHtml(uri)}" target="_blank" rel="noopener noreferrer" style="font-size:12px;color:var(--accent);">打开 GitHub 授权页 →</a>` : "<span></span>"}
            <span style="font-size:12px;color:var(--text-3);">等待确认授权中…</span>
          </div>
        </div>
      `;
    } else if (acc.deviceFlowEnabled) {
      deviceHtml = `
        <button type="button" class="btn-modal-primary" style="width:100%;justify-content:center;" onclick="startMarketDeviceLogin()">浏览器授权登录 GitHub</button>
      `;
    }

    const ghCliHtml = acc.ghCliAvailable
      ? `
        <button id="btnMktLoginGHCLI" type="button" class="btn-accent-sm" style="width:100%;height:34px;justify-content:center;" onclick="loginMarketFromGHCLI()">从本机 GitHub CLI 一键登录</button>
      `
      : "";

    body.innerHTML = `
      <div style="display:flex;flex-direction:column;gap:12px;">
        <div class="form-help">使用 GitHub 账号登录后，即可在星枢内直接上传工作流或插件并提交至官方扩展市场。</div>
        ${deviceHtml}
        ${ghCliHtml}
        <div class="group-card" style="padding:12px 14px;display:flex;flex-direction:column;gap:8px;">
          <div style="display:flex;align-items:center;justify-content:space-between;">
            <span style="font-size:12.5px;font-weight:600;color:var(--text-1);">使用 GitHub Token 登录</span>
            <a href="https://github.com/settings/tokens/new?scopes=public_repo,read:user&description=AstralHub-Market" target="_blank" rel="noopener noreferrer" style="font-size:11.5px;color:var(--accent);text-decoration:none;">创建 Token →</a>
          </div>
          <div style="display:flex;gap:8px;">
            <input id="mktTokenInp" type="password" class="ctrl-input" style="flex:1;" placeholder="粘贴 ghp_... 或 github_pat_...">
            <button id="btnMktLoginTok" type="button" class="btn-modal-primary" style="height:34px;padding:0 14px;" onclick="loginMarketWithToken()">登录</button>
          </div>
        </div>
      </div>
    `;
  }

  function onAccountLoggedIn(acc) {
    marketAccount = acc;
    stopDevicePolling();
    updateAccountButton();
    showToast(`已登录 @${acc.login}`);
    const shouldPublish = openPublishAfterLogin;
    openPublishAfterLogin = false;
    if (shouldPublish) {
      window.closeMarketAccountModal();
      void window.openMarketPublishModal();
    } else {
      renderAccountModal();
    }
  }

  window.loginMarketWithToken = async function () {
    const inp = document.getElementById("mktTokenInp");
    const btn = document.getElementById("btnMktLoginTok");
    const token = (inp?.value || "").trim();
    if (!token) {
      showToast("请先粘贴 GitHub Token", "warn");
      return;
    }
    if (btn) btn.disabled = true;
    try {
      const acc = await api("/api/console/market/account/login-token", "POST", { token });
      onAccountLoggedIn(acc);
    } catch (e) {
      showToast(e.message, "error");
    } finally {
      if (btn) btn.disabled = false;
    }
  };

  window.loginMarketFromGHCLI = async function () {
    const btn = document.getElementById("btnMktLoginGHCLI");
    if (btn) btn.disabled = true;
    try {
      const acc = await api("/api/console/market/account/login-gh-cli", "POST", {});
      onAccountLoggedIn(acc);
    } catch (e) {
      showToast(e.message, "error");
    } finally {
      if (btn) btn.disabled = false;
    }
  };

  window.startMarketDeviceLogin = async function () {
    try {
      const res = await api("/api/console/market/account/device/start", "POST", {});
      deviceFlowState = res;
      renderAccountModal();
      const uri = safeGitHubUrl(res.verificationUri);
      if (uri) window.open(uri, "_blank", "noopener,noreferrer");
      const intervalMs = Math.max(3000, Number(res.intervalSec || 5) * 1000);
      const poll = async () => {
        if (!deviceFlowState) return;
        try {
          const p = await api("/api/console/market/account/device/poll", "POST", {});
          if (p.state === "authorized" && p.account) {
            onAccountLoggedIn(p.account);
            return;
          }
          if (p.state === "pending") {
            devicePollTimer = setTimeout(poll, intervalMs);
            return;
          }
          stopDevicePolling();
          renderAccountModal();
        } catch (e) {
          stopDevicePolling();
          renderAccountModal();
          showToast(e.message, "error");
        }
      };
      devicePollTimer = setTimeout(poll, intervalMs);
    } catch (e) {
      showToast(e.message, "error");
    }
  };

  window.logoutMarketAccount = async function () {
    try {
      marketAccount = await api("/api/console/market/account/logout", "POST", {});
      updateAccountButton();
      renderAccountModal();
      showToast("已退出登录");
    } catch (e) {
      showToast("退出失败：" + e.message, "error");
    }
  };

  /* ---- Publish Extension Modal ---- */
  function stopPublishPolling() {
    if (publishPollTimer) {
      clearTimeout(publishPollTimer);
      publishPollTimer = null;
    }
  }

  window.openMarketPublishModal = async function () {
    await loadMarketAccount();
    if (!marketAccount || !marketAccount.loggedIn) {
      openPublishAfterLogin = true;
      showToast("请先登录 GitHub 发布账号", "warn");
      renderAccountModal();
      document.getElementById("marketAccountModalBackdrop").classList.add("open");
      return;
    }
    inspectedPkg = null;
    publishJob = null;
    stopPublishPolling();
    renderPublishModal();
    document.getElementById("marketPublishModalBackdrop").classList.add("open");
    // Refresh catalog in background so plugin dependency versions are always latest.
    void loadMarketCatalog(true, true).then(() => {
      if (inspectedPkg && !publishJob) renderPublishModal();
    });
  };

  window.closeMarketPublishModal = function () {
    stopPublishPolling();
    document.getElementById("marketPublishModalBackdrop").classList.remove("open");
  };

  function getKnownOfficialPlugins() {
    const entries = marketData?.entries || [];
    return entries.filter(e => e.trustedOfficial && e.kind === "plugin");
  }

  function renderPublishModal() {
    const body = document.getElementById("mktPublishBody");
    const submitBtn = document.getElementById("btnMktPublishSubmit");
    const hint = document.getElementById("mktPublishFootHint");
    if (!body || !submitBtn) return;

    if (publishJob) {
      const running = publishJob.state !== "done" && publishJob.state !== "error";
      const pct = Math.max(0, Math.min(100, Number(publishJob.percent || 0)));
      const stateCls = publishJob.state === "done" ? "done" : publishJob.state === "error" ? "error" : "running";
      const prUrl = safeGitHubUrl(publishJob.prUrl);
      const relUrl = safeGitHubUrl(publishJob.releaseUrl);
      const commitUrl = safeGitHubUrl(publishJob.commitUrl);
      const links = [
        prUrl ? `<a class="btn-modal-primary" style="text-decoration:none;height:32px;display:inline-flex;align-items:center;padding:0 14px;" href="${escapeHtml(prUrl)}" target="_blank" rel="noopener noreferrer">查看审核 PR →</a>` : "",
        relUrl ? `<a class="btn-ghost-sm" style="text-decoration:none;height:32px;display:inline-flex;align-items:center;padding:0 12px;" href="${escapeHtml(relUrl)}" target="_blank" rel="noopener noreferrer">查看 Release</a>` : "",
        commitUrl ? `<a class="btn-ghost-sm" style="text-decoration:none;height:32px;display:inline-flex;align-items:center;padding:0 12px;" href="${escapeHtml(commitUrl)}" target="_blank" rel="noopener noreferrer">查看提交</a>` : "",
      ].filter(Boolean).join("");

      body.innerHTML = `
        <div class="mkt-job-card ${stateCls}">
          <div class="mkt-job-top">
            <div class="mkt-job-title">
              <span class="mkt-job-dot"></span>
              <strong>${escapeHtml(publishJob.entryName)} v${escapeHtml(publishJob.version)}</strong>
            </div>
            <span class="tnum" style="font-size:12px;color:var(--text-2);">${pct}%</span>
          </div>
          <div class="mkt-job-msg">${escapeHtml(publishJob.message || "")}</div>
          <div class="upd-bar"><div class="upd-bar-fill" style="width:${pct}%;"></div></div>
          ${links ? `<div style="display:flex;gap:8px;flex-wrap:wrap;padding-top:4px;">${links}</div>` : ""}
        </div>
      `;
      submitBtn.style.display = "none";
      if (hint) hint.textContent = running ? "正在上传并提交，请勿关闭窗口…" : (publishJob.state === "done" ? "发布流程已完成" : "发布遇到错误");
      return;
    }

    submitBtn.style.display = "inline-flex";
    submitBtn.disabled = !inspectedPkg;

    const dropHtml = inspectedPkg
      ? `
        <div class="mkt-drop-zone ready" onclick="document.getElementById('mktPublishFileInp').click()">
          <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;">
            <div style="display:flex;align-items:center;gap:8px;">
              <span class="mkt-kind ${kindMeta(inspectedPkg.kind).cls}">${kindMeta(inspectedPkg.kind).label}</span>
              <strong style="font-size:13px;color:var(--text-1);">${escapeHtml(inspectedPkg.fileName)}</strong>
            </div>
            <span style="font-size:12px;color:var(--accent);">重新选择</span>
          </div>
          <div class="mkt-plan-sha tnum" style="word-break:break-all;">大小：${fmtSize(inspectedPkg.size)} · SHA-256：${escapeHtml(inspectedPkg.sha256)}</div>
        </div>
      `
      : `
        <div class="mkt-drop-zone" onclick="document.getElementById('mktPublishFileInp').click()">
          <div style="font-size:13.5px;font-weight:600;color:var(--text-1);">点击选择 .yotta-workflow 或 .ynp 文件</div>
          <div style="font-size:12px;color:var(--text-3);">自动识别类型、版本、依赖插件并计算 SHA-256</div>
        </div>
      `;

    let formHtml = "";
    if (inspectedPkg) {
      const plugins = getKnownOfficialPlugins();
      const detectedSet = new Set((inspectedPkg.detectedRequires || []).map(d => d.id));
      const depsHtml = (inspectedPkg.kind === "workflow" && plugins.length)
        ? `
          <div class="mkt-pub-field full">
            <label class="notify-field-label">依赖插件（已自动识别）</label>
            <div class="mkt-dep-checks">
              ${plugins.map(p => `
                <label class="mkt-dep-chip">
                  <input type="checkbox" class="mkt-pub-dep-cb" value="${escapeHtml(p.id)}" data-ver="${escapeHtml(p.version)}" ${detectedSet.has(p.id) ? "checked" : ""}>
                  <span>${escapeHtml(p.name)} v${escapeHtml(p.version)}</span>
                </label>
              `).join("")}
            </div>
          </div>
        `
        : "";

      const modeRow = (inspectedPkg.kind === "workflow")
        ? `
          <div class="mkt-pub-field">
            <label class="notify-field-label">运行模式</label>
            <select id="mktPubWfMode" class="ctrl-select">
              <option value="queue">顺序队列任务</option>
              <option value="daemon">常驻后台助手</option>
            </select>
          </div>
        `
        : `<div class="mkt-pub-field"><label class="notify-field-label">插件包 ID</label><input class="ctrl-input" value="${escapeHtml(inspectedPkg.packageId || "")}" disabled></div>`;

      const pubModeRow = marketAccount?.isMaintainer
        ? `
          <div class="mkt-pub-field full">
            <label class="notify-field-label">发布方式</label>
            <select id="mktPubModeSel" class="ctrl-select">
              <option value="direct">直接发布到官方仓库（维护者快捷模式）</option>
              <option value="pr">提交审核 PR（推荐多人审阅）</option>
            </select>
          </div>
        `
        : "";

      formHtml = `
        <div class="mkt-pub-grid">
          <div class="mkt-pub-field">
            <label class="notify-field-label">所属游戏</label>
            <select id="mktPubGameSel" class="ctrl-select" onchange="window._mktPubGameChanged(this.value)">
              <option value="wuwa|鸣潮">鸣潮</option>
              <option value="common|通用组件">通用组件</option>
              <option value="custom">自定义游戏…</option>
            </select>
          </div>
          ${modeRow}
          <div id="mktPubCustomGameWrap" class="mkt-pub-field full" style="display:none;">
            <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;">
              <input id="mktPubCustomGameKey" class="ctrl-input" placeholder="游戏英文标识（如 zzz / genshin）">
              <input id="mktPubCustomGameName" class="ctrl-input" placeholder="游戏中文名（如 绝区零）">
            </div>
          </div>
          <div class="mkt-pub-field">
            <label class="notify-field-label">扩展 ID（英文小写/连字符）</label>
            <input id="mktPubId" class="ctrl-input" placeholder="如 wuwa-my-daily" value="${escapeHtml(inspectedPkg.suggestedId || "")}">
          </div>
          <div class="mkt-pub-field">
            <label class="notify-field-label">版本号</label>
            <input id="mktPubVer" class="ctrl-input" placeholder="如 1.0.0" value="${escapeHtml(inspectedPkg.version || "1.0.0")}">
          </div>
          <div class="mkt-pub-field full">
            <label class="notify-field-label">扩展名称</label>
            <input id="mktPubName" class="ctrl-input" placeholder="如 每日一条龙" value="${escapeHtml(inspectedPkg.name || "")}">
          </div>
          <div class="mkt-pub-field full">
            <label class="notify-field-label">简介</label>
            <input id="mktPubSummary" class="ctrl-input" placeholder="一句话说明这个扩展的功能" value="${escapeHtml(inspectedPkg.summary || "")}">
          </div>
          <div class="mkt-pub-field full">
            <label class="notify-field-label">更新说明（可选）</label>
            <textarea id="mktPubChangelog" class="ctrl-input notify-textarea" rows="2" placeholder="本次版本的改动或使用说明"></textarea>
          </div>
          ${depsHtml}
          ${pubModeRow}
        </div>
      `;
    }

    body.innerHTML = `
      <input id="mktPublishFileInp" type="file" accept=".yotta-workflow,.ynp" style="display:none" onchange="window._mktOnPublishFilePicked(event)">
      ${dropHtml}
      ${formHtml}
    `;
    if (hint) {
      hint.textContent = marketAccount?.isMaintainer
        ? `当前账号：@${marketAccount.login}（官方维护者）`
        : `当前账号：@${marketAccount?.login || ""} · 提交后将自动创建审核 PR`;
    }
  }

  window._mktPubGameChanged = function (val) {
    const wrap = document.getElementById("mktPubCustomGameWrap");
    if (wrap) wrap.style.display = val === "custom" ? "flex" : "none";
  };

  window._mktOnPublishFilePicked = async function (ev) {
    const file = ev.target?.files?.[0];
    if (!file) return;
    showToast("正在解析扩展包…");
    try {
      const fd = new FormData();
      fd.append("file", file);
      const res = await fetch("/api/console/market/publish/inspect", { method: "POST", body: fd });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || ("HTTP " + res.status));
      inspectedPkg = data;
      renderPublishModal();
    } catch (e) {
      showToast("解析失败：" + e.message, "error");
    } finally {
      if (ev.target) ev.target.value = "";
    }
  };

  window.submitMarketPublish = async function () {
    if (!inspectedPkg) return;
    const gameSel = document.getElementById("mktPubGameSel")?.value || "wuwa|鸣潮";
    let gameKey = "wuwa";
    let gameName = "鸣潮";
    if (gameSel === "custom") {
      gameKey = (document.getElementById("mktPubCustomGameKey")?.value || "").trim();
      gameName = (document.getElementById("mktPubCustomGameName")?.value || "").trim();
    } else {
      const parts = gameSel.split("|");
      gameKey = parts[0] || "wuwa";
      gameName = parts[1] || "鸣潮";
    }
    const requires = [];
    document.querySelectorAll(".mkt-pub-dep-cb:checked").forEach(cb => {
      requires.push({ id: cb.value, version: cb.dataset.ver || "" });
    });
    const publishMode = document.getElementById("mktPubModeSel")?.value || "pr";
    const wfMode = document.getElementById("mktPubWfMode")?.value || "";
    const req = {
      uploadId: inspectedPkg.uploadId,
      id: (document.getElementById("mktPubId")?.value || "").trim(),
      gameKey,
      gameName,
      name: (document.getElementById("mktPubName")?.value || "").trim(),
      summary: (document.getElementById("mktPubSummary")?.value || "").trim(),
      version: (document.getElementById("mktPubVer")?.value || "").trim(),
      changelog: (document.getElementById("mktPubChangelog")?.value || "").trim(),
      mode: wfMode,
      requires,
      publishMode,
    };

    const btn = document.getElementById("btnMktPublishSubmit");
    if (btn) btn.disabled = true;
    try {
      const job = await api("/api/console/market/publish", "POST", req);
      publishJob = job;
      renderPublishModal();
      const poll = async () => {
        if (!publishJob || publishJob.state === "done" || publishJob.state === "error") return;
        try {
          const fresh = await api("/api/console/market/publish/jobs/" + encodeURIComponent(publishJob.id));
          publishJob = fresh;
          renderPublishModal();
          if (fresh.state === "done") {
            showToast("发布提交成功");
            return;
          }
          if (fresh.state === "error") {
            showToast(fresh.message || "发布失败", "error");
            return;
          }
        } catch {}
        publishPollTimer = setTimeout(poll, 600);
      };
      publishPollTimer = setTimeout(poll, 600);
    } catch (e) {
      showToast(e.message, "error");
      if (btn) btn.disabled = false;
    }
  };

  /* ==================== Page Lifecycle ==================== */
  window.refreshMarketCatalog = function () { void loadMarketCatalog(true, false); };

  window.openMarketPage = async function () {
    if (marketOpen) {
      window.closeMarketPage();
      return;
    }
    if (typeof closeNotifyPage === "function") closeNotifyPage();
    marketOpen = true;
    const ws = document.querySelector(".workspace-grid");
    const page = document.getElementById("marketPage");
    if (ws) ws.classList.add("hidden");
    if (page) page.classList.remove("hidden");
    updateRailBadge();
    void loadMarketAccount();
    if (marketData) renderMarketPage();
    await loadMarketCatalog(false, !!marketData);
  };

  window.closeMarketPage = function () {
    if (!marketOpen) return;
    marketOpen = false;
    const ws = document.querySelector(".workspace-grid");
    const page = document.getElementById("marketPage");
    if (page) page.classList.add("hidden");
    if (ws) ws.classList.remove("hidden");
    updateRailBadge();
    if (typeof updateSegSlider === "function") updateSegSlider();
  };

  window.initMarketCenter = function () {
    void loadMarketAccount();
    setTimeout(() => { void loadMarketCatalog(false, true); }, 2500);
  };
})();
