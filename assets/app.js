(() => {
  "use strict";

  const catalog = window.__BOOK_CATALOG__ || { books: [], stats: {}, taxonomy: {} };
  const changeData = window.__BOOK_CHANGES__ || { events: [] };
  const books = Array.isArray(catalog.books) ? catalog.books : [];
  const events = Array.isArray(changeData.events) ? changeData.events : [];
  const taxonomy = catalog.taxonomy || {};
  const MAX_BATCH = 12;
  const THEME_KEY = "keji-theme";
  const THEME_MODES = ["system", "light", "dark"];
  const bookIndex = new Map(books.map((book) => [book.id, book]));

  const state = {
    stage: null,
    subject: "all",
    edition: "all",
    query: "",
    includeWithdrawn: false,
    sort: "official",
  };
  const changeState = { type: "all", query: "" };
  const selection = new Set();
  let batchFeedback = "";
  let batchExpanded = false;

  const $ = (selector) => document.querySelector(selector);
  const byId = (value) => document.getElementById(value);
  const esc = (value) => String(value == null ? "" : value).replace(/[&<>"']/g, (char) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[char]));
  const collator = new Intl.Collator("zh-CN", { numeric: true, sensitivity: "base" });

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

  const searchBlob = new Map(books.map((book) => [book.id, haystack(book)]));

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

  function rowHTML(book) {
    const meta = book.metadata;
    const cover = safeUrl(meta.cover_url);
    const official = safeUrl(meta.official_page_url);
    const officialPDF = safeUrl(meta.official_pdf_url);
    const canOpenPDF = book.active && Boolean(officialPDF);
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
        ${official ? `<a class="row-link" href="${esc(official)}" target="_blank" rel="noopener">官方页面 ↗</a>` : ""}
        ${canOpenPDF ? `<a class="row-link row-pdf" href="${esc(officialPDF)}" target="_blank" rel="noopener">打开公开 PDF ↗</a>` : ""}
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
          ${isCurrent && url ? `<a href="${esc(url)}" target="_blank" rel="noopener">打开公开 PDF ↗</a>` : `<span class="version-private">${book.active ? "仅保存元数据" : "当前未公开"}</span>`}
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
        ${officialPage ? `<a class="button button-primary" href="${esc(officialPage)}" target="_blank" rel="noopener">打开官方页面 ↗</a>` : ""}
        ${book.active && officialPDF ? `<a class="button button-outline" href="${esc(officialPDF)}" target="_blank" rel="noopener">打开公开 PDF ↗</a>` : ""}
        <button class="button button-outline" type="button" data-copy-id="${esc(book.id)}">复制资源 ID</button>
      </div>
      <h3 class="detail-section-title">官方版本快照 <small>${versions.length} 个 · 按当前版本优先排列</small></h3>
      <div class="version-list">${versionRows || `<p class="version-note">暂无版本记录。</p>`}</div>
      <p class="version-note">这里只记录官方地址、大小、MD5 与时间，不保存 PDF。当前公开地址可以直接打开；历史版本仅保留元数据，旧文件可能已被官方替换或删除，本站不提供历史文件下载。</p>`;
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

  function renderBatchPanel() {
    const panel = byId("batch-panel");
    const list = byId("batch-list");
    const toggle = byId("batch-toggle");
    if (!panel || !list || !toggle) return;
    const expanded = batchExpanded && selection.size > 0;
    panel.hidden = !expanded;
    toggle.setAttribute("aria-expanded", String(expanded));
    if (!expanded) {
      list.innerHTML = "";
      return;
    }
    const previousScroll = list.scrollTop;
    const chosen = [...selection].map((id) => bookIndex.get(id)).filter(Boolean);
    list.innerHTML = chosen.map((book) => {
      const meta = book.metadata;
      const metaLine = batchMeta(meta);
      const fallback = [meta.publisher, meta.isbn ? `ISBN ${meta.isbn}` : ""].filter((value) => value && value !== "未标注").join(" · ");
      return `<li class="batch-item" data-batch-item="${esc(book.id)}">
        <div class="batch-item-main">
          <p class="batch-item-title">《${esc(meta.title)}》</p>
          <p class="batch-item-meta">${esc(metaLine || fallback || "版本信息未标注")}</p>
        </div>
        <button class="batch-item-remove" type="button" data-remove-selected="${esc(book.id)}" aria-label="移除《${esc(meta.title)}》">移除</button>
      </li>`;
    }).join("");
    list.scrollTop = previousScroll;
  }

  function updateBatchBar() {
    const bar = byId("batch-bar");
    const count = selection.size;
    const visible = count > 0;
    if (!visible) batchExpanded = false;
    bar.hidden = !visible;
    document.body.classList.toggle("has-batch", visible);
    byId("batch-count").textContent = `已选 ${count} 本`;
    byId("batch-open").disabled = count === 0;
    byId("batch-open").textContent = `打开所选 PDF（${count}）`;
    byId("batch-note").textContent = batchFeedback || `将在新窗口打开当前公开的官方 PDF，一次最多 ${MAX_BATCH} 本。`;
    renderBatchPanel();
  }

  function storedTheme() {
    try {
      const saved = window.localStorage.getItem(THEME_KEY);
      return THEME_MODES.includes(saved) ? saved : "system";
    } catch (_) {
      return "system";
    }
  }

  function systemPrefersDark() {
    try {
      return Boolean(window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches);
    } catch (_) {
      return false;
    }
  }

  function applyTheme(mode, persist) {
    const chosen = THEME_MODES.includes(mode) ? mode : "system";
    const resolved = chosen === "dark" || (chosen === "system" && systemPrefersDark()) ? "dark" : "light";
    const root = document.documentElement;
    root.setAttribute("data-theme", resolved);
    root.setAttribute("data-theme-mode", chosen);
    if (persist) {
      try {
        window.localStorage.setItem(THEME_KEY, chosen);
      } catch (_) {}
    }
    const switchRoot = byId("theme-switch");
    if (switchRoot) {
      for (const button of switchRoot.querySelectorAll("[data-theme-option]")) {
        button.setAttribute("aria-pressed", String(button.dataset.themeOption === chosen));
      }
    }
  }

  function openSelectedPDFs() {
    const chosen = books.filter((book) => selection.has(book.id) && book.active && safeUrl(book.metadata.official_pdf_url));
    let opened = 0;
    let blocked = 0;
    for (const book of chosen) {
      const win = window.open(safeUrl(book.metadata.official_pdf_url), "_blank");
      if (win) {
        win.opener = null;
        opened += 1;
      } else {
        blocked += 1;
      }
    }
    batchFeedback = blocked
      ? `已打开 ${opened} 个；浏览器拦截了 ${blocked} 个。请允许本页弹窗后重试，或逐个点“打开公开 PDF”。`
      : `已请求在新窗口打开 ${opened} 个官方 PDF；若浏览器没有自动保存，请在打开的页面中保存。`;
    updateBatchBar();
  }

  function openBook(id) {
    const book = bookIndex.get(id);
    if (!book) return;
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

  function renderChanges() {
    const list = byId("change-list");
    const all = filteredEvents();
    const countLabel = byId("change-count");
    if (countLabel) countLabel.textContent = all.length ? `共 ${all.length.toLocaleString("zh-CN")} 条记录，已全部显示` : "";
    if (!all.length) {
      list.innerHTML = `<div class="empty-state"><strong>没有匹配的事件</strong><p>换一个事件类型，或者清除搜索关键词。</p></div>`;
      return;
    }
    list.innerHTML = all.map((event) => {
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
    }).join("");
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
        const button = event.target.closest("[data-theme-option]");
        if (button) applyTheme(button.dataset.themeOption, true);
      });
    }
    try {
      const media = window.matchMedia("(prefers-color-scheme: dark)");
      const onSystemChange = () => {
        if (storedTheme() === "system") applyTheme("system", false);
      };
      if (typeof media.addEventListener === "function") media.addEventListener("change", onSystemChange);
      else if (typeof media.addListener === "function") media.addListener(onSystemChange);
    } catch (_) {}
    window.addEventListener("storage", (event) => {
      if (event.key === THEME_KEY) applyTheme(storedTheme(), false);
    });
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
    byId("batch-open").addEventListener("click", openSelectedPDFs);
    const batchToggle = byId("batch-toggle");
    if (batchToggle) {
      batchToggle.addEventListener("click", () => {
        if (!selection.size) return;
        batchExpanded = !batchExpanded;
        updateBatchBar();
      });
    }
    const batchList = byId("batch-list");
    if (batchList) {
      batchList.addEventListener("click", (event) => {
        const button = event.target.closest("[data-remove-selected]");
        if (!button) return;
        const id = button.dataset.removeSelected;
        selection.delete(id);
        syncRowSelection(id, false);
        batchFeedback = "";
        updateBatchBar();
      });
    }
    const clearBatch = () => {
      const ids = [...selection];
      selection.clear();
      batchExpanded = false;
      batchFeedback = "";
      for (const id of ids) syncRowSelection(id, false);
      updateBatchBar();
    };
    const batchClear = byId("batch-clear");
    if (batchClear) batchClear.addEventListener("click", clearBatch);
    document.addEventListener("keydown", (event) => {
      const active = document.activeElement;
      const typing = active && (active.tagName === "INPUT" || active.tagName === "TEXTAREA" || active.tagName === "SELECT" || active.isContentEditable);
      if (event.key === "/" && !typing && !byId("book-dialog").open) {
        event.preventDefault();
        byId("search-input").focus();
      }
    });
  }

  renderStats();
  applyTheme(storedTheme(), false);
  initStage();
  renderStages();
  renderFacets();
  renderBooks();
  renderChanges();
  updateBatchBar();
  bindEvents();
})();
