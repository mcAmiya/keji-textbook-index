(() => {
  "use strict";

  // v2 起只认新的外观偏好键。旧版本留下的键不应覆盖系统外观，
  // 首次升级后清理一次旧键并跟随系统。
  const THEME_KEY = "keji.theme.v2";
  const LEGACY_THEME_KEY = "keji-theme";
  const THEME_CHOICES = ["system", "light", "dark"];
  const THEME_BG = { light: "#f4f3ee", dark: "#0e1513" };
  const $ = (selector) => document.querySelector(selector);
  const byId = (value) => document.getElementById(value);
  const esc = (value) => String(value == null ? "" : value).replace(/[&<>"']/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[char]));
  const collator = new Intl.Collator("zh-CN", { numeric: true, sensitivity: "base" });

  /* ---------- theme ----------
   * 本脚本在 <head> 中同步加载并立即执行主题预应用，早于样式表与首次绘制，
   * 因此深色偏好下不会先闪一帧白底。DOM 与目录数据的初始化统一放在 initApp()。 */

  const themeQuery = typeof window.matchMedia === "function" ? window.matchMedia("(prefers-color-scheme: dark)") : null;

  function readThemePreference() {
    try {
      window.localStorage.removeItem(LEGACY_THEME_KEY);
      const stored = window.localStorage.getItem(THEME_KEY);
      if (THEME_CHOICES.includes(stored)) return stored;
    } catch (_) {
      /* 存储被禁用时退回跟随系统 */
    }
    return "system";
  }

  let themePreference = readThemePreference();

  function resolvedTheme() {
    if (themePreference === "dark") return "dark";
    if (themePreference === "light") return "light";
    return themeQuery && themeQuery.matches ? "dark" : "light";
  }

  function applyTheme() {
    const theme = resolvedTheme();
    const root = document.documentElement;
    root.dataset.theme = theme;
    root.dataset.themePreference = themePreference;
    root.style.colorScheme = theme;
    root.style.backgroundColor = THEME_BG[theme];
    const group = byId("theme-switch");
    if (!group) return;
    const label = themePreference === "system" ? `跟随系统（当前${theme === "dark" ? "深色" : "浅色"}）` : theme === "dark" ? "深色" : "浅色";
    group.setAttribute("aria-label", `外观主题：${label}`);
    for (const button of group.querySelectorAll("[data-theme-choice]")) {
      button.setAttribute("aria-pressed", button.dataset.themeChoice === themePreference ? "true" : "false");
    }
  }

  function setThemePreference(value) {
    if (!THEME_CHOICES.includes(value)) return;
    themePreference = value;
    try {
      window.localStorage.setItem(THEME_KEY, value);
    } catch (_) {
      /* 存储不可用时本次会话内仍然生效 */
    }
    applyTheme();
  }

  function bindThemeMedia() {
    if (!themeQuery) return;
    const onChange = () => { if (themePreference === "system") applyTheme(); };
    if (typeof themeQuery.addEventListener === "function") themeQuery.addEventListener("change", onChange);
    else if (typeof themeQuery.addListener === "function") themeQuery.addListener(onChange);
  }

  applyTheme();
  // 页面从往返缓存恢复或重新变为可见时再次对齐系统外观，避免只初始化一次。
  window.addEventListener("pageshow", applyTheme);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && themePreference === "system") applyTheme();
  });

  let catalog = { books: [], stats: {}, taxonomy: {} };
  let changeData = { events: [] };
  let books = [];
  let events = [];
  let taxonomy = {};
  const MAX_BATCH = 12;
  const bookIndex = new Map();

  const state = {
    stage: null,
    subject: "all",
    edition: "all",
    query: "",
    includeWithdrawn: false,
    sort: "official",
  };
  const CHANGE_PAGE_SIZE = 60;
  const changeState = { type: "all", query: "", visible: CHANGE_PAGE_SIZE };
  const selection = new Set();
  let batchFeedback = "";
  let batchOpening = false;
  let toastTimer = 0;
  const PDF_PROBE_TIMEOUT_MS = 3000;
  let sessionPanelOpen = false;

  function safeUrl(value) {
    try {
      const url = new URL(value);
      return url.protocol === "http:" || url.protocol === "https:" ? url.href : "";
    } catch (_) {
      return "";
    }
  }

  function parseDate(value) {
    if (!value) return null;
    const normalized = String(value).trim().replace(/([+-]\d{2})(\d{2})$/, "$1:$2");
    const date = new Date(normalized);
    return Number.isNaN(date.getTime()) ? null : date;
  }

  function formatDateTime(value) {
    const date = parseDate(value);
    if (!date) return String(value || "未标注");
    const parts = new Intl.DateTimeFormat("zh-CN", {
      timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit",
      hour: "2-digit", minute: "2-digit", hour12: false,
    }).formatToParts(date).reduce((acc, part) => { acc[part.type] = part.value; return acc; }, {});
    return `${parts.year}.${parts.month}.${parts.day} ${parts.hour}:${parts.minute}`;
  }

  function formatDate(value) {
    const date = parseDate(value);
    if (!date) return String(value || "未标注");
    const parts = new Intl.DateTimeFormat("zh-CN", {
      timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit",
    }).formatToParts(date).reduce((acc, part) => { acc[part.type] = part.value; return acc; }, {});
    return `${parts.year}.${parts.month}.${parts.day}`;
  }

  function formatBytes(bytes) {
    const n = Number(bytes) || 0;
    if (n <= 0) return "—";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let value = n;
    let index = 0;
    while (value >= 1024 && index < units.length - 1) { value /= 1024; index += 1; }
    return `${value >= 100 ? value.toFixed(0) : value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[index]}`;
  }

  function shortHash(hash) {
    const clean = String(hash || "");
    if (!clean) return "—";
    return clean.length > 20 ? `${clean.slice(0, 8)}…${clean.slice(-8)}` : clean;
  }

  function availableStages() {
    const present = new Set(books.map((book) => book.metadata.stage).filter(Boolean));
    const ordered = (taxonomy.stages || []).filter((stage) => present.has(stage));
    const extras = [...present].filter((stage) => !ordered.includes(stage)).sort(collator.compare);
    return [...ordered, ...extras];
  }

  function activeCountsForStage(stage) {
    let active = 0;
    let total = 0;
    for (const book of books) {
      if (stage && book.metadata.stage !== stage) continue;
      total += 1;
      if (book.active) active += 1;
    }
    return { active, total };
  }

  function valuesInStage(stage, field) {
    const values = new Set();
    for (const book of books) {
      const meta = book.metadata;
      if (stage && meta.stage !== stage) continue;
      if (!state.includeWithdrawn && !book.active) continue;
      if (meta[field]) values.add(meta[field]);
    }
    return values;
  }

  function officialOrder(stage, field) {
    const key = field === "subject" ? "stage_subjects" : "stage_editions";
    const orderByStage = taxonomy[key] || {};
    if (stage) return orderByStage[stage] || [];
    const order = [];
    const seen = new Set();
    for (const item of availableStages()) {
      for (const value of (orderByStage[item] || [])) {
        if (seen.has(value)) continue;
        seen.add(value);
        order.push(value);
      }
    }
    return order;
  }

  function orderedValues(stage, field) {
    const present = valuesInStage(stage, field);
    const order = officialOrder(stage, field);
    const ordered = order.filter((value) => present.has(value));
    const extras = [...present].filter((value) => !ordered.includes(value)).sort(collator.compare);
    return [...ordered, ...extras];
  }

  function countFor(stage, field, value) {
    return books.filter((book) => {
      const meta = book.metadata;
      if ((stage && meta.stage !== stage) || meta[field] !== value) return false;
      return state.includeWithdrawn || book.active;
    }).length;
  }

  function initStage() {
    const stages = availableStages();
    if (!stages.length) {
      state.stage = "";
      return;
    }
    if (state.stage === null || (state.stage !== "" && !stages.includes(state.stage))) {
      state.stage = stages.includes("高中") ? "高中" : stages[0];
      state.subject = "all";
      state.edition = "all";
      const firstSubject = orderedValues(state.stage, "subject").find((subject) => subject !== "未标注");
      if (firstSubject) {
        state.subject = firstSubject;
        const firstEdition = orderedValues(state.stage, "edition").find((edition) => edition !== "未标注");
        state.edition = firstEdition || "all";
      }
    }
  }

  function selectedLabel() {
    const labels = [state.stage || "全部学段", state.subject === "all" ? "全部学科" : state.subject];
    if (state.subject !== "all") labels.push(state.edition === "all" ? "全部版本" : state.edition);
    return labels.join(" · ");
  }

  function renderStages() {
    const root = byId("stage-list");
    const tabs = ["", ...availableStages()];
    root.innerHTML = tabs.map((stage) => {
      const counts = activeCountsForStage(stage);
      return `<button class="stage-button" type="button" role="tab" data-stage="${esc(stage)}" aria-selected="${stage === state.stage}"><span>${stage ? esc(stage) : "全部学段"}</span><small>${counts.active.toLocaleString("zh-CN")}</small></button>`;
    }).join("");
    const selected = root.querySelector('[aria-selected="true"]');
    if (selected) root.scrollLeft = Math.max(0, selected.offsetLeft - (root.clientWidth - selected.offsetWidth) / 2);
  }

  function renderFacets() {
    const subjectRoot = byId("subject-chips");
    const editionRoot = byId("edition-chips");
    const stage = state.stage || "";
    const subjectTotal = books.filter((book) => (!stage || book.metadata.stage === stage) && (state.includeWithdrawn || book.active)).length;
    const subjects = orderedValues(stage, "subject");
    let editionTotal = 0;
    for (const book of books) {
      if (stage && book.metadata.stage !== stage) continue;
      if (state.subject !== "all" && book.metadata.subject !== state.subject) continue;
      if (state.includeWithdrawn || book.active) editionTotal += 1;
    }
    const subjectOptions = [`<button class="chip" type="button" data-subject="all" aria-pressed="${state.subject === "all"}">全部学科<small>${subjectTotal.toLocaleString("zh-CN")}</small></button>`];
    for (const subject of subjects) {
      subjectOptions.push(`<button class="chip" type="button" data-subject="${esc(subject)}" aria-pressed="${state.subject === subject}">${esc(subject)}<small>${countFor(stage, "subject", subject).toLocaleString("zh-CN")}</small></button>`);
    }
    subjectRoot.innerHTML = subjectOptions.join("");

    let editions = orderedValues(stage, "edition");
    if (state.subject !== "all") {
      const present = new Set(books.filter((book) => {
        if ((stage && book.metadata.stage !== stage) || book.metadata.subject !== state.subject) return false;
        return state.includeWithdrawn || book.active;
      }).map((book) => book.metadata.edition));
      const official = officialOrder(stage, "edition");
      editions = [...official.filter((edition) => present.has(edition)), ...[...present].filter((edition) => !official.includes(edition)).sort(collator.compare)];
    }
    const editionOptions = [`<button class="chip" type="button" data-edition="all" aria-pressed="${state.edition === "all"}">全部版本<small>${editionTotal.toLocaleString("zh-CN")}</small></button>`];
    for (const edition of editions) {
      const count = books.filter((book) => {
        if ((stage && book.metadata.stage !== stage) || book.metadata.edition !== edition) return false;
        if (state.subject !== "all" && book.metadata.subject !== state.subject) return false;
        return state.includeWithdrawn || book.active;
      }).length;
      editionOptions.push(`<button class="chip" type="button" data-edition="${esc(edition)}" aria-pressed="${state.edition === edition}">${esc(edition)}<small>${count.toLocaleString("zh-CN")}</small></button>`);
    }
    editionRoot.innerHTML = editionOptions.join("");
    byId("subject-count").textContent = `${subjects.length} 项`;
    byId("edition-count").textContent = `${editions.length} 项`;
  }

  function haystack(book) {
    const meta = book.metadata;
    return [meta.title, meta.publisher, meta.isbn, meta.stage, meta.grade, meta.subject, meta.edition, meta.volume, meta.original_pdf_name, book.id, ...(meta.tags || []).map((tag) => tag.name)].join(" ").toLowerCase();
  }

  let searchBlob = new Map();

  function officialStageIndex() {
    const order = availableStages();
    return new Map(order.map((stage, index) => [stage, index]));
  }

  function compareOfficial(a, b) {
    const stageOrder = officialStageIndex();
    const sa = stageOrder.get(a.metadata.stage) ?? 999;
    const sb = stageOrder.get(b.metadata.stage) ?? 999;
    if (sa !== sb) return sa - sb;
    const orderFor = (stage, key, field) => {
      const list = (taxonomy[key] && taxonomy[key][stage]) || [];
      const index = list.indexOf(field);
      return index === -1 ? 9999 : index;
    };
    const ma = a.metadata;
    const mb = b.metadata;
    const subjectA = orderFor(ma.stage, "stage_subjects", ma.subject);
    const subjectB = orderFor(mb.stage, "stage_subjects", mb.subject);
    if (subjectA !== subjectB) return subjectA - subjectB;
    const editionA = orderFor(ma.stage, "stage_editions", ma.edition);
    const editionB = orderFor(mb.stage, "stage_editions", mb.edition);
    if (editionA !== editionB) return editionA - editionB;
    return collator.compare(ma.title, mb.title);
  }

  function filteredBooks() {
    const query = state.query.trim().toLowerCase();
    const terms = query.split(/\s+/).filter(Boolean);
    let result = books.filter((book) => {
      if (!state.includeWithdrawn && !book.active) return false;
      if (terms.length) {
        const blob = searchBlob.get(book.id) || "";
        return terms.every((term) => blob.includes(term));
      }
      const meta = book.metadata;
      if (state.stage && meta.stage !== state.stage) return false;
      if (state.subject !== "all" && meta.subject !== state.subject) return false;
      if (state.edition !== "all" && meta.edition !== state.edition) return false;
      return true;
    });
    if (state.sort === "title") {
      result = [...result].sort((a, b) => collator.compare(a.metadata.title, b.metadata.title));
    } else if (state.sort === "updated") {
      result = [...result].sort((a, b) => (parseDate(b.metadata.upstream_updated_at)?.getTime() || 0) - (parseDate(a.metadata.upstream_updated_at)?.getTime() || 0) || collator.compare(a.metadata.title, b.metadata.title));
    } else if (terms.length) {
      result = [...result].sort(compareOfficial);
    } else if (state.subject !== "all" && state.edition !== "all") {
      result = [...result].sort((a, b) => collator.compare(a.metadata.title, b.metadata.title));
    } else {
      result = [...result].sort(compareOfficial);
    }
    return result;
  }

  function tagPieces(meta) {
    return [meta.grade, meta.volume].filter((value) => value && value !== "未标注");
  }

  // official_pdf_urls is the full set of equivalent official public pointers.
  // Fall back to the primary URL so older cached pages/data keep working.
  function publicPDFCandidates(meta) {
    const out = [];
    const seen = new Set();
    const raw = [];
    if (meta && meta.official_pdf_url) raw.push(meta.official_pdf_url);
    if (meta && Array.isArray(meta.official_pdf_urls)) raw.push(...meta.official_pdf_urls);
    for (const item of raw) {
      const url = safeUrl(item);
      if (!url || seen.has(url)) continue;
      seen.add(url);
      out.push(url);
    }
    return out;
  }

  function shuffled(items) {
    const copy = items.slice();
    for (let i = copy.length - 1; i > 0; i -= 1) {
      const j = Math.floor(Math.random() * (i + 1));
      [copy[i], copy[j]] = [copy[j], copy[i]];
    }
    return copy;
  }

  function publicPDFHostLabel(url) {
    try { return new URL(url).hostname.split(".")[0]; } catch (_) { return "官方线路"; }
  }

  function hideSiteToast() {
    window.clearTimeout(toastTimer);
    const toast = byId("site-toast");
    if (toast) {
      toast.hidden = true;
      toast.textContent = "";
    }
  }

  function showSiteToast(message, options = {}) {
    const host = options.host || document.body;
    let toast = byId("site-toast");
    if (!toast) {
      toast = document.createElement("div");
      toast.id = "site-toast";
      toast.setAttribute("role", "status");
      toast.setAttribute("aria-live", "polite");
    }
    if (toast.parentElement !== host) host.appendChild(toast);
    toast.className = `site-toast${options.error ? " is-error" : ""}`;
    toast.textContent = message;
    toast.hidden = false;
    window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => { toast.hidden = true; }, options.duration || 7200);
  }

  function openPDFPlaceholder() {
    let win = null;
    try {
      win = window.open("about:blank", "_blank");
    } catch (_) {
      win = null;
    }
    if (!win) return null;
    try {
      win.opener = null;
      win.document.write("<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><meta name=\"referrer\" content=\"no-referrer\"><title>正在连接官方 PDF</title></head><body style=\"margin:0;min-height:100vh;display:grid;place-items:center;background:#f4f3ee;color:#173c31;font:16px/1.7 -apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;text-align:center;padding:24px\"><div><div style=\"font:700 22px/1.5 'Songti SC','Noto Serif SC',serif;margin-bottom:8px\">正在连接官方 PDF 线路…</div><div>连接成功后会自动打开，请稍候</div></div></body></html>");
      win.document.close();
    } catch (_) {
      /* If the browser disallows writing, the tab will simply navigate later. */
    }
    return win;
  }

  // A cross-origin opaque response hides the HTTP status code, so this is a
  // reachability check, not an HTTP status check: any completed response counts
  // as reachable; DNS/connection failures, TLS failures and timeouts reject.
  function probePublicPDF(url, timeoutMs) {
    return new Promise((resolve) => {
      let settled = false;
      const controller = typeof AbortController === "function" ? new AbortController() : null;
      const finish = (ok) => {
        if (settled) return;
        settled = true;
        window.clearTimeout(timer);
        resolve(ok);
      };
      const timer = window.setTimeout(() => {
        if (controller) controller.abort();
        finish(false);
      }, timeoutMs || PDF_PROBE_TIMEOUT_MS);
      try {
        fetch(url, {
          method: "HEAD",
          mode: "no-cors",
          cache: "no-store",
          credentials: "omit",
          redirect: "follow",
          referrerPolicy: "no-referrer",
          signal: controller ? controller.signal : undefined,
        }).then(() => finish(true), () => finish(false));
      } catch (_) {
        finish(false);
      }
    });
  }

  async function loadReachablePDF(meta, win, timeoutMs) {
    const order = shuffled(publicPDFCandidates(meta));
    const tried = [];
    for (const url of order) {
      tried.push(url);
      const reachable = await probePublicPDF(url, timeoutMs);
      if (!reachable) continue;
      if (win && !win.closed) {
        try {
          win.location.replace(url);
          return { opened: true, url, tried };
        } catch (_) {
          return { opened: false, tried };
        }
      }
      return { opened: false, tried };
    }
    return { opened: false, tried };
  }

  function triedNodesText(urls) {
    return urls.map(publicPDFHostLabel).join(" → ");
  }

  function publicPDFFailureMessage(meta, tried) {
    const nodes = tried.length ? `（已尝试 ${triedNodesText(tried)} 官方线路）` : "";
    return `暂时无法连接《${meta.title || "这本教材"}》的官方 PDF${nodes}。请检查当前网络后重试，或先打开官方页面。`;
  }

  async function openPublicPDF(book) {
    const meta = book.metadata || {};
    const candidates = publicPDFCandidates(meta);
    if (!candidates.length) {
      showSiteToast("这本书暂时没有可用的公开 PDF 地址。", { error: true });
      return;
    }
    const pending = openPDFPlaceholder();
    if (!pending) {
      showSiteToast("浏览器拦截了新窗口。请允许本页弹窗后重试，或右键复制链接手动打开。", { host: document.body, error: true });
      return;
    }
    const result = await loadReachablePDF(meta, pending, PDF_PROBE_TIMEOUT_MS);
    if (result.opened) {
      hideSiteToast();
      return;
    }
    try { if (!pending.closed) pending.close(); } catch (_) { /* noop */ }
    const host = byId("book-dialog") && byId("book-dialog").open ? byId("book-dialog") : document.body;
    showSiteToast(publicPDFFailureMessage(meta, result.tried), { host, error: true, duration: 9000 });
  }

  function rowHTML(book) {
    const meta = book.metadata;
    const cover = safeUrl(meta.cover_url);
    const official = safeUrl(meta.official_page_url);
    const officialPDF = safeUrl(meta.official_pdf_url);
    const canOpenPDF = book.active && publicPDFCandidates(meta).length > 0;
    const versionCount = (book.versions || []).length;
    const pieces = tagPieces(meta);
    return `<article class="book-row${selection.has(book.id) ? " selected" : ""}" data-id="${esc(book.id)}">
      <div class="book-select">${canOpenPDF ? `<label class="select-box" title="选择后可一次打开多个公开 PDF"><input type="checkbox" data-select-book="${esc(book.id)}" aria-label="选择《${esc(meta.title)}》的公开 PDF"${selection.has(book.id) ? " checked" : ""}><span aria-hidden="true"></span></label>` : ""}</div>
      <div class="book-cover${cover ? "" : " no-cover"}">
        ${cover ? `<img src="${esc(cover)}" alt="${esc(meta.title)} 封面" loading="lazy" referrerpolicy="no-referrer">` : ""}
        <span class="cover-fallback"><span>${esc(meta.subject === "未标注" ? "电子教材" : meta.subject)}</span><small>电子教材</small></span>
      </div>
      <div class="book-info">
        <button class="book-title" type="button" data-open-book="${esc(book.id)}">${esc(meta.title)}</button>
        <div class="book-tags">
          ${pieces.length ? `<span>${esc(pieces.join(" · "))}</span>` : ""}
          ${meta.special_education && meta.special_education !== "未标注" ? `<span>${esc(meta.special_education)}</span>` : ""}
          ${!book.active ? `<span class="pending">已下架</span>` : ""}
        </div>
        <div class="book-meta">
          ${meta.publisher && meta.publisher !== "未标注" ? `<span>${esc(meta.publisher)}</span>` : ""}
          ${meta.isbn ? `<span>ISBN ${esc(meta.isbn)}</span>` : ""}
          <span class="version-pill">${versionCount > 1 ? `${versionCount} 个官方版本快照` : "1 个官方版本快照"}</span>
        </div>
      </div>
      <div class="book-row-actions">
        <span class="status ${book.active ? "status-active" : "status-withdrawn"}">${book.active ? "在架" : "已下架"}</span>
    ${official ? `<a class="row-link" href="${esc(official)}" target="_blank" rel="noopener noreferrer">官方页面 ↗</a>` : ""}
    ${canOpenPDF ? `<a class="row-link row-pdf" href="${esc(officialPDF)}" target="_blank" rel="noopener noreferrer" data-open-public-pdf="${esc(book.id)}">打开公开 PDF ↗</a>` : ""}
        <button class="row-detail" type="button" data-open-book="${esc(book.id)}">查看详情 →</button>
      </div>
    </article>`;
  }

  function renderBooks() {
    initStage();
    const list = byId("book-list");
    const resultTitle = byId("result-title");
    const resultSummary = byId("result-summary");
    const searchNote = byId("search-note");
    if (!books.length) {
      resultTitle.textContent = "暂时没有教材数据";
      resultSummary.textContent = "先运行一次 sync 生成公开元数据索引。";
      list.innerHTML = `<div class="empty-state"><strong>目录还是空的</strong><p>同步一次官方元数据后，这里就会出现教材。</p></div>`;
      searchNote.hidden = true;
      return;
    }
    const result = filteredBooks();
    const query = state.query.trim();
    resultTitle.textContent = query ? `全库搜索：“${query}”` : selectedLabel();
    const scope = query ? "教材，搜索范围覆盖全部学段" : state.includeWithdrawn ? "（含已下架）教材" : "教材";
    resultSummary.textContent = result.length
      ? `共 ${result.length.toLocaleString("zh-CN")} 本${scope}，已全部显示`
      : "当前筛选下没有匹配的教材";
    list.innerHTML = result.length
      ? result.map(rowHTML).join("")
      : `<div class="empty-state"><strong>没有找到这本书</strong><p>试试减少关键词，或点击“重置筛选”从某个学段重新开始。</p></div>`;
    searchNote.hidden = !query;
    searchNote.textContent = query ? "正在全库搜索；清除搜索后会回到刚才的学段、学科与版本。" : "";
  }

  function versionOrder(book) {
    const meta = book.metadata;
    return (book.versions || []).map((version, stateIndex) => ({ ...version, _versionIndex: stateIndex + 1 })).sort((a, b) => {
      const currentA = a.source_url === meta.official_pdf_url && a.md5 === (meta.upstream_md5 || "") ? 1 : 0;
      const currentB = b.source_url === meta.official_pdf_url && b.md5 === (meta.upstream_md5 || "") ? 1 : 0;
      if (currentA !== currentB) return currentB - currentA;
      return (parseDate(b.upstream_updated_at)?.getTime() || 0) - (parseDate(a.upstream_updated_at)?.getTime() || 0) || (parseDate(b.first_seen_at)?.getTime() || 0) - (parseDate(a.first_seen_at)?.getTime() || 0);
    });
  }

  function detailHTML(book) {
    const meta = book.metadata;
    const cover = safeUrl(meta.cover_url);
    const officialPage = safeUrl(meta.official_page_url);
    const officialPDF = safeUrl(meta.official_pdf_url);
    const canOpenPDF = book.active && publicPDFCandidates(meta).length > 0;
    const versions = versionOrder(book);
    const field = (label, value, wide = false) => `<div class="detail-field${wide ? " wide" : ""}"><dt>${esc(label)}</dt><dd>${esc(value || "未标注")}</dd></div>`;
    const rows = [
      field("学段", meta.stage), field("年级", meta.grade),
      field("学科", meta.subject), field("版本", meta.edition),
      field("册次", meta.volume), field("出版社", meta.publisher),
      field("ISBN", meta.isbn), field("特殊教育类型", meta.special_education),
      field("官方更新时间", formatDateTime(meta.upstream_updated_at)), field("官方标注大小", formatBytes(meta.upstream_size)),
      field("官方 MD5（元数据）", meta.upstream_md5 || "官方未提供"), field("首次收录", formatDateTime(book.first_seen_at)),
      field("最近变化", formatDateTime(book.last_changed_at)), field("官方资源类型", meta.resource_type),
      field("资源 ID", book.id, true), field("官方原始文件名", meta.original_pdf_name, true),
    ].join("");
    const versionRows = versions.map((version) => {
      const isCurrent = version.source_url === meta.official_pdf_url && (version.md5 || "") === (meta.upstream_md5 || "");
      const url = safeUrl(version.source_url);
      const name = (() => {
        try { return decodeURIComponent(new URL(version.source_url).pathname.split("/").pop() || ""); } catch (_) { return version.source_url; }
      })();
      return `<div class="version-item${isCurrent ? " current" : ""}">
        <div>
          <p class="version-name">${isCurrent ? "<mark>当前版本</mark> " : version.origin === "backfill" ? "<mark>历史补录</mark> " : ""}${esc(name)}</p>
          <p class="version-id">${esc(version.file_size ? formatBytes(version.file_size) : "大小未知")} · MD5 ${esc(version.md5 || "未提供")}</p>
          <p class="version-id">${version.origin === "backfill" ? "对象时间" : "官方更新"} ${esc(formatDateTime(version.upstream_updated_at))} · ${version.origin === "backfill" ? "补录于" : "首次记录"} ${esc(formatDateTime(version.first_seen_at))}</p>
        </div>
        <div class="version-actions">
          <span>${isCurrent ? "当前快照" : `历史快照 · 第 ${version._versionIndex} 个版本`}</span>
          ${isCurrent && canOpenPDF && url ? `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer" data-open-public-pdf="${esc(book.id)}">打开公开 PDF ↗</a>` : `<span class="version-private">${book.active ? "仅保存元数据" : "当前未公开"}</span>`}
        </div>
      </div>`;
    }).join("");
    return `<div class="detail-top">
        <div class="detail-cover${cover ? "" : " no-cover"}">${cover ? `<img src="${esc(cover)}" alt="${esc(meta.title)} 封面" referrerpolicy="no-referrer">` : ""}<span class="cover-fallback"><span>${esc(meta.subject)}</span><small>电子教材</small></span></div>
        <div>
          <span class="detail-badge${book.active ? " active" : ""}">${book.active ? "在架 · 元数据已索引" : "已下架 · 保留最后元数据"}</span>
          <h2 id="dialog-title">${esc(meta.title)}</h2>
          <p class="detail-path">${esc([meta.stage, meta.grade, meta.subject, meta.edition, meta.volume].filter(Boolean).join(" · "))}</p>
        </div>
      </div>
      <dl class="detail-grid">${rows}</dl>
      <div class="detail-actions">
        ${officialPage ? `<a class="button button-primary" href="${esc(officialPage)}" target="_blank" rel="noopener noreferrer">打开官方页面 ↗</a>` : ""}
        ${canOpenPDF && officialPDF ? `<a class="button button-outline" href="${esc(officialPDF)}" target="_blank" rel="noopener noreferrer" data-open-public-pdf="${esc(book.id)}">打开公开 PDF ↗</a>` : ""}
        <button class="button button-outline" type="button" data-copy-id="${esc(book.id)}">复制资源 ID</button>
      </div>
      <h3 class="detail-section-title">官方版本快照 <small>${versions.length} 个 · 按当前版本优先排列</small></h3>
      <div class="version-list">${versionRows || `<p class="version-note">暂无版本记录。</p>`}</div>
      <p class="version-note">这里只记录官方地址、大小、MD5 与时间，不保存 PDF。当前公开地址可以直接打开。历史版本通常需要官方登录态，部分只对本人账号可读，网页无法也不应代持你的登录态，因此本站不提供历史文件下载；请用 <a href="https://github.com/mcAmiya/kecang-textbook-vault" target="_blank" rel="noopener">课藏</a> 在本机用官方 App 扫码后向官方取回。课藏只读取本站的签名元数据，不会把 PDF 或凭据上传到仓库。</p>`;
  }

  function batchMeta(meta) {
    return [meta.stage, meta.grade, meta.subject, meta.edition, meta.volume].filter((value) => value && value !== "未标注").join(" · ");
  }

  function syncRowSelection(id, selected) {
    for (const checkbox of byId("book-list").querySelectorAll("input[data-select-book]")) {
      if (checkbox.dataset.selectBook !== id) continue;
      checkbox.checked = selected;
      const row = checkbox.closest(".book-row");
      if (row) row.classList.toggle("selected", selected);
      break;
    }
  }

  function selectedBooks() {
    return [...selection].map((id) => bookIndex.get(id)).filter(Boolean);
  }

  function selectionItemHTML(book) {
    const meta = book.metadata || {};
    const safeTitle = esc(`《${meta.title || "未命名教材"}》`);
    const metaLine = batchMeta(meta);
    const fallback = [meta.publisher, meta.isbn ? `ISBN ${meta.isbn}` : ""].filter((value) => value && value !== "未标注").join(" · ");
    return `<li class="selection-item" data-selected-book="${esc(book.id)}">
      <span class="selection-item-main">
        <span class="selection-item-title" title="${safeTitle}">${safeTitle}</span>
        <span class="selection-item-meta">
          <span class="selection-item-version">${esc(metaLine || fallback || "版本信息未标注")}</span>
          <span class="selection-badge">当前公开 PDF</span>
        </span>
      </span>
      <button class="selection-remove" type="button" data-remove-selected="${esc(book.id)}" aria-label="移除${safeTitle}">移除</button>
    </li>`;
  }

  function renderSelectionPanel() {
    const list = byId("selection-list");
    if (!list) return;
    const chosen = selectedBooks();
    const count = chosen.length;
    byId("selection-panel-count").textContent = `共 ${count} 项`;
    list.innerHTML = chosen.map(selectionItemHTML).join("");
  }

  function setSelectionPanelOpen(open) {
    const panel = byId("selection-panel");
    const toggle = byId("batch-review");
    if (!panel || !toggle) return;
    const next = Boolean(open) && selection.size > 0;
    sessionPanelOpen = next;
    panel.hidden = !next;
    toggle.setAttribute("aria-expanded", next ? "true" : "false");
    toggle.classList.toggle("is-open", next);
    const label = toggle.querySelector(".batch-review-label");
    if (label) label.textContent = next ? "收起已选" : "查看已选";
  }

  function removeSelected(id, index) {
    if (!selection.delete(id)) return;
    batchFeedback = "";
    syncRowSelection(id, false);
    renderSelectionPanel();
    updateBatchBar();
    const list = byId("selection-list");
    if (selection.size > 0 && list) {
      const buttons = list.querySelectorAll("[data-remove-selected]");
      const target = buttons[Math.min(Math.max(index, 0), buttons.length - 1)];
      if (target) {
        target.focus();
        return;
      }
    }
    const bar = byId("batch-bar");
    const fallback = bar && !bar.hidden ? byId("batch-review") : byId("search-input");
    if (fallback) fallback.focus();
  }

  function updateBatchBar() {
    const bar = byId("batch-bar");
    if (!bar) return;
    const count = selection.size;
    bar.hidden = count === 0;
    if (count === 0 && sessionPanelOpen) setSelectionPanelOpen(false);
    document.body.classList.toggle("has-batch", count > 0);
    byId("batch-count").textContent = `已选 ${count} 本`;
    byId("batch-open").disabled = count === 0 || batchOpening;
    byId("batch-open").textContent = batchOpening ? "正在检查官方线路…" : `打开所选 PDF（${count}）`;
    byId("batch-note").textContent = batchFeedback || `将在新窗口打开当前公开的官方 PDF，一次最多 ${MAX_BATCH} 本。`;
    byId("batch-review-count").textContent = String(count);
    byId("selection-panel-count").textContent = `共 ${count} 项`;
    renderSelectionPanel();
  }

  async function openSelectedPDFs() {
    if (batchOpening) return;
    const chosen = books.filter((book) => selection.has(book.id) && book.active && publicPDFCandidates(book.metadata).length > 0);
    if (!chosen.length) {
      batchFeedback = "当前选择没有可打开的公开 PDF。";
      updateBatchBar();
      return;
    }
    // Create every tab synchronously inside the click so the browser's popup
    // permission applies. Each tab then probes/replaces its own location.
    const tasks = chosen.map((book) => ({ book, win: openPDFPlaceholder() }));
    const blockedTasks = tasks.filter((task) => !task.win);
    const liveTasks = tasks.filter((task) => task.win);
    batchOpening = true;
    batchFeedback = "";
    try {
      updateBatchBar();
      const results = await Promise.all(liveTasks.map(async (task) => ({ task, result: await loadReachablePDF(task.book.metadata, task.win, PDF_PROBE_TIMEOUT_MS) })));
      const succeeded = results.filter((item) => item.result.opened);
      const failed = results.filter((item) => !item.result.opened);
      for (const item of failed) {
        try { if (item.task.win && !item.task.win.closed) item.task.win.close(); } catch (_) { /* noop */ }
      }
      const parts = [];
      if (succeeded.length) parts.push(`已打开 ${succeeded.length} 个公开 PDF`);
      if (failed.length) {
        const titles = failed.slice(0, 2).map((item) => `《${item.task.book.metadata.title || "未命名教材"}》`).join("、");
        const more = failed.length > 2 ? `等 ${failed.length} 本` : "";
        parts.push(`${titles}${more} 已尝试所有官方线路仍无法连接`);
      }
      if (blockedTasks.length) parts.push(`浏览器拦截了 ${blockedTasks.length} 个新窗口`);
      batchFeedback = parts.join("；") + "。";
      if (failed.length || blockedTasks.length) {
        showSiteToast(`${batchFeedback}${blockedTasks.length ? "请允许本页弹窗后重试。" : "请检查当前网络后重试，或稍后逐个重试。"}`, { error: true, duration: 9000 });
      }
    } finally {
      batchOpening = false;
      updateBatchBar();
    }
  }

  function openBook(id) {
    const book = bookIndex.get(id);
    if (!book) return;
    hideSiteToast();
    byId("dialog-content").innerHTML = detailHTML(book);
    const dialog = byId("book-dialog");
    if (typeof dialog.showModal === "function") dialog.showModal(); else dialog.setAttribute("open", "");
  }

  function renderStats() {
    const stats = catalog.stats || {};
    byId("stat-active").textContent = Number(stats.active_books || 0).toLocaleString("zh-CN");
    byId("stat-versions").textContent = Number(stats.version_snapshots || 0).toLocaleString("zh-CN");
    byId("stat-withdrawn").textContent = Number(stats.withdrawn_books || 0).toLocaleString("zh-CN");
    byId("stat-size").textContent = formatBytes(stats.official_bytes);
    const generated = catalog.generated_at || catalog.catalog?.updated_at;
    byId("last-sync").textContent = formatDateTime(generated);
    byId("last-sync").dateTime = generated || "";
    byId("footer-sync").textContent = `最近元数据同步 ${formatDateTime(generated)}`;
  }

  const changeTypes = {
    book_added: "首次收录", version_added: "新官方版本", version_backfilled: "历史补录", metadata_changed: "元数据变化", withdrawn: "下架", restored: "恢复",
  };
  const changeSummary = {
    book_added: "首次进入官方电子教材目录", version_added: "发现新的官方文件版本", version_backfilled: "通过官方历史地址补录旧版本快照", metadata_changed: "官方元数据发生变化", withdrawn: "从官方目录中消失", restored: "重新出现在官方目录",
  };

  function filteredEvents() {
    const query = changeState.query.trim().toLowerCase();
    return events
      .filter((event) => changeState.type === "all" || event.type === changeState.type)
      .filter((event) => !query || [event.title, event.book_id, event.summary, event.type].join(" ").toLowerCase().includes(query))
      .slice()
      .sort((a, b) => (parseDate(b.time)?.getTime() || 0) - (parseDate(a.time)?.getTime() || 0));
  }

  function changeItemHTML(event) {
    const type = esc(event.type);
    const diffs = (event.changes || []).slice(0, 3).map((diff) => `<li><b>${esc(diff.field)}</b>：${esc(diff.old || "空")} → ${esc(diff.new || "空")}</li>`).join("");
    const moreDiffs = (event.changes || []).length > 3 ? `<li>另有 ${(event.changes || []).length - 3} 项元数据字段发生变化</li>` : "";
    const extra = event.version_url ? `<p class="change-summary">官方版本：${esc(formatBytes(event.file_size))}${event.md5 ? ` · MD5 ${esc(shortHash(event.md5))}` : ""}</p>` : "";
    return `<div class="change-item">
      <span class="change-kind kind-${type}">${esc(changeTypes[event.type] || event.type)}</span>
      <div>
        <p class="change-title">${esc(event.title || "未知教材")}</p>
        <p class="change-summary">${esc(event.summary || changeSummary[event.type] || "")}</p>
        ${extra}${diffs ? `<ul class="change-diffs">${diffs}${moreDiffs}</ul>` : ""}
      </div>
      <time class="change-time" datetime="${esc(event.time)}">${esc(formatDateTime(event.time))}</time>
    </div>`;
  }

  function renderChanges(options = {}) {
    const append = Boolean(options.append);
    const list = byId("change-list");
    const all = filteredEvents();
    const countLabel = byId("change-count");
    const more = byId("change-more");
    const moreButton = byId("change-load-more");
    const moreNote = byId("change-more-note");
    if (!all.length) {
      changeState.visible = 0;
      list.innerHTML = `<div class="empty-state"><strong>没有匹配的事件</strong><p>换一个事件类型，或者清除搜索关键词。</p></div>`;
      if (countLabel) countLabel.textContent = "";
      if (more) more.hidden = true;
      return;
    }
    const total = all.length;
    const start = append ? Math.min(changeState.visible, total) : 0;
    const end = Math.min(start + CHANGE_PAGE_SIZE, total);
    if (!append) list.innerHTML = "";
    if (end > start) list.insertAdjacentHTML("beforeend", all.slice(start, end).map(changeItemHTML).join(""));
    changeState.visible = end;
    const remaining = total - end;
    if (countLabel) {
      countLabel.textContent = remaining
        ? `共 ${total.toLocaleString("zh-CN")} 条记录，已显示 ${end.toLocaleString("zh-CN")} 条`
        : `共 ${total.toLocaleString("zh-CN")} 条记录，已全部显示`;
    }
    if (more) {
      more.hidden = remaining <= 0;
      if (remaining > 0) {
        if (moreButton) moreButton.textContent = `显示更多（再显示 ${Math.min(CHANGE_PAGE_SIZE, remaining)} 条）`;
        if (moreNote) moreNote.textContent = `已显示 ${end.toLocaleString("zh-CN")} / ${total.toLocaleString("zh-CN")} 条。数据已经在本机，分批渲染只是避免一次把 ${total.toLocaleString("zh-CN")} 条记录全部放进页面。`;
      }
    }
  }

  function resetFilters() {
    byId("search-input").value = "";
    state.query = "";
    state.includeWithdrawn = false;
    byId("include-withdrawn").checked = false;
    state.sort = "official";
    byId("sort-select").value = "official";
    state.stage = null;
    state.subject = "all";
    state.edition = "all";
    initStage();
    renderStages();
    renderFacets();
    renderBooks();
  }

  function bindEvents() {
    byId("stage-list").addEventListener("click", (event) => {
      const button = event.target.closest("[data-stage]");
      if (!button) return;
      state.stage = button.dataset.stage || "";
      state.subject = "all";
      state.edition = "all";
      state.query = "";
      byId("search-input").value = "";
      renderStages();
      renderFacets();
      renderBooks();
    });
    byId("subject-chips").addEventListener("click", (event) => {
      const button = event.target.closest("[data-subject]");
      if (!button) return;
      state.subject = button.dataset.subject;
      state.edition = "all";
      if (state.subject !== "all") {
        const firstEdition = orderedValues(state.stage || "", "edition").find((edition) => edition !== "未标注" && books.some((book) => (!state.stage || book.metadata.stage === state.stage) && book.metadata.subject === state.subject && book.metadata.edition === edition && (state.includeWithdrawn || book.active)));
        if (firstEdition) state.edition = firstEdition;
      }
      renderFacets();
      renderBooks();
    });
    byId("edition-chips").addEventListener("click", (event) => {
      const button = event.target.closest("[data-edition]");
      if (!button) return;
      state.edition = button.dataset.edition;
      renderFacets();
      renderBooks();
    });
    let searchTimer = 0;
    byId("search-input").addEventListener("input", (event) => {
      window.clearTimeout(searchTimer);
      const value = event.target.value;
      searchTimer = window.setTimeout(() => {
        state.query = value;
        renderBooks();
      }, 110);
    });
    byId("include-withdrawn").addEventListener("change", (event) => {
      state.includeWithdrawn = event.target.checked;
      renderFacets();
      renderBooks();
    });
    byId("sort-select").addEventListener("change", (event) => {
      state.sort = event.target.value;
      renderBooks();
    });
    byId("reset-filters").addEventListener("click", resetFilters);
    const themeSwitch = byId("theme-switch");
    if (themeSwitch) {
      themeSwitch.addEventListener("click", (event) => {
        const button = event.target.closest("[data-theme-choice]");
        if (!button) return;
        setThemePreference(button.dataset.themeChoice);
      });
    }
    byId("book-list").addEventListener("change", (event) => {
      const checkbox = event.target.closest("[data-select-book]");
      if (!checkbox) return;
      const id = checkbox.dataset.selectBook;
      if (checkbox.checked && selection.size >= MAX_BATCH) {
        checkbox.checked = false;
        batchFeedback = `一次最多打开 ${MAX_BATCH} 个公开 PDF，请先取消部分勾选。`;
        updateBatchBar();
        return;
      }
      if (checkbox.checked) selection.add(id); else selection.delete(id);
      const row = checkbox.closest(".book-row");
      if (row) row.classList.toggle("selected", checkbox.checked);
      batchFeedback = "";
      updateBatchBar();
    });
    byId("book-list").addEventListener("click", (event) => {
      const pdf = event.target.closest("[data-open-public-pdf]");
      if (pdf) {
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
        event.preventDefault();
        const book = bookIndex.get(pdf.dataset.openPublicPdf);
        if (book && book.active) void openPublicPDF(book);
        return;
      }
      const target = event.target.closest("[data-open-book]");
      if (target) openBook(target.dataset.openBook);
    });
    byId("book-list").addEventListener("error", (event) => {
      if (event.target && event.target.tagName === "IMG") {
        const cover = event.target.closest(".book-cover");
        if (cover) cover.classList.add("no-cover");
        event.target.remove();
      }
    }, true);
    byId("dialog-content").addEventListener("click", async (event) => {
      const pdf = event.target.closest("[data-open-public-pdf]");
      if (pdf) {
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
        event.preventDefault();
        const book = bookIndex.get(pdf.dataset.openPublicPdf);
        if (book && book.active) void openPublicPDF(book);
        return;
      }
      const target = event.target.closest("[data-copy-id]");
      if (!target) return;
      try {
        await navigator.clipboard.writeText(target.dataset.copyId);
        const old = target.textContent;
        target.textContent = "已复制 ✓";
        window.setTimeout(() => { target.textContent = old; }, 1500);
      } catch (_) {
        window.prompt("复制资源 ID", target.dataset.copyId);
      }
    });
    byId("dialog-content").addEventListener("error", (event) => {
      if (event.target && event.target.tagName === "IMG") {
        const cover = event.target.closest(".detail-cover");
        if (cover) cover.classList.add("no-cover");
        event.target.remove();
      }
    }, true);
    byId("dialog-close").addEventListener("click", () => byId("book-dialog").close());
    byId("book-dialog").addEventListener("click", (event) => {
      if (event.target === byId("book-dialog")) byId("book-dialog").close();
    });
    byId("change-filter").addEventListener("change", (event) => {
      changeState.type = event.target.value;
      renderChanges();
    });
    byId("change-search").addEventListener("input", (event) => {
      changeState.query = event.target.value;
      renderChanges();
    });
    byId("change-load-more").addEventListener("click", () => renderChanges({ append: true }));
    byId("batch-open").addEventListener("click", openSelectedPDFs);
    byId("batch-review").addEventListener("click", () => setSelectionPanelOpen(!sessionPanelOpen));
    byId("selection-list").addEventListener("click", (event) => {
      const button = event.target.closest("[data-remove-selected]");
      if (!button) return;
      const list = byId("selection-list");
      const item = button.closest(".selection-item");
      const items = list ? [...list.querySelectorAll(".selection-item")] : [];
      const index = item ? items.indexOf(item) : 0;
      removeSelected(button.dataset.removeSelected, index);
    });
    const clearBatch = () => {
      const ids = [...selection];
      selection.clear();
      sessionPanelOpen = false;
      batchFeedback = "";
      for (const id of ids) syncRowSelection(id, false);
      setSelectionPanelOpen(false);
      updateBatchBar();
    };
    const batchClear = byId("batch-clear");
    if (batchClear) batchClear.addEventListener("click", clearBatch);
    document.addEventListener("keydown", (event) => {
      const active = document.activeElement;
      const typing = active && (active.tagName === "INPUT" || active.tagName === "TEXTAREA" || active.tagName === "SELECT" || active.isContentEditable);
      const anyDialogOpen = Boolean(document.querySelector("dialog[open]"));
      if (event.key === "/" && !typing && !anyDialogOpen) {
        event.preventDefault();
        byId("search-input").focus();
      }
      if (event.key === "Escape" && sessionPanelOpen && !anyDialogOpen) {
        event.preventDefault();
        setSelectionPanelOpen(false);
        byId("batch-review").focus();
      }
    });
  }

  function initApp() {
    catalog = window.__BOOK_CATALOG__ || { books: [], stats: {}, taxonomy: {} };
    changeData = window.__BOOK_CHANGES__ || { events: [] };
    books = Array.isArray(catalog.books) ? catalog.books : [];
    events = Array.isArray(changeData.events) ? changeData.events : [];
    taxonomy = catalog.taxonomy || {};
    bookIndex.clear();
    for (const book of books) bookIndex.set(book.id, book);
    searchBlob = new Map(books.map((book) => [book.id, haystack(book)]));
    applyTheme();
    bindThemeMedia();
    renderStats();
    initStage();
    renderStages();
    renderFacets();
    renderBooks();
    renderChanges();
    updateBatchBar();
    bindEvents();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initApp, { once: true });
  } else {
    initApp();
  }
})();
