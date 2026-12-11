import "./style.css";
import { Clipboard, Events } from "@wailsio/runtime";
import { AISDesktopService } from "../bindings/ais-desktop";
import {
  AccountDTO,
  type LoginStatusEvent,
  type ProviderGroupDTO,
  type UsageDoneEvent,
  type UsageUpdateEvent,
} from "../bindings/ais-desktop/models.js";
import {
  type DesktopSettings,
  type DoctorReport,
  type ExternalProviderConfig,
  ExternalProviderInfo,
  type GCReport,
} from "../bindings/ais/core/models.js";
import { ICONS } from "./icons.js";
import {
  ACCOUNT_KIND_DEFAULT,
  ACCOUNT_KIND_REGISTERED,
  ACCOUNT_KIND_UNLINKED,
  ALL_LIMITS_KEY,
  type AppState,
  type ProviderTab,
  collectModelGroups,
  createInitialState,
  findBucket,
  formatPct,
  formatResetLabel,
  formatShortTime,
  isStaleTimestamp,
  isValidProfileName,
  quotaTone,
  selectModelGroup,
  selectModelGroups,
  shortGroupLabel,
  usageCacheKey,
  visibleUnlinkedAccounts,
} from "./state.js";

let appState: AppState;
let toastTimer: number | undefined;
let refreshIntervalTimer: number | undefined;
let activeModalCleanup: (() => void) | null = null;
const mediaDark = window.matchMedia("(prefers-color-scheme: dark)");

// DOM refs
const titlebarActionsEl = document.getElementById("titlebar-actions") as HTMLDivElement;
const titlebarLeftEl = document.getElementById("titlebar-left") as HTMLDivElement;
const compactViewEl = document.getElementById("compact-view") as HTMLElement;
const miniViewEl = document.getElementById("mini-view") as HTMLElement;
const headerSubtitleEl = document.getElementById("header-subtitle") as HTMLSpanElement;
const btnSearchToggle = document.getElementById("btn-search-toggle") as HTMLButtonElement;
const btnRefreshAll = document.getElementById("btn-refresh-all") as HTMLButtonElement;
const btnOpenAdd = document.getElementById("btn-open-add") as HTMLButtonElement;
const searchBarEl = document.getElementById("search-bar") as HTMLDivElement;
const searchInputEl = document.getElementById("search-input") as HTMLInputElement;
const sortSelectEl = document.getElementById("sort-select") as HTMLSelectElement;
const providerTabsEl = document.getElementById("provider-tabs") as HTMLElement;
const modelBarEl = document.getElementById("model-bar") as HTMLDivElement;
const modelSelectEl = document.getElementById("model-select") as HTMLSelectElement;
const btnSwitchBest = document.getElementById("btn-switch-best") as HTMLButtonElement;
const tableHeadEl = document.getElementById("table-head") as HTMLDivElement;
const accountListEl = document.getElementById("account-list") as HTMLDivElement;
const footerDotEl = document.getElementById("footer-dot") as HTMLSpanElement;
const footerUpdatedEl = document.getElementById("footer-updated") as HTMLSpanElement;
const btnManage = document.getElementById("btn-manage") as HTMLButtonElement;
const btnSettings = document.getElementById("btn-settings") as HTMLButtonElement;
const miniListEl = document.getElementById("mini-list") as HTMLDivElement;
const modalOverlayEl = document.getElementById("modal-overlay") as HTMLDivElement;
const modalTitleEl = document.getElementById("modal-title") as HTMLHeadingElement;
const modalCloseBtn = document.getElementById("modal-close") as HTMLButtonElement;
const modalBodyEl = document.getElementById("modal-body") as HTMLDivElement;
const toastEl = document.getElementById("toast") as HTMLDivElement;

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB"];
  let value = bytes / 1024;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  return `${value.toFixed(1)} ${units[idx]}`;
}

function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  text?: string
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function showToast(message: string, kind: "normal" | "error" | "success" = "normal"): void {
  toastEl.textContent = message;
  toastEl.className = kind === "normal" ? "toast" : `toast ${kind}`;
  toastEl.classList.remove("hidden");
  if (toastTimer !== undefined) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => {
    toastEl.classList.add("hidden");
  }, 3600);
}

function resolveTheme(theme: string): "dark" | "light" {
  if (theme === "light") return "light";
  if (theme === "dark") return "dark";
  return mediaDark.matches ? "dark" : "light";
}

function applyTheme(): void {
  document.body.setAttribute("data-theme", resolveTheme(appState.settings.theme));
}

function platformKey(): "darwin" | "linux" | "windows" {
  if (appState.platform.startsWith("windows")) return "windows";
  if (appState.platform.startsWith("linux")) return "linux";
  return "darwin";
}

function getGroup(provider: string): ProviderGroupDTO | undefined {
  return appState.inventory.groups.find((g) => g.provider === provider);
}

function getAccountQuota(acc: AccountDTO, modelGroupPref?: string): {
  fiveH: number | null;
  week: number | null;
  fiveHReset?: string;
  weekReset?: string;
  groupName?: string;
  error?: string;
  updatedAt?: string;
  updating: boolean;
} {
  const key = usageCacheKey(acc.provider, acc.kind, acc.name, acc.dataDir);
  const updating = appState.refreshing || appState.refreshingKeys.has(key);
  const entry = appState.usage[key];
  if (!entry) {
    return { fiveH: null, week: null, updating };
  }
  const grp = selectModelGroup(entry.groups, modelGroupPref);
  const b5h = findBucket(grp, "5h");
  const bWeek = findBucket(grp, "weekly");
  return {
    fiveH: b5h ? b5h.remainingFraction : null,
    week: bWeek ? bWeek.remainingFraction : null,
    fiveHReset: b5h?.resetTime,
    weekReset: bWeek?.resetTime,
    groupName: grp?.name,
    error: entry.error,
    updatedAt: entry.updatedAt,
    updating,
  };
}

function applyRefreshTimer(): void {
  if (refreshIntervalTimer !== undefined) {
    window.clearInterval(refreshIntervalTimer);
    refreshIntervalTimer = undefined;
  }
  const policy = appState.settings.refreshPolicy;
  const mins = policy === "3m" ? 3 : policy === "5m" ? 5 : policy === "15m" ? 15 : policy === "30m" ? 30 : 0;
  if (mins > 0) {
    refreshIntervalTimer = window.setInterval(() => {
      void triggerRefreshAll();
    }, mins * 60 * 1000);
  }
}

async function triggerRefreshAll(): Promise<void> {
  if (appState.refreshing) return;
  appState.refreshing = true;
  renderTitlebar();
  renderFooter();
  refreshVisibleQuotaNodes();
  try {
    await AISDesktopService.RefreshAllUsage();
  } catch (err) {
    appState.refreshing = false;
    renderTitlebar();
    renderFooter();
    showToast(err instanceof Error ? err.message : String(err), "error");
  }
}

async function triggerRefreshSingle(acc: AccountDTO): Promise<void> {
  const key = usageCacheKey(acc.provider, acc.kind, acc.name, acc.dataDir);
  if (appState.refreshingKeys.has(key)) return;
  appState.refreshingKeys.add(key);
  refreshSingleAccountNode(key);
  try {
    if (acc.provider === "opencode") {
      const names = await AISDesktopService.InspectOpenCodeProfile(acc.name);
      appState.openCodeIntegrations[acc.name] = names;
      showToast(
        `OpenCode (${acc.name}): ${names.length > 0 ? names.join(", ") : "No connected integrations"}`,
        "success"
      );
      return;
    }
    if (acc.provider === "cursor") {
      const info = await AISDesktopService.InspectExternalProvider("cursor");
      const cg = getGroup("cursor");
      if (cg?.default) {
        if (info.account) cg.default.email = info.account;
        if (info.activeModel) cg.default.source = info.activeModel;
      }
      if (info.error) {
        showToast(`Cursor: ${info.error}`, "error");
      } else {
        showToast(`Cursor: ${info.account || info.activeModel || "Status checked"}`, "success");
      }
      return;
    }
    const entry = await AISDesktopService.RefreshAccountUsage(
      acc.provider,
      acc.name,
      acc.kind,
      acc.dataDir || ""
    );
    appState.usage[key] = entry;
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
  } finally {
    appState.refreshingKeys.delete(key);
    if (appState.mode === "compact") {
      renderModelSelector();
      refreshSingleAccountNode(key);
      if (appState.expandedKey === key) {
        renderAccountList();
      }
    } else {
      renderMiniView();
    }
  }
}

async function quickSwitch(provider: string, name: string): Promise<void> {
  const switchId = `${provider}:${name}`;
  if (appState.switchingKey === switchId) return;
  appState.switchingKey = switchId;
  renderActiveView();
  try {
    const updated = await AISDesktopService.SwitchAccount(provider, name);
    appState.inventory = updated;
    appState.miniDropdownProvider = null;
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
  } finally {
    appState.switchingKey = null;
    renderAll();
  }
}

async function setWindowMode(mode: "compact" | "mini"): Promise<void> {
  try {
    appState.miniDropdownProvider = null;
    const cfg = await AISDesktopService.SetWindowMode(mode);
    appState.settings = cfg;
    appState.mode = mode;
    document.body.setAttribute("data-mode", mode);
    renderAll();
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
  }
}

async function toggleAlwaysOnTop(): Promise<void> {
  try {
    const next = await AISDesktopService.ToggleAlwaysOnTop();
    appState.settings.alwaysOnTop = next;
    renderTitlebar();
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
  }
}

async function saveSettings(next: DesktopSettings): Promise<void> {
  try {
    const saved = await AISDesktopService.SaveSettings(next);
    appState.settings = saved;
    applyTheme();
    applyRefreshTimer();
    renderAll();
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
    renderAll();
  }
}

function summarizeQuotaCandidate(groups: Array<{ buckets?: Array<{ window: string; remainingFraction: number }> }> | undefined): { min5h: number; minWeek: number } | null {
  if (!groups || groups.length === 0) return null;
  let min5h = 1.0;
  let minWeek = 1.0;
  let has5h = false;
  let hasWeek = false;
  let hasAny = false;
  for (const g of groups) {
    for (const b of g.buckets || []) {
      hasAny = true;
      if (b.window === "5h") {
        if (!has5h || b.remainingFraction < min5h) {
          min5h = b.remainingFraction;
          has5h = true;
        }
      } else if (b.window === "weekly") {
        if (!hasWeek || b.remainingFraction < minWeek) {
          minWeek = b.remainingFraction;
          hasWeek = true;
        }
      }
    }
  }
  return hasAny ? { min5h, minWeek } : null;
}

function findBestSwitchCandidate(provider: string): { name: string; min5h: number } | null {
  if (provider !== "agy" && provider !== "codex" && provider !== "claude") return null;
  const g = getGroup(provider);
  if (!g) return null;
  const candidates: Array<{ name: string; active: boolean; kind: number; min5h: number; minWeek: number }> = [];
  const consider = (acc: AccountDTO) => {
    const key = usageCacheKey(provider, acc.kind, acc.name, acc.dataDir);
    const entry = appState.usage[key];
    if (!entry || entry.error) return;
    const sum = summarizeQuotaCandidate(entry.groups);
    if (!sum) return;
    candidates.push({
      name: acc.kind === ACCOUNT_KIND_DEFAULT ? "default" : acc.name,
      active: acc.active,
      kind: acc.kind,
      min5h: sum.min5h,
      minWeek: sum.minWeek,
    });
  };
  for (const r of g.registered) consider(r);
  if (g.default) consider(g.default);
  if (candidates.length < 2) return null;
  candidates.sort((a, b) => {
    if (Math.abs(a.min5h - b.min5h) > 1e-6) return b.min5h - a.min5h;
    if (Math.abs(a.minWeek - b.minWeek) > 1e-6) return b.minWeek - a.minWeek;
    if (a.active !== b.active) return a.active ? -1 : 1;
    if (a.kind !== b.kind) return a.kind === ACCOUNT_KIND_REGISTERED ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
  const top = candidates[0];
  if (!top || top.active) return null;
  return { name: top.name, min5h: top.min5h };
}

async function triggerSwitchBest(provider: string): Promise<void> {
  try {
    const updated = await AISDesktopService.SwitchBestAccount(provider);
    appState.inventory = updated;
    appState.miniDropdownProvider = null;
    const chosen = updated.active?.[provider] || "Original CLI";
    showToast(`Switched ${provider} to ${chosen}`, "success");
    renderAll();
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
  }
}

function renderTitlebar(): void {
  const plat = platformKey();
  document.body.setAttribute("data-platform", plat);

  titlebarLeftEl.innerHTML = "";
  if (plat !== "darwin") {
    const badge = el("span", "badge", "AIS");
    titlebarLeftEl.appendChild(badge);
  }

  titlebarActionsEl.innerHTML = "";
  if (appState.mode === "mini") {
    const refBtn = el("button", "icon-btn icon-btn-flat");
    refBtn.type = "button";
    refBtn.title = "Refresh all quotas";
    refBtn.setAttribute("aria-label", "Refresh all quotas");
    refBtn.innerHTML = ICONS.refresh;
    if (appState.refreshing) refBtn.classList.add("spinning");
    refBtn.addEventListener("click", () => void triggerRefreshAll());
    titlebarActionsEl.appendChild(refBtn);
  }

  const pinBtn = el("button", "icon-btn icon-btn-flat");
  pinBtn.type = "button";
  pinBtn.title = appState.settings.alwaysOnTop ? "Unpin from top" : "Always on top";
  pinBtn.setAttribute("aria-label", "Toggle always on top");
  if (appState.settings.alwaysOnTop) pinBtn.classList.add("active");
  pinBtn.innerHTML = ICONS.pin;
  pinBtn.addEventListener("click", () => void toggleAlwaysOnTop());
  titlebarActionsEl.appendChild(pinBtn);

  const modeBtn = el("button", "icon-btn icon-btn-flat");
  modeBtn.type = "button";
  if (appState.mode === "mini") {
    modeBtn.title = "Expand to Compact Mode (⌘M)";
    modeBtn.setAttribute("aria-label", "Expand to Compact Mode");
    modeBtn.innerHTML = ICONS.expand;
    modeBtn.addEventListener("click", () => void setWindowMode("compact"));
  } else {
    modeBtn.title = "Collapse to Mini Mode (⌘M)";
    modeBtn.setAttribute("aria-label", "Collapse to Mini Mode");
    modeBtn.innerHTML = ICONS.collapse;
    modeBtn.addEventListener("click", () => void setWindowMode("mini"));
  }
  titlebarActionsEl.appendChild(modeBtn);

  if (plat !== "darwin") {
    const minBtn = el("button", "icon-btn icon-btn-flat");
    minBtn.type = "button";
    minBtn.title = "Minimize";
    minBtn.setAttribute("aria-label", "Minimize window");
    minBtn.innerHTML = ICONS.minimize;
    minBtn.addEventListener("click", () => void AISDesktopService.MinimizeWindow());
    titlebarActionsEl.appendChild(minBtn);

    const closeBtn = el("button", "icon-btn icon-btn-flat");
    closeBtn.type = "button";
    const hidesOnClose = appState.settings.runInBackground && appState.settings.showInMenuBar;
    closeBtn.title = hidesOnClose ? "Hide to tray" : "Close AIS Desktop";
    closeBtn.setAttribute("aria-label", hidesOnClose ? "Hide window to tray" : "Close window");
    closeBtn.innerHTML = ICONS.close;
    closeBtn.addEventListener("click", () => void AISDesktopService.CloseWindow());
    titlebarActionsEl.appendChild(closeBtn);
  }
}

function renderProviderTabs(): void {
  providerTabsEl.innerHTML = "";
  const agy = getGroup("agy");
  const codex = getGroup("codex");
  const claude = getGroup("claude");
  const opencode = getGroup("opencode");
  const cursor = getGroup("cursor");
  const otherCount = (appState.inventory.external || []).length;

  const tabs: Array<{ id: ProviderTab; label: string }> = [
    { id: "agy", label: `Antigravity (${agy?.registered.length ?? 0})` },
    { id: "codex", label: `Codex (${codex?.registered.length ?? 0})` },
    { id: "claude", label: `Claude (${claude?.registered.length ?? 0})` },
    { id: "opencode", label: `OpenCode (${opencode?.registered.length ?? 0})` },
  ];
  if (cursor) {
    tabs.push({ id: "cursor", label: "Cursor" });
  }
  tabs.push({ id: "other", label: otherCount > 0 ? `Other (${otherCount})` : "Other" });

  for (const t of tabs) {
    const btn = el("button", "provider-tab", t.label);
    btn.type = "button";
    btn.setAttribute("role", "tab");
    btn.setAttribute("aria-selected", String(appState.activeTab === t.id));
    btn.addEventListener("click", async () => {
      appState.activeTab = t.id;
      appState.expandedKey = null;
      appState.settings.activeProvider = t.id;
      void AISDesktopService.SaveSettings(appState.settings).catch(() => {});
      if (t.id === "other" && (!appState.inventory.external || appState.inventory.external.length === 0)) {
        try {
          appState.inventory.external = await AISDesktopService.GetExternalProviders();
        } catch {
          // Ignore scan error
        }
      }
      renderCompactView();
    });
    providerTabsEl.appendChild(btn);
  }
}

function renderModelSelector(): void {
  if (
    appState.activeTab === "other" ||
    appState.activeTab === "opencode" ||
    appState.activeTab === "cursor"
  ) {
    modelBarEl.classList.add("hidden");
    return;
  }
  const group = getGroup(appState.activeTab);
  const modelNames = collectModelGroups(group, appState.usage);
  const best = findBestSwitchCandidate(appState.activeTab);
  if (modelNames.length === 0 && !best) {
    modelBarEl.classList.add("hidden");
    return;
  }
  modelBarEl.classList.remove("hidden");
  const selectWrap = modelSelectEl.parentElement;
  if (selectWrap) {
    selectWrap.classList.toggle("hidden", modelNames.length === 0);
  }
  if (modelNames.length > 0) {
    const current = appState.settings.selectedModelGroup?.[appState.activeTab] || ALL_LIMITS_KEY;
    modelSelectEl.innerHTML = "";
    const allOpt = document.createElement("option");
    allOpt.value = ALL_LIMITS_KEY;
    allOpt.textContent = modelNames.length > 1 ? `All limits (${modelNames.length})` : shortGroupLabel(modelNames[0]);
    if (current === ALL_LIMITS_KEY || !modelNames.includes(current)) allOpt.selected = true;
    modelSelectEl.appendChild(allOpt);
    if (modelNames.length > 1) {
      for (const name of modelNames) {
        const opt = document.createElement("option");
        opt.value = name;
        opt.textContent = shortGroupLabel(name);
        if (name === current) opt.selected = true;
        modelSelectEl.appendChild(opt);
      }
    }
  }
  if (best) {
    const bestLabel = best.name === "default" ? "Original" : best.name;
    btnSwitchBest.textContent = `Best: ${bestLabel} (${Math.round(best.min5h * 100)}%)`;
    btnSwitchBest.classList.remove("hidden");
  } else {
    btnSwitchBest.classList.add("hidden");
  }
}

function makeQuotaCell(fraction: number | null, updating: boolean, error?: string): HTMLDivElement {
  const cell = el("div", "quota-cell");
  const track = el("div", "quota-track");
  const fill = el("div", "quota-fill");
  const tone = quotaTone(fraction);
  if (fraction !== null) {
    fill.classList.add(tone);
    fill.style.width = `${Math.max(0, Math.min(100, fraction * 100))}%`;
  } else {
    fill.style.width = "0%";
  }
  track.appendChild(fill);
  cell.appendChild(track);

  const pct = el("span", "quota-pct");
  if (updating && fraction === null) {
    pct.textContent = "…";
  } else if (fraction !== null) {
    pct.classList.add(tone);
    pct.textContent = formatPct(fraction);
  } else if (error) {
    pct.textContent = "—";
    pct.title = error;
  } else {
    pct.textContent = "—";
  }
  cell.appendChild(pct);
  return cell;
}

function buildAccountRowElement(acc: AccountDTO, modelPref?: string): HTMLDivElement {
  const key = usageCacheKey(acc.provider, acc.kind, acc.name, acc.dataDir);
  const wrap = el("div", "account-row-wrap");
  wrap.setAttribute("role", "listitem");
  wrap.dataset.usageKey = key;

  const entry = appState.usage[key];
  const updating = appState.refreshing || appState.refreshingKeys.has(key);
  const groups = selectModelGroups(entry?.groups, modelPref);
  const hasLimitRows = groups.length > 0;

  const row = el("div", "account-row");
  if (acc.active) row.classList.add("active");
  if (appState.switchingKey === `${acc.provider}:${acc.name}`) row.classList.add("switching");

  const actionBtn = el("button", "row-action-btn");
  actionBtn.type = "button";
  if (acc.active) {
    actionBtn.classList.add("active");
    actionBtn.title = "Active profile · click for details";
    actionBtn.setAttribute("aria-label", `Details for ${acc.displayName}`);
    actionBtn.innerHTML = ICONS.check;
  } else {
    actionBtn.title = "Show details";
    actionBtn.setAttribute("aria-label", `Details for ${acc.displayName}`);
    actionBtn.innerHTML = ICONS.chevronRight;
  }
  actionBtn.addEventListener("click", (ev) => {
    ev.stopPropagation();
    appState.expandedKey = appState.expandedKey === key ? null : key;
    renderAccountList();
  });

  const subs: string[] = [];
  if (appState.settings.showEmail && acc.email) subs.push(acc.email);
  if (acc.provider === "cursor" && acc.source) subs.push(acc.source);
  if (acc.provider === "opencode" && appState.openCodeIntegrations[acc.name]) {
    const list = appState.openCodeIntegrations[acc.name];
    subs.push(list.length > 0 ? list.join(", ") : "no integrations");
  }
  if (acc.kind === ACCOUNT_KIND_UNLINKED && !acc.isDefaultDir && acc.source) subs.push(acc.source);
  if (acc.duplicateIdentity) subs.push("shared account");
  if (entry?.error) subs.push(entry.error);
  else if (entry?.updatedAt && isStaleTimestamp(entry.updatedAt)) subs.push("stale");

  if (hasLimitRows) {
    const top = el("div", "account-row-top-multi");
    const profileInline = el("div", "profile-cell-inline");
    const dot = el("span", "status-dot");
    if (acc.active) {
      dot.classList.add("healthy");
    } else if (entry?.error) {
      dot.classList.add("critical");
    }
    profileInline.appendChild(dot);
    profileInline.appendChild(el("span", "profile-name", acc.displayName));
    appendAccountBadges(profileInline, acc);
    if (subs.length > 0) {
      profileInline.appendChild(el("span", "profile-email-inline", subs.join(" · ")));
    }
    top.appendChild(profileInline);
    top.appendChild(actionBtn);
    row.appendChild(top);

    const limitLines = el("div", "limit-lines");
    for (const grp of groups) {
      const b5h = findBucket(grp, "5h");
      const bWk = findBucket(grp, "weekly");
      const line = el("div", "limit-line");
      line.appendChild(el("span", "limit-name", shortGroupLabel(grp.name)));
      line.appendChild(makeQuotaCell(b5h ? b5h.remainingFraction : null, updating, entry?.error));
      line.appendChild(makeQuotaCell(bWk ? bWk.remainingFraction : null, updating, entry?.error));
      line.appendChild(el("span", ""));
      limitLines.appendChild(line);
    }
    row.appendChild(limitLines);
  } else {
    const top = el("div", "account-row-top");
    const profileCell = el("div", "profile-cell");
    const dot = el("span", "status-dot");
    if (acc.active) {
      dot.classList.add("healthy");
    } else if (entry?.error) {
      dot.classList.add("critical");
    }
    profileCell.appendChild(dot);

    const textWrap = el("div", "profile-text");
    const nameLine = el("div", "profile-name-row");
    nameLine.appendChild(el("span", "profile-name", acc.displayName));
    appendAccountBadges(nameLine, acc);
    textWrap.appendChild(nameLine);
    if (subs.length > 0) {
      textWrap.appendChild(el("span", "profile-sub", subs.join(" · ")));
    }
    profileCell.appendChild(textWrap);
    top.appendChild(profileCell);

    top.appendChild(makeQuotaCell(null, updating, entry?.error));
    top.appendChild(makeQuotaCell(null, updating, entry?.error));
    top.appendChild(actionBtn);
    row.appendChild(top);
  }

  // One-click Quick Switch for registered and Original CLI rows; details toggle for active row.
  row.addEventListener("click", () => {
    if (acc.kind === ACCOUNT_KIND_UNLINKED) {
      openAddOrLinkModal({
        provider: acc.provider,
        suggestedName: acc.name,
        fromDir: acc.dataDir || "",
        relogin: false,
      });
      return;
    }
    if (!acc.active) {
      void quickSwitch(acc.provider, acc.name);
    } else {
      appState.expandedKey = appState.expandedKey === key ? null : key;
      renderAccountList();
    }
  });

  wrap.appendChild(row);

  if (appState.expandedKey === key) {
    wrap.appendChild(buildAccountDetails(acc, key));
  }
  return wrap;
}

function buildAccountDetails(acc: AccountDTO, key: string): HTMLDivElement {
  const box = el("div", "account-details");
  const entry = appState.usage[key];
  const meta = el("div", "detail-meta");
  if (acc.email) meta.appendChild(el("span", "", `Account: ${acc.email}`));
  if (acc.kind === ACCOUNT_KIND_DEFAULT) {
    meta.appendChild(el("span", "", `Mode: Default (${acc.provider} CLI)`));
  } else if (acc.kind === ACCOUNT_KIND_UNLINKED) {
    meta.appendChild(el("span", "", `Unlinked (${acc.source || "external"})`));
  }
  if (acc.duplicateIdentity) {
    meta.appendChild(el("span", "", "Shares upstream identity with another profile"));
  }
  if (entry?.updatedAt) {
    const staleTag = isStaleTimestamp(entry.updatedAt) ? " (stale)" : "";
    meta.appendChild(el("span", "", `Checked ${formatShortTime(entry.updatedAt)}${staleTag}`));
  }
  if (entry?.error) {
    meta.appendChild(el("span", "badge err", `Usage: ${entry.error}`));
  }
  if (acc.provider === "cursor" && acc.source) {
    meta.appendChild(el("span", "", `Model: ${acc.source}`));
  }
  if (acc.provider === "opencode") {
    const connected = appState.openCodeIntegrations[acc.name];
    if (connected) {
      meta.appendChild(
        el("span", "", `Auth integrations: ${connected.length > 0 ? connected.join(", ") : "None connected"}`)
      );
    }
  }
  if (acc.dataDir) {
    meta.appendChild(el("span", "", `Dir: ${acc.dataDir}`));
  }
  if (acc.note) {
    meta.appendChild(el("span", "", `Note: ${acc.note}`));
  }
  box.appendChild(meta);

  if (entry?.groups && entry.groups.length > 0) {
    const list = el("div", "detail-quota-list");
    for (const g of entry.groups) {
      const b5h = findBucket(g, "5h");
      const bWk = findBucket(g, "weekly");
      const line = el("div", "detail-quota-row");
      line.appendChild(el("span", "", shortGroupLabel(g.name)));
      line.appendChild(
        el("span", "", `5h: ${b5h ? `${formatPct(b5h.remainingFraction)} (${formatResetLabel(b5h.resetTime)})` : "—"}`)
      );
      line.appendChild(
        el("span", "", `Wk: ${bWk ? `${formatPct(bWk.remainingFraction)} (${formatResetLabel(bWk.resetTime)})` : "—"}`)
      );
      list.appendChild(line);
    }
    box.appendChild(list);
  }

  const actions = el("div", "detail-actions");
  if (!acc.active && acc.kind !== ACCOUNT_KIND_UNLINKED) {
    const swBtn = el("button", "btn-primary", "Switch");
    swBtn.type = "button";
    swBtn.addEventListener("click", () => void quickSwitch(acc.provider, acc.name));
    actions.appendChild(swBtn);
  }

  if (acc.provider === "agy" || acc.provider === "codex" || acc.provider === "claude" || acc.provider === "opencode" || acc.provider === "cursor") {
    const refLabel = appState.refreshingKeys.has(key)
      ? "Checking…"
      : "Refresh";
    const refBtn = el("button", "btn-secondary", refLabel);
    refBtn.type = "button";
    refBtn.disabled = appState.refreshingKeys.has(key);
    refBtn.addEventListener("click", () => void triggerRefreshSingle(acc));
    actions.appendChild(refBtn);
  }

  if (acc.kind === ACCOUNT_KIND_DEFAULT && (acc.provider === "opencode" || acc.provider === "cursor")) {
    const reloginBtn = el("button", "btn-secondary", "Re-login");
    reloginBtn.type = "button";
    reloginBtn.addEventListener("click", () =>
      openAddOrLinkModal({ provider: acc.provider, suggestedName: "default", fromDir: "", relogin: true })
    );
    actions.appendChild(reloginBtn);
  }

  if (acc.provider === "opencode" || acc.provider === "cursor") {
    const cfgBtn = el("button", "btn-secondary", "Configure");
    cfgBtn.type = "button";
    cfgBtn.addEventListener("click", () =>
      void openConfigureExternalModal(
        new ExternalProviderInfo({
          id: acc.provider,
          title:
            acc.provider === "cursor"
              ? "Cursor"
              : `OpenCode (${acc.kind === ACCOUNT_KIND_DEFAULT ? "default" : acc.name})`,
          configurable: true,
          capabilityNote:
            acc.provider === "cursor"
              ? "Cursor stores OAuth logins in shared macOS Keychain; saving updates cli-config.json."
              : "",
        }),
        acc.provider === "opencode" ? acc.name : ""
      )
    );
    actions.appendChild(cfgBtn);
  }

  if (acc.kind !== ACCOUNT_KIND_UNLINKED && (acc.provider === "codex" || acc.provider === "claude" || acc.provider === "agy")) {
    const termBtn = el("button", "btn-secondary", "Open Terminal");
    termBtn.type = "button";
    termBtn.addEventListener("click", () => {
      void AISDesktopService.LaunchAccountTerminal(acc.provider, acc.name).catch((err) => {
        showToast(err instanceof Error ? err.message : String(err), "error");
      });
    });
    actions.appendChild(termBtn);
  }

  if (acc.kind !== ACCOUNT_KIND_UNLINKED && acc.provider !== "cursor") {
    const copyEnvBtn = el("button", "btn-secondary", "Copy Env");
    copyEnvBtn.type = "button";
    copyEnvBtn.addEventListener("click", async () => {
      try {
        const snippet = await AISDesktopService.GetAccountLaunchEnv(acc.provider, acc.name);
        await copyTextToClipboard(snippet);
        showToast("Copied session environment command", "success");
      } catch (err) {
        showToast(err instanceof Error ? err.message : String(err), "error");
      }
    });
    actions.appendChild(copyEnvBtn);
  }

  if (acc.kind === ACCOUNT_KIND_REGISTERED) {
    const reloginBtn = el("button", "btn-secondary", "Re-login");
    reloginBtn.type = "button";
    reloginBtn.addEventListener("click", () =>
      openAddOrLinkModal({ provider: acc.provider, suggestedName: acc.name, fromDir: "", relogin: true })
    );
    actions.appendChild(reloginBtn);

    const renameBtn = el("button", "btn-secondary", "Rename");
    renameBtn.type = "button";
    renameBtn.addEventListener("click", () => openRenameModal(acc));
    actions.appendChild(renameBtn);

    const removeBtn = el("button", "btn-danger", "Remove");
    removeBtn.type = "button";
    removeBtn.addEventListener("click", () => openRemoveModal(acc));
    actions.appendChild(removeBtn);
  } else if (acc.kind === ACCOUNT_KIND_UNLINKED) {
    const linkBtn = el("button", "btn-primary", "Link account");
    linkBtn.type = "button";
    linkBtn.addEventListener("click", () =>
      openAddOrLinkModal({
        provider: acc.provider,
        suggestedName: acc.name,
        fromDir: acc.dataDir || "",
        relogin: false,
      })
    );
    actions.appendChild(linkBtn);
  }

  box.appendChild(actions);

  if (acc.kind !== ACCOUNT_KIND_UNLINKED && acc.provider !== "cursor") {
    const metaForm = el("div", "detail-meta-form");
    const tagInput = rawTextInput("detail-meta-input detail-meta-tag", "Tag (20)");
    tagInput.maxLength = 20;
    tagInput.value = acc.tag || "";
    const noteInput = rawTextInput("detail-meta-input detail-meta-note", "Note (optional)");
    noteInput.maxLength = 120;
    noteInput.value = acc.note || "";
    const saveMetaBtn = el("button", "btn-secondary", "Save Note");
    saveMetaBtn.type = "button";
    saveMetaBtn.addEventListener("click", async () => {
      saveMetaBtn.disabled = true;
      try {
        const updated = await AISDesktopService.SaveAccountMeta(
          acc.provider,
          acc.name,
          tagInput.value,
          noteInput.value
        );
        appState.inventory = updated;
        showToast("Saved account tag & note", "success");
        renderAll();
      } catch (err) {
        showToast(err instanceof Error ? err.message : String(err), "error");
        saveMetaBtn.disabled = false;
      }
    });
    metaForm.appendChild(tagInput);
    metaForm.appendChild(noteInput);
    metaForm.appendChild(saveMetaBtn);
    box.appendChild(metaForm);
  }
  return box;
}

function sortAccounts(list: AccountDTO[], modelPref?: string): AccountDTO[] {
  const sortBy = appState.settings.sortBy || "name";
  const copy = [...list];
  copy.sort((a, b) => {
    if (sortBy === "quota_5h" || sortBy === "quota_week") {
      const qa = getAccountQuota(a, modelPref);
      const qb = getAccountQuota(b, modelPref);
      const va = sortBy === "quota_5h" ? qa.fiveH ?? -1 : qa.week ?? -1;
      const vb = sortBy === "quota_5h" ? qb.fiveH ?? -1 : qb.week ?? -1;
      if (va !== vb) return vb - va;
    }
    return a.displayName.localeCompare(b.displayName);
  });
  return copy;
}

function renderAccountList(): void {
  accountListEl.innerHTML = "";
  const query = appState.searchQuery.trim().toLowerCase();

  if (appState.activeTab === "other") {
    tableHeadEl.classList.add("hidden");
    renderOtherTab(query);
    return;
  }

  tableHeadEl.classList.remove("hidden");
  const group = getGroup(appState.activeTab);
  if (!group) {
    accountListEl.appendChild(el("div", "empty-state", "Provider unavailable."));
    return;
  }

  if (!group.supported && group.supportMsg) {
    accountListEl.appendChild(el("div", "info-banner", group.supportMsg));
  } else if (group.provider === "opencode") {
    accountListEl.appendChild(
      el(
        "div",
        "info-banner",
        "OpenCode profiles isolate XDG directories. Use + Add, Refresh, Re-login, or Configure."
      )
    );
  } else if (group.provider === "cursor") {
    accountListEl.appendChild(
      el(
        "div",
        "info-banner",
        "Cursor CLI does not expose quota via non-interactive CLI or local files (run /usage inside cursor-agent chat or check cursor.com/dashboard). Refresh checks email, plan tier, and model."
      )
    );
  }

  const modelPref = appState.settings.selectedModelGroup?.[group.provider];
  const filteredRegistered = sortAccounts(
    group.registered.filter((a) => matchesAccountQuery(a, query)),
    modelPref
  );

  for (const acc of filteredRegistered) {
    accountListEl.appendChild(buildAccountRowElement(acc, modelPref));
  }

  if (group.default && matchesAccountQuery(group.default, query)) {
    accountListEl.appendChild(buildAccountRowElement(group.default, modelPref));
  }

  const visibleUnlinked = visibleUnlinkedAccounts(group).filter((u) => matchesAccountQuery(u, query));

  if (visibleUnlinked.length > 0) {
    accountListEl.appendChild(el("div", "section-divider", "Discovered Unlinked"));
    for (const acc of visibleUnlinked) {
      accountListEl.appendChild(buildAccountRowElement(acc, modelPref));
    }
  }

  if (filteredRegistered.length === 0 && !group.default && visibleUnlinked.length === 0) {
    const empty = el("div", "empty-state");
    empty.appendChild(el("strong", "", query ? "No matching profiles" : `No ${group.title} profiles`));
    empty.appendChild(
      el("span", "", query ? "Try a different filter." : "Click + Add to sign in with the official CLI or link an existing directory.")
    );
    accountListEl.appendChild(empty);
  }
}

function renderOtherTab(query: string): void {
  const external = (appState.inventory.external || []).filter((item) => matchesExternalQuery(item, query));
  accountListEl.appendChild(
    el(
      "div",
      "info-banner",
      "External AI tools grouped by provider (Cursor, OpenCode, Gemini CLI, Ollama, and more). Click a provider for details or status."
    )
  );
  if (external.length === 0) {
    accountListEl.appendChild(
      el("div", "empty-state", query ? "No matching external AI tools." : "No additional external AI tools detected.")
    );
    return;
  }
  for (const item of external) {
    accountListEl.appendChild(buildExternalProviderElement(item));
  }
}

function matchesExternalQuery(item: ExternalProviderInfo, query: string): boolean {
  if (!query) return true;
  if (item.title.toLowerCase().includes(query) || item.id.toLowerCase().includes(query)) return true;
  if (item.summary.toLowerCase().includes(query)) return true;
  if ((item.account || "").toLowerCase().includes(query)) return true;
  if ((item.activeModel || "").toLowerCase().includes(query)) return true;
  if ((item.configDir || "").toLowerCase().includes(query)) return true;
  return item.installations.some(
    (inst) => inst.name.toLowerCase().includes(query) || inst.path.toLowerCase().includes(query)
  );
}

function summarizeInstallKinds(item: ExternalProviderInfo): string {
  const hasApp = item.installations.some((x) => x.kind === "app");
  const hasCli = item.installations.some((x) => x.kind !== "app");
  if (hasApp && hasCli) return "APP + CLI";
  if (hasApp) return "APP";
  return "CLI";
}

function buildExternalProviderElement(item: ExternalProviderInfo): HTMLDivElement {
  const wrap = el("div", "other-item-wrap");
  const expanded = appState.expandedOtherId === item.id;
  const inspecting = appState.inspectingOtherIds.has(item.id);

  const row = el("div", "other-item");
  const left = el("div", "other-item-left");
  const topLine = el("div", "other-item-top");
  topLine.appendChild(el("span", "profile-name", item.title));
  topLine.appendChild(el("span", "badge default-badge", item.isolation));
  topLine.appendChild(el("span", "badge default-badge", summarizeInstallKinds(item)));
  left.appendChild(topLine);

  const subText = item.error ? item.error : item.summary;
  const subEl = el("span", "other-item-path", subText);
  if (item.error) subEl.classList.add("is-error");
  left.appendChild(subEl);
  row.appendChild(left);

  const chevron = el("button", "row-action-btn");
  chevron.type = "button";
  chevron.title = expanded ? "Hide details" : "Show details";
  chevron.setAttribute("aria-label", `Details for ${item.title}`);
  chevron.innerHTML = ICONS.chevronRight;
  row.appendChild(chevron);

  const toggle = () => {
    appState.expandedOtherId = expanded ? null : item.id;
    renderAccountList();
  };
  row.addEventListener("click", toggle);
  chevron.addEventListener("click", (ev) => {
    ev.stopPropagation();
    toggle();
  });
  wrap.appendChild(row);

  if (expanded) {
    const details = el("div", "account-details");
    const meta = el("div", "detail-meta");
    if (item.account) meta.appendChild(el("span", "", `Account / Auth: ${item.account}`));
    if (item.activeModel) meta.appendChild(el("span", "", `Model / Runtime: ${item.activeModel}`));
    if (item.configDir) meta.appendChild(el("span", "", `Config: ${item.configDir}`));
    meta.appendChild(el("span", "", item.capabilityNote));
    for (const inst of item.installations) {
      meta.appendChild(el("span", "", `${inst.name} (${inst.kind.toUpperCase()}): ${inst.path}`));
    }
    if (item.error) {
      meta.appendChild(el("span", "badge err", item.error));
    }
    if (inspecting) {
      const waitMsg = item.id === "cursor" ? "Checking cursor-agent status (~20s)…" : `Checking ${item.title} status…`;
      meta.appendChild(el("span", "badge", waitMsg));
    }
    details.appendChild(meta);

    if (item.configurable || item.inspectable || item.configDir) {
      const actions = el("div", "detail-actions");
      if (item.configurable) {
        const cfgBtn = el("button", "btn-primary", "Configure");
        cfgBtn.type = "button";
        cfgBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void openConfigureExternalModal(item);
        });
        actions.appendChild(cfgBtn);
      }
      if (item.inspectable) {
        const btnLabel = inspecting ? (item.id === "cursor" ? "Checking (~20s)…" : "Checking…") : "Check Status";
        const btn = el("button", "btn-secondary", btnLabel);
        btn.type = "button";
        btn.disabled = inspecting;
        btn.setAttribute("aria-busy", String(inspecting));
        btn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void triggerInspectExternal(item.id);
        });
        actions.appendChild(btn);
      }
      if (item.configDir) {
        const openBtn = el("button", "btn-secondary", "Open Folder");
        openBtn.type = "button";
        openBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void AISDesktopService.OpenExternalConfig(item.id, "", "dir").catch((err) => {
            showToast(err instanceof Error ? err.message : String(err), "error");
          });
        });
        actions.appendChild(openBtn);
      }
      if (item.id === "cursor") {
        for (const [act, label] of [
          ["login", "Login (Terminal)"],
          ["run", "Launch (Terminal)"],
          ["logout", "Logout (Terminal)"],
        ] as const) {
          const termBtn = el("button", "btn-secondary", label);
          termBtn.type = "button";
          termBtn.addEventListener("click", (ev) => {
            ev.stopPropagation();
            void AISDesktopService.LaunchTerminalAction("cursor", act, "").catch((err) => {
              showToast(err instanceof Error ? err.message : String(err), "error");
            });
          });
          actions.appendChild(termBtn);
        }
      }
      details.appendChild(actions);
    }
    wrap.appendChild(details);
  }
  return wrap;
}

function upsertExternalProvider(updated: ExternalProviderInfo): void {
  const list = [...(appState.inventory.external || [])];
  const idx = list.findIndex((x) => x.id === updated.id);
  if (idx >= 0) {
    list[idx] = updated;
  } else {
    list.push(updated);
  }
  appState.inventory.external = list;
}

async function triggerInspectExternal(id: string): Promise<void> {
  if (appState.inspectingOtherIds.has(id)) return;
  appState.inspectingOtherIds.add(id);
  appState.expandedOtherId = id;
  renderAccountList();
  try {
    const updated = await AISDesktopService.InspectExternalProvider(id);
    upsertExternalProvider(updated);
    if (updated.error) {
      showToast(`${updated.title}: ${updated.error}`, "error");
    } else {
      showToast(`${updated.title}: ${updated.account || updated.activeModel || "Status checked"}`, "success");
    }
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
  } finally {
    appState.inspectingOtherIds.delete(id);
    renderCompactView();
  }
}

async function openConfigureExternalModal(item: ExternalProviderInfo, profileName = ""): Promise<void> {
  let cfg: ExternalProviderConfig;
  try {
    cfg = await AISDesktopService.GetExternalProviderConfig(item.id, profileName);
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), "error");
    return;
  }

  openModal(`Configure ${item.title}`, (body) => {
    const form = el("form");
    form.style.display = "flex";
    form.style.flexDirection = "column";
    form.style.gap = "10px";

    const pathRow = el("div", "form-field");
    pathRow.appendChild(el("label", "form-label", "Config file"));
    const pathInline = el("div", "login-code-row");
    const pathEl = el("span", "form-hint", cfg.configFile);
    pathEl.style.flex = "1 1 auto";
    pathEl.style.wordBreak = "break-all";
    pathInline.appendChild(pathEl);
    const openFileBtn = el("button", "btn-secondary", "Open File");
    openFileBtn.type = "button";
    openFileBtn.addEventListener("click", () => {
      void AISDesktopService.OpenExternalConfig(item.id, profileName, "file").catch((err) => {
        showToast(err instanceof Error ? err.message : String(err), "error");
      });
    });
    pathInline.appendChild(openFileBtn);
    pathRow.appendChild(pathInline);
    form.appendChild(pathRow);

    const modelInput = rawTextInput(
      "form-input",
      item.id === "opencode" ? "e.g. anthropic/claude-sonnet-4" : "e.g. claude-sonnet-5"
    );
    modelInput.value = cfg.model || "";
    const modelField = el("div", "form-field");
    modelField.appendChild(el("label", "form-label", item.id === "opencode" ? "Default Model" : "Default Model ID"));
    modelField.appendChild(modelInput);
    form.appendChild(modelField);

    let smallModelInput: HTMLInputElement | null = null;
    let shareSel: HTMLSelectElement | null = null;
    let modeSel: HTMLSelectElement | null = null;
    let autoUpdateChk: HTMLInputElement | null = null;
    let vimChk: HTMLInputElement | null = null;
    let lineNumChk: HTMLInputElement | null = null;
    let notifChk: HTMLInputElement | null = null;
    let maxModeChk: HTMLInputElement | null = null;

    const addCheckbox = (label: string, checked: boolean): HTMLInputElement => {
      const row = el("label", "check-row");
      row.appendChild(el("span", "", label));
      const chk = document.createElement("input");
      chk.type = "checkbox";
      chk.checked = checked;
      row.appendChild(chk);
      form.appendChild(row);
      return chk;
    };

    if (item.id === "opencode") {
      smallModelInput = rawTextInput("form-input", "e.g. anthropic/claude-haiku-4-5");
      smallModelInput.value = cfg.smallModel || "";
      const smallField = el("div", "form-field");
      smallField.appendChild(el("label", "form-label", "Small Model (optional)"));
      smallField.appendChild(smallModelInput);
      form.appendChild(smallField);

      const shareField = el("div", "form-field");
      shareField.appendChild(el("label", "form-label", "Session Share"));
      shareSel = el("select", "form-select");
      for (const opt of [
        { value: "", label: "Default (unset)" },
        { value: "manual", label: "manual" },
        { value: "auto", label: "auto" },
        { value: "disabled", label: "disabled" },
      ]) {
        const o = document.createElement("option");
        o.value = opt.value;
        o.textContent = opt.label;
        if ((cfg.share || "") === opt.value) o.selected = true;
        shareSel.appendChild(o);
      }
      shareField.appendChild(shareSel);
      form.appendChild(shareField);

      autoUpdateChk = addCheckbox("Auto-update OpenCode", cfg.autoupdate);

      const cliRow = el("div", "detail-actions");
      for (const [act, label] of [
        ["auth-login", "Auth Login (Terminal)"],
        ["auth-switch", "Auth Switch (Terminal)"],
      ] as const) {
        const b = el("button", "btn-secondary", label);
        b.type = "button";
        b.addEventListener("click", () => {
          void AISDesktopService.LaunchTerminalAction("opencode", act, profileName).catch((err) => {
            showToast(err instanceof Error ? err.message : String(err), "error");
          });
        });
        cliRow.appendChild(b);
      }
      form.appendChild(cliRow);
    } else if (item.id === "cursor") {
      const modeField = el("div", "form-field");
      modeField.appendChild(el("label", "form-label", "Display Mode"));
      modeSel = el("select", "form-select");
      for (const opt of [
        { value: "", label: "Default (keep existing)" },
        { value: "default", label: "default" },
        { value: "zen", label: "zen" },
      ]) {
        const o = document.createElement("option");
        o.value = opt.value;
        o.textContent = opt.label;
        if ((cfg.mode || "") === opt.value) o.selected = true;
        modeSel.appendChild(o);
      }
      modeField.appendChild(modeSel);
      form.appendChild(modeField);

      maxModeChk = addCheckbox("Max Mode", cfg.maxMode);
      vimChk = addCheckbox("Vim keybindings", cfg.vimMode);
      lineNumChk = addCheckbox("Show line numbers", cfg.showLineNumbers);
      notifChk = addCheckbox("Notifications", cfg.notifications);
      const cliRow = el("div", "detail-actions");
      const loginBtn = el("button", "btn-secondary", "Login (Terminal)");
      loginBtn.type = "button";
      loginBtn.addEventListener("click", () => {
        void AISDesktopService.LaunchTerminalAction("cursor", "login", "").catch((err) => {
          showToast(err instanceof Error ? err.message : String(err), "error");
        });
      });
      cliRow.appendChild(loginBtn);
      form.appendChild(cliRow);
      form.appendChild(el("span", "form-hint", item.capabilityNote));
    }

    const errEl = el("div", "form-error");
    form.appendChild(errEl);

    const footer = el("div", "modal-footer");
    const cancelBtn = el("button", "btn-secondary", "Cancel");
    cancelBtn.type = "button";
    cancelBtn.addEventListener("click", closeModal);
    const saveBtn = el("button", "btn-primary", "Save");
    saveBtn.type = "submit";
    footer.appendChild(cancelBtn);
    footer.appendChild(saveBtn);
    form.appendChild(footer);

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      errEl.textContent = "";
      saveBtn.disabled = true;
      const next: ExternalProviderConfig = {
        ...cfg,
        model: modelInput.value.trim(),
        smallModel: smallModelInput ? smallModelInput.value.trim() : cfg.smallModel,
        share: shareSel ? shareSel.value : cfg.share,
        autoupdate: autoUpdateChk ? autoUpdateChk.checked : cfg.autoupdate,
        mode: modeSel ? modeSel.value : cfg.mode,
        maxMode: maxModeChk ? maxModeChk.checked : cfg.maxMode,
        vimMode: vimChk ? vimChk.checked : cfg.vimMode,
        showLineNumbers: lineNumChk ? lineNumChk.checked : cfg.showLineNumbers,
        notifications: notifChk ? notifChk.checked : cfg.notifications,
      };
      try {
        const updated = await AISDesktopService.SaveExternalProviderConfig(profileName, next);
        if (item.id === "cursor") {
          const cg = getGroup("cursor");
          if (cg?.default && updated.activeModel) {
            cg.default.source = updated.activeModel;
          }
        } else if (!profileName || profileName === "default") {
          upsertExternalProvider(updated);
        }
        closeModal();
        renderCompactView();
        showToast(`Saved ${item.title} config.`, "success");
      } catch (err) {
        errEl.textContent = err instanceof Error ? err.message : String(err);
        saveBtn.disabled = false;
      }
    });

    body.appendChild(form);
    modelInput.focus();
  });
}

function refreshSingleAccountNode(key: string): void {
  const existing = accountListEl.querySelector(`[data-usage-key="${CSS.escape(key)}"]`);
  if (!existing) return;
  const group = getGroup(appState.activeTab);
  if (!group) return;
  const all: AccountDTO[] = [...group.registered, ...(group.default ? [group.default] : []), ...group.unlinked];
  const acc = all.find((a) => usageCacheKey(a.provider, a.kind, a.name, a.dataDir) === key);
  if (!acc) return;
  const modelPref = appState.settings.selectedModelGroup?.[group.provider];
  const fresh = buildAccountRowElement(acc, modelPref);
  existing.replaceWith(fresh);
}

function refreshVisibleQuotaNodes(): void {
  if (appState.mode !== "compact" || appState.activeTab === "other") return;
  const nodes = accountListEl.querySelectorAll<HTMLElement>("[data-usage-key]");
  for (const node of nodes) {
    const key = node.dataset.usageKey;
    if (key) refreshSingleAccountNode(key);
  }
}

function renderFooter(): void {
  const total = appState.inventory.registeredCount;
  headerSubtitleEl.textContent = total === 1 ? "1 local profile" : `${total} local profiles`;

  if (appState.refreshing) {
    footerDotEl.className = "status-dot warning";
    footerUpdatedEl.textContent = "Updating quotas…";
    btnRefreshAll.classList.add("spinning");
    return;
  }
  btnRefreshAll.classList.remove("spinning");

  const entries = Object.values(appState.usage);
  const errorCount = entries.filter((e) => Boolean(e && e.error && e.error !== "unsupported")).length;

  if (appState.usageTime) {
    const stale = isStaleTimestamp(appState.usageTime);
    if (errorCount > 0) {
      footerDotEl.className = errorCount === entries.length ? "status-dot critical" : "status-dot warning";
      footerUpdatedEl.textContent = `Updated ${formatShortTime(appState.usageTime)} · ${errorCount} unavailable`;
    } else {
      footerDotEl.className = stale ? "status-dot warning" : "status-dot healthy";
      footerUpdatedEl.textContent = `Updated ${formatShortTime(appState.usageTime)}${stale ? " · stale" : ""}`;
    }
  } else {
    footerDotEl.className = "status-dot";
    footerUpdatedEl.textContent = "Cached local state";
  }
}

function renderCompactView(): void {
  compactViewEl.classList.remove("hidden");
  miniViewEl.classList.add("hidden");
  renderProviderTabs();
  renderModelSelector();
  renderAccountList();
  renderFooter();
}

function renderMiniView(): void {
  compactViewEl.classList.add("hidden");
  miniViewEl.classList.remove("hidden");
  miniListEl.innerHTML = "";

  const chosenProviders =
    appState.settings.miniProviders && appState.settings.miniProviders.length > 0
      ? appState.settings.miniProviders
      : ["agy", "codex"];

  // Include any chosen provider that has registered/default accounts, or fallback to first configured providers.
  const groups = chosenProviders
    .map((id) => getGroup(id))
    .filter((g): g is ProviderGroupDTO => Boolean(g && (g.registered.length > 0 || g.default || g.provider === "agy" || g.provider === "codex" || g.provider === "claude")));

  for (const g of groups) {
    const card = el("div", "mini-card");
    const modelPref = appState.settings.selectedModelGroup?.[g.provider];

    const activeName = appState.inventory.active?.[g.provider] || "";
    const activeAcc =
      g.registered.find((r) => r.name === activeName) ||
      g.default ||
      g.registered[0] ||
      null;

    const key = activeAcc ? usageCacheKey(activeAcc.provider, activeAcc.kind, activeAcc.name, activeAcc.dataDir) : "";
    const entry = key ? appState.usage[key] : undefined;
    const updating = appState.refreshing || (key ? appState.refreshingKeys.has(key) : false);
    const limitGroups = selectModelGroups(entry?.groups, modelPref);

    const top = el("div", "mini-top");
    top.appendChild(el("span", "", g.title));
    if (g.provider === "opencode" || g.provider === "cursor") {
      const tag = g.provider === "opencode" ? "XDG isolated" : "Keychain · plan";
      top.appendChild(el("span", "mini-model", tag));
    } else if (limitGroups.length === 1) {
      top.appendChild(el("span", "mini-model", shortGroupLabel(limitGroups[0].name)));
    } else if (limitGroups.length > 1) {
      top.appendChild(el("span", "mini-model", `${limitGroups.length} limits`));
    }
    card.appendChild(top);

    const accRow = el("div", "mini-account-row");
    const nameWrap = el("div", "mini-account-name");
    const dot = el("span", "status-dot");
    if (activeAcc) dot.classList.add(entry?.error ? "critical" : "healthy");
    nameWrap.appendChild(dot);
    nameWrap.appendChild(el("span", "", activeAcc ? activeAcc.displayName : "No profile"));
    if (activeAcc) appendAccountBadges(nameWrap, activeAcc);
    accRow.appendChild(nameWrap);

    const switchChoices: AccountDTO[] = [...g.registered, ...(g.default ? [g.default] : [])];
    const best = findBestSwitchCandidate(g.provider);
    if (best || switchChoices.length > 0) {
      const miniActions = el("div");
      miniActions.style.display = "inline-flex";
      miniActions.style.alignItems = "center";
      miniActions.style.gap = "4px";
      if (best) {
        const bestBtn = el("button", "mini-switch-btn", "Best");
        bestBtn.type = "button";
        bestBtn.title = `Switch to ${best.name === "default" ? "Original CLI" : best.name} (${Math.round(best.min5h * 100)}%)`;
        bestBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void triggerSwitchBest(g.provider);
        });
        miniActions.appendChild(bestBtn);
      }
      if (switchChoices.length > 0) {
        const swBtn = el("button", "mini-switch-btn");
        swBtn.type = "button";
        swBtn.appendChild(el("span", "", "Switch"));
        const ico = document.createElement("span");
        ico.innerHTML = ICONS.chevronDown;
        swBtn.appendChild(ico);
        swBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          appState.miniDropdownProvider = appState.miniDropdownProvider === g.provider ? null : g.provider;
          renderMiniView();
        });
        miniActions.appendChild(swBtn);
      }
      accRow.appendChild(miniActions);
    }
    card.appendChild(accRow);

    if (g.provider === "opencode" || g.provider === "cursor") {
      const note =
        g.provider === "opencode"
          ? "Isolated XDG profile"
          : activeAcc?.source
            ? `${activeAcc.source} · quota via /usage`
            : "Quota unavailable · run /usage";
      card.appendChild(el("div", "mini-label", note));
    } else if (limitGroups.length === 0) {
      const bars = el("div", "mini-bars-col");
      for (const label of ["5h", "Week"]) {
        const line = el("div", "mini-bar-line");
        line.appendChild(el("span", "mini-label", label));
        const track = el("div", "quota-track");
        const fill = el("div", "quota-fill");
        fill.style.width = "0%";
        track.appendChild(fill);
        line.appendChild(track);
        line.appendChild(el("span", "quota-pct", updating ? "…" : "—"));
        bars.appendChild(line);
      }
      card.appendChild(bars);
    } else {
      const bars = el("div", "mini-bars-col");
      for (const grp of limitGroups) {
        const b5h = findBucket(grp, "5h");
        const bWk = findBucket(grp, "weekly");
        const block = el("div", "mini-limit-block");
        if (limitGroups.length > 1) {
          const hdr = el("div", "mini-limit-header");
          hdr.appendChild(el("span", "", shortGroupLabel(grp.name)));
          block.appendChild(hdr);
        }
        const inline = el("div", "mini-bars-inline");
        const addInline = (label: string, val: number | null) => {
          const item = el("div", "mini-inline-item");
          item.appendChild(el("span", "mini-label", label));
          const track = el("div", "quota-track");
          const fill = el("div", "quota-fill");
          const tone = quotaTone(val);
          if (val !== null) {
            fill.classList.add(tone);
            fill.style.width = `${Math.max(0, Math.min(100, val * 100))}%`;
          }
          track.appendChild(fill);
          item.appendChild(track);
          const pct = el("span", "quota-pct", formatPct(val));
          if (val !== null) pct.classList.add(tone);
          item.appendChild(pct);
          inline.appendChild(item);
        };
        addInline("5h", b5h ? b5h.remainingFraction : null);
        addInline("Wk", bWk ? bWk.remainingFraction : null);
        block.appendChild(inline);
        bars.appendChild(block);
      }
      card.appendChild(bars);
    }

    if (appState.miniDropdownProvider === g.provider && switchChoices.length > 0) {
      const dd = el("div", "mini-dropdown");
      for (const opt of switchChoices) {
        const item = el("button", "mini-dropdown-item");
        item.type = "button";
        if (opt.active) item.classList.add("active");
        const itemLeft = el("span", "mini-dropdown-label");
        itemLeft.appendChild(el("span", "", `${opt.active ? "● " : ""}${opt.displayName}`));
        appendAccountBadges(itemLeft, opt);
        item.appendChild(itemLeft);
        const oq = getAccountQuota(opt, modelPref);
        const qText =
          g.provider === "opencode"
            ? ""
            : `${oq.fiveH !== null ? formatPct(oq.fiveH) : "—"} / ${oq.week !== null ? formatPct(oq.week) : "—"}`;
        item.appendChild(el("span", "mini-dropdown-quota", qText));
        item.addEventListener("click", () => void quickSwitch(opt.provider, opt.name));
        dd.appendChild(item);
      }
      card.appendChild(dd);
    }

    miniListEl.appendChild(card);
  }
}

function renderActiveView(): void {
  if (appState.mode === "mini") {
    renderMiniView();
  } else {
    renderCompactView();
  }
}

function renderAll(): void {
  document.body.setAttribute("data-mode", appState.mode);
  renderTitlebar();
  renderActiveView();
}

/* ---------- MODALS ---------- */
function closeModal(): void {
  if (activeModalCleanup) {
    activeModalCleanup();
    activeModalCleanup = null;
  }
  modalOverlayEl.classList.add("hidden");
  modalBodyEl.innerHTML = "";
}

function openModal(title: string, renderBody: (container: HTMLDivElement) => (() => void) | void): void {
  closeModal();
  modalTitleEl.textContent = title;
  const cleanup = renderBody(modalBodyEl);
  if (cleanup) activeModalCleanup = cleanup;
  modalOverlayEl.classList.remove("hidden");
}

function openAddOrLinkModal(opts: {
  provider: string;
  suggestedName: string;
  fromDir: string;
  relogin: boolean;
}): void {
  openModal(opts.relogin ? `Re-login ${opts.provider} / ${opts.suggestedName}` : "Add / Link Account", (body) => {
    const form = el("form");
    form.style.display = "flex";
    form.style.flexDirection = "column";
    form.style.gap = "10px";

    const provField = el("div", "form-field");
    provField.appendChild(el("label", "form-label", "Provider"));
    const provSel = el("select", "form-select");
    const provOptions = [
      { id: "agy", label: "Antigravity (agy)" },
      { id: "codex", label: "Codex" },
      { id: "claude", label: "Claude Code" },
      { id: "opencode", label: "OpenCode (opencode)" },
    ];
    if (getGroup("cursor") || opts.provider === "cursor") {
      provOptions.push({ id: "cursor", label: "Cursor (cursor)" });
    }
    for (const opt of provOptions) {
      const o = document.createElement("option");
      o.value = opt.id;
      o.textContent = opt.label;
      if (opt.id === opts.provider) o.selected = true;
      provSel.appendChild(o);
    }
    if (opts.relogin) provSel.disabled = true;
    provField.appendChild(provSel);
    form.appendChild(provField);

    // Unlinked quick-pick if not relogin
    const unlinkedField = el("div", "form-field");
    const unlinkedSel = el("select", "form-select");
    const populateUnlinked = () => {
      const g = getGroup(provSel.value);
      const items = g?.unlinked || [];
      if (opts.relogin || items.length === 0) {
        unlinkedField.classList.add("hidden");
        return;
      }
      unlinkedField.classList.remove("hidden");
      unlinkedSel.innerHTML = "";
      const newOpt = document.createElement("option");
      newOpt.value = "";
      newOpt.textContent = "Sign in new account (official OAuth)";
      unlinkedSel.appendChild(newOpt);
      for (const u of items) {
        const o = document.createElement("option");
        o.value = u.dataDir || "";
        o.dataset.name = u.name;
        o.textContent = `Link: ${u.name}${u.email ? ` · ${u.email}` : ""}`;
        if (opts.fromDir && u.dataDir === opts.fromDir) o.selected = true;
        unlinkedSel.appendChild(o);
      }
    };
    unlinkedField.appendChild(el("label", "form-label", "Method"));
    unlinkedField.appendChild(unlinkedSel);
    form.appendChild(unlinkedField);

    const nameField = el("div", "form-field");
    nameField.appendChild(el("label", "form-label", "Profile name"));
    const nameInput = rawTextInput("form-input", "e.g. work, google01");
    nameInput.value = opts.suggestedName;
    if (opts.relogin) nameInput.disabled = true;
    const nameHintEl = el("span", "form-hint", "1–48 lowercase letters, numbers, - or _; 'default' reserved.");
    nameField.appendChild(nameInput);
    nameField.appendChild(nameHintEl);
    form.appendChild(nameField);

    const fromField = el("div", "form-field");
    fromField.appendChild(el("label", "form-label", "Existing directory (--from, optional)"));
    const fromInput = rawTextInput("form-input", "Optional absolute path or ~/.codex-alt");
    fromInput.value = opts.fromDir;
    if (opts.relogin) fromField.classList.add("hidden");
    fromField.appendChild(fromInput);
    form.appendChild(fromField);

    const statusEl = el("div", "form-hint");
    const errEl = el("div", "form-error");
    const promptBox = el("div", "login-prompt-box hidden");
    const urlRow = el("div", "login-url-row hidden");
    const openUrlBtn = el("button", "btn-secondary", "Open Sign-in Page");
    openUrlBtn.type = "button";
    const copyUrlBtn = el("button", "btn-secondary", "Copy Link");
    copyUrlBtn.type = "button";
    let latestAuthUrl = "";
    let copyResetTimer: number | undefined;
    openUrlBtn.addEventListener("click", () => {
      if (latestAuthUrl) {
        void AISDesktopService.OpenExternalURL(latestAuthUrl).catch((err) => {
          errEl.textContent = err instanceof Error ? err.message : String(err);
        });
      }
    });
    copyUrlBtn.addEventListener("click", () => {
      if (!latestAuthUrl) return;
      void copyTextToClipboard(latestAuthUrl)
        .then(() => {
          window.clearTimeout(copyResetTimer);
          copyUrlBtn.textContent = "Copied!";
          showToast("Sign-in link copied to clipboard.", "success");
          copyResetTimer = window.setTimeout(() => {
            copyUrlBtn.textContent = "Copy Link";
          }, 1500);
        })
        .catch((err) => {
          errEl.textContent = err instanceof Error ? err.message : String(err);
        });
    });
    urlRow.appendChild(openUrlBtn);
    urlRow.appendChild(copyUrlBtn);
    const codeRow = el("div", "login-code-row hidden");
    const codeInput = rawTextInput("form-input", "Paste authorization code or callback URL");
    const submitCodeBtn = el("button", "btn-primary", "Submit");
    submitCodeBtn.type = "button";
    const sendCode = async () => {
      const val = codeInput.value.trim();
      if (!val) {
        errEl.textContent = "Paste the authorization code or callback URL from the browser.";
        return;
      }
      errEl.textContent = "";
      submitCodeBtn.disabled = true;
      try {
        await AISDesktopService.SubmitLoginInput(val);
        codeInput.value = "";
        statusEl.textContent = "Verifying authorization code…";
      } catch (err) {
        errEl.textContent = err instanceof Error ? err.message : String(err);
        submitCodeBtn.disabled = false;
      }
    };
    submitCodeBtn.addEventListener("click", () => void sendCode());
    codeInput.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter") {
        ev.preventDefault();
        void sendCode();
      }
    });
    codeRow.appendChild(codeInput);
    codeRow.appendChild(submitCodeBtn);
    promptBox.appendChild(urlRow);
    promptBox.appendChild(codeRow);

    form.appendChild(statusEl);
    form.appendChild(promptBox);
    form.appendChild(errEl);

    const footer = el("div", "modal-footer");
    const cancelBtn = el("button", "btn-secondary", "Cancel");
    cancelBtn.type = "button";
    const submitBtn = el("button", "btn-primary", opts.relogin ? "Re-authenticate" : "Continue");
    submitBtn.type = "submit";
    footer.appendChild(cancelBtn);
    footer.appendChild(submitBtn);
    form.appendChild(footer);

    const syncProviderFormState = () => {
      const p = provSel.value;
      const isCursor = p === "cursor";
      fromField.classList.toggle("hidden", opts.relogin || p === "opencode" || p === "claude" || isCursor);
      if (isCursor) {
        nameInput.value = "default";
        nameInput.disabled = true;
        nameHintEl.textContent = "Cursor on macOS stores OAuth in shared Keychain; only default account re-login is supported.";
        submitBtn.textContent = "Re-authenticate";
      } else {
        if (!opts.relogin) {
          if (nameInput.value === "default") nameInput.value = "";
          nameInput.disabled = false;
        }
        nameHintEl.textContent = "1–48 lowercase letters, numbers, - or _; 'default' reserved.";
        submitBtn.textContent = opts.relogin ? "Re-authenticate" : "Continue";
      }
    };
    populateUnlinked();
    syncProviderFormState();
    provSel.addEventListener("change", () => {
      fromInput.value = "";
      populateUnlinked();
      syncProviderFormState();
    });
    unlinkedSel.addEventListener("change", () => {
      const selOpt = unlinkedSel.selectedOptions[0];
      fromInput.value = unlinkedSel.value;
      if (selOpt?.dataset.name && !nameInput.value) {
        nameInput.value = selOpt.dataset.name;
      }
    });

    const unsub = Events.On("ais:login-status", (ev) => {
      const data = ev.data as LoginStatusEvent;
      if (!data) return;
      if (data.state === "started") {
        statusEl.textContent = data.message || "Waiting for official CLI login…";
        errEl.textContent = "";
        latestAuthUrl = "";
        window.clearTimeout(copyResetTimer);
        copyUrlBtn.textContent = "Copy Link";
        promptBox.classList.add("hidden");
        urlRow.classList.add("hidden");
        codeRow.classList.add("hidden");
        submitBtn.disabled = true;
      } else if (data.state === "prompt") {
        statusEl.textContent = data.message || "Complete sign-in in browser.";
        errEl.textContent = "";
        promptBox.classList.remove("hidden");
        if (data.authUrl) {
          latestAuthUrl = data.authUrl;
          urlRow.classList.remove("hidden");
        }
        if (data.needsInput) {
          codeRow.classList.remove("hidden");
          submitCodeBtn.disabled = false;
          codeInput.focus();
        }
      } else if (data.state === "success") {
        showToast(data.message || "Account saved.", "success");
        closeModal();
      } else if (data.state === "cancelled") {
        statusEl.textContent = "";
        errEl.textContent = data.message || "Cancelled.";
        promptBox.classList.add("hidden");
        submitBtn.disabled = false;
      } else if (data.state === "error") {
        statusEl.textContent = "";
        errEl.textContent = data.message || "Authentication failed.";
        promptBox.classList.add("hidden");
        submitBtn.disabled = false;
      }
    });

    cancelBtn.addEventListener("click", () => {
      if (submitBtn.disabled) {
        void AISDesktopService.CancelLogin();
      } else {
        closeModal();
      }
    });

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const isCursor = provSel.value === "cursor";
      const name = isCursor ? "default" : nameInput.value.trim();
      if (!isCursor && !opts.relogin && !isValidProfileName(name)) {
        errEl.textContent = "Invalid profile name. Use lowercase letters, numbers, - or _ (not 'default').";
        return;
      }
      errEl.textContent = "";
      submitBtn.disabled = true;
      try {
        await AISDesktopService.StartAddOrLogin(provSel.value, name, opts.relogin || isCursor, fromInput.value.trim());
      } catch (err) {
        errEl.textContent = err instanceof Error ? err.message : String(err);
        submitBtn.disabled = false;
      }
    });

    body.appendChild(form);
    if (!opts.relogin) nameInput.focus();

    return () => {
      window.clearTimeout(copyResetTimer);
      unsub();
    };
  });
}

function isDefaultAccount(acc: AccountDTO): boolean {
  return acc.kind === ACCOUNT_KIND_DEFAULT || Boolean(acc.isDefaultDir);
}

function appendAccountBadges(parent: HTMLElement, acc: AccountDTO): void {
  if (isDefaultAccount(acc)) {
    parent.appendChild(el("span", "badge default-badge", "default"));
  } else if (acc.kind === ACCOUNT_KIND_UNLINKED) {
    parent.appendChild(el("span", "badge default-badge", "unlinked"));
  }
  if (acc.tag) {
    parent.appendChild(el("span", "badge tag-badge", acc.tag));
  }
}

function matchesAccountQuery(acc: AccountDTO, query: string): boolean {
  if (!query) return true;
  if (acc.displayName.toLowerCase().includes(query)) return true;
  if ((acc.email || "").toLowerCase().includes(query)) return true;
  if ((acc.tag || "").toLowerCase().includes(query)) return true;
  if ((acc.note || "").toLowerCase().includes(query)) return true;
  return isDefaultAccount(acc) && "default".includes(query);
}

function rawTextInput(className: string, placeholder = ""): HTMLInputElement {
  const input = el("input", className);
  input.type = "text";
  if (placeholder) input.placeholder = placeholder;
  input.autocomplete = "off";
  input.autocapitalize = "off";
  input.spellcheck = false;
  input.setAttribute("autocorrect", "off");
  input.setAttribute("data-form-type", "other");
  return input;
}

async function copyTextToClipboard(text: string): Promise<void> {
  try {
    await Clipboard.SetText(text);
    return;
  } catch {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return;
    }
    throw new Error("Could not access system clipboard.");
  }
}

function openRenameModal(acc: AccountDTO): void {
  openModal(`Rename ${acc.provider} / ${acc.name}`, (body) => {
    const form = el("form");
    form.style.display = "flex";
    form.style.flexDirection = "column";
    form.style.gap = "10px";

    const field = el("div", "form-field");
    field.appendChild(el("label", "form-label", "New profile name"));
    const input = rawTextInput("form-input");
    input.value = acc.name;
    field.appendChild(input);
    form.appendChild(field);

    const errEl = el("div", "form-error");
    form.appendChild(errEl);

    const footer = el("div", "modal-footer");
    const cancelBtn = el("button", "btn-secondary", "Cancel");
    cancelBtn.type = "button";
    cancelBtn.addEventListener("click", closeModal);
    const saveBtn = el("button", "btn-primary", "Rename");
    saveBtn.type = "submit";
    footer.appendChild(cancelBtn);
    footer.appendChild(saveBtn);
    form.appendChild(footer);

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const next = input.value.trim();
      if (!isValidProfileName(next) || next === acc.name) {
        errEl.textContent = "Enter a different valid profile name.";
        return;
      }
      saveBtn.disabled = true;
      try {
        appState.inventory = await AISDesktopService.RenameAccount(acc.provider, acc.name, next);
        appState.expandedKey = null;
        closeModal();
        renderAll();
        showToast(`Renamed to ${next}`, "success");
      } catch (err) {
        errEl.textContent = err instanceof Error ? err.message : String(err);
        saveBtn.disabled = false;
      }
    });

    body.appendChild(form);
    input.focus();
    input.select();
  });
}

function openRemoveModal(acc: AccountDTO): void {
  openModal(`Remove ${acc.provider} / ${acc.name}?`, (body) => {
    body.appendChild(
      el(
        "p",
        "form-hint",
        "Removing unregisters this profile from AIS only. Native credentials and running CLI sessions remain intact."
      )
    );
    const errEl = el("div", "form-error");
    body.appendChild(errEl);

    const footer = el("div", "modal-footer");
    const cancelBtn = el("button", "btn-secondary", "Cancel");
    cancelBtn.type = "button";
    cancelBtn.addEventListener("click", closeModal);
    const rmBtn = el("button", "btn-danger", "Remove profile");
    rmBtn.type = "button";
    rmBtn.addEventListener("click", async () => {
      rmBtn.disabled = true;
      try {
        appState.inventory = await AISDesktopService.RemoveAccount(acc.provider, acc.name);
        appState.expandedKey = null;
        closeModal();
        renderAll();
        showToast(`Removed ${acc.name} from AIS`, "normal");
      } catch (err) {
        errEl.textContent = err instanceof Error ? err.message : String(err);
        rmBtn.disabled = false;
      }
    });
    footer.appendChild(cancelBtn);
    footer.appendChild(rmBtn);
    body.appendChild(footer);
  });
}

function openSettingsModal(initialTab: "general" | "diagnostics" | "about" = "general"): void {
  openModal("AIS Settings", (body) => {
    let tab = initialTab;
    const tabsBar = el("div", "seg-tabs");
    const content = el("div");
    content.style.display = "flex";
    content.style.flexDirection = "column";
    content.style.gap = "10px";

    const renderTab = () => {
      tabsBar.innerHTML = "";
      for (const item of [
        { id: "general", label: "General" },
        { id: "diagnostics", label: "Diagnostics" },
        { id: "about", label: "About" },
      ] as const) {
        const b = el("button", "seg-tab", item.label);
        b.type = "button";
        if (tab === item.id) b.classList.add("active");
        b.addEventListener("click", () => {
          tab = item.id;
          renderTab();
        });
        tabsBar.appendChild(b);
      }

      content.innerHTML = "";
      if (tab === "general") {
        const draft: DesktopSettings = {
          ...appState.settings,
          selectedModelGroup: { ...appState.settings.selectedModelGroup },
          miniProviders: [...(appState.settings.miniProviders || ["agy", "codex"])],
        };

        const addSelect = (
          label: string,
          value: string,
          opts: Array<[string, string]>,
          onChange: (v: string) => void
        ) => {
          const row = el("div", "check-row");
          row.appendChild(el("span", "", label));
          const sel = el("select", "form-select");
          for (const [k, text] of opts) {
            const o = document.createElement("option");
            o.value = k;
            o.textContent = text;
            if (k === value) o.selected = true;
            sel.appendChild(o);
          }
          sel.addEventListener("change", () => onChange(sel.value));
          row.appendChild(sel);
          content.appendChild(row);
        };

        const addCheck = (label: string, checked: boolean, onChange: (v: boolean) => void) => {
          const row = el("label", "check-row");
          row.appendChild(el("span", "", label));
          const chk = document.createElement("input");
          chk.type = "checkbox";
          chk.checked = checked;
          chk.addEventListener("change", () => onChange(chk.checked));
          row.appendChild(chk);
          content.appendChild(row);
        };

        addSelect(
          "Theme",
          draft.theme,
          [
            ["system", "System"],
            ["dark", "Dark"],
            ["light", "Light"],
          ],
          (v) => {
            draft.theme = v;
            void saveSettings(draft);
          }
        );

        addSelect(
          "Default mode",
          draft.defaultMode,
          [
            ["compact", "Expanded (420×480)"],
            ["mini", "Mini Widget (300×195)"],
          ],
          (v) => {
            draft.defaultMode = v;
            void saveSettings(draft);
          }
        );

        addSelect(
          "Usage refresh",
          draft.refreshPolicy,
          [
            ["manual", "Manual only"],
            ["on_launch", "On launch"],
            ["3m", "Every 3 min"],
            ["5m", "Every 5 min"],
            ["15m", "Every 15 min"],
            ["30m", "Every 30 min"],
          ],
          (v) => {
            draft.refreshPolicy = v;
            void saveSettings(draft);
          }
        );

        addCheck("Always on top", draft.alwaysOnTop, (v) => {
          draft.alwaysOnTop = v;
          void saveSettings(draft);
        });
        addCheck("Remember window size", draft.rememberSize, (v) => {
          draft.rememberSize = v;
          void saveSettings(draft);
        });
        addCheck("Remember window position", draft.rememberPosition, (v) => {
          draft.rememberPosition = v;
          void saveSettings(draft);
        });
        addCheck("Show emails in list", draft.showEmail, (v) => {
          draft.showEmail = v;
          void saveSettings(draft);
        });

        const isMac = platformKey() === "darwin";
        let bgCheckbox: HTMLInputElement | null = null;
        let bgHint: HTMLSpanElement | null = null;

        const syncBgState = () => {
          if (!bgCheckbox) return;
          const needsTray = !isMac && !draft.showInMenuBar;
          bgCheckbox.disabled = needsTray;
          if (bgHint) {
            bgHint.textContent = needsTray
              ? "Enable system tray icon to run in background when closed."
              : "Pressing X hides the window instead of quitting.";
          }
        };

        addCheck(isMac ? "Show in top bar" : "Show in system tray", draft.showInMenuBar, (v) => {
          draft.showInMenuBar = v;
          syncBgState();
          void saveSettings(draft);
        });

        if (isMac) {
          addCheck("Show quota % in top bar", draft.showTrayQuota, (v) => {
            draft.showTrayQuota = v;
            void saveSettings(draft);
          });
        }

        addCheck("Low-quota & reset alerts", draft.quotaAlerts, (v) => {
          draft.quotaAlerts = v;
          void saveSettings(draft);
        });

        addSelect(
          "Low-quota threshold",
          String(draft.lowQuotaThreshold || 20),
          [
            ["5", "5%"],
            ["10", "10%"],
            ["20", "20%"],
            ["30", "30%"],
          ],
          (v) => {
            draft.lowQuotaThreshold = Number(v) || 20;
            void saveSettings(draft);
          }
        );

        addSelect(
          "Global shortcut",
          draft.globalHotkey || "",
          [
            ["", "Off"],
            ["CmdOrCtrl+Shift+A", isMac ? "⌘⇧A" : "Ctrl+Shift+A"],
            ["Alt+Space", isMac ? "⌥Space" : "Alt+Space"],
            ["CmdOrCtrl+Option+A", isMac ? "⌘⌥A" : "Ctrl+Alt+A"],
            ["Ctrl+Shift+A", "Ctrl+Shift+A"],
          ],
          (v) => {
            draft.globalHotkey = v;
            void saveSettings(draft);
          }
        );

        addCheck("Launch at login", draft.launchAtLogin, (v) => {
          draft.launchAtLogin = v;
          void saveSettings(draft);
        });

        const bgRow = el("label", "check-row");
        bgRow.appendChild(el("span", "", "Keep running in background on close"));
        bgCheckbox = document.createElement("input");
        bgCheckbox.type = "checkbox";
        bgCheckbox.checked = draft.runInBackground;
        bgCheckbox.addEventListener("change", () => {
          if (!bgCheckbox) return;
          draft.runInBackground = bgCheckbox.checked;
          void saveSettings(draft);
        });
        bgRow.appendChild(bgCheckbox);
        content.appendChild(bgRow);

        bgHint = el("span", "form-hint");
        bgHint.style.marginTop = "-6px";
        content.appendChild(bgHint);
        syncBgState();

        const miniRow = el("div", "form-field");
        miniRow.appendChild(el("span", "form-label", "Mini Mode providers"));
        const miniChecks = el("div");
        miniChecks.style.display = "flex";
        miniChecks.style.gap = "12px";
        for (const [id, label] of [
          ["agy", "Antigravity"],
          ["codex", "Codex"],
          ["claude", "Claude"],
          ["opencode", "OpenCode"],
        ]) {
          const lbl = el("label");
          lbl.style.display = "inline-flex";
          lbl.style.alignItems = "center";
          lbl.style.gap = "4px";
          const cb = document.createElement("input");
          cb.type = "checkbox";
          cb.checked = draft.miniProviders.includes(id);
          cb.addEventListener("change", () => {
            if (cb.checked) {
              if (!draft.miniProviders.includes(id)) draft.miniProviders.push(id);
            } else {
              draft.miniProviders = draft.miniProviders.filter((x) => x !== id);
            }
            if (draft.miniProviders.length === 0) {
              cb.checked = true;
              draft.miniProviders = [id];
            }
            void saveSettings(draft);
          });
          lbl.appendChild(cb);
          lbl.appendChild(el("span", "", label));
          miniChecks.appendChild(lbl);
        }
        miniRow.appendChild(miniChecks);
        content.appendChild(miniRow);

        const quitRow = el("div", "modal-footer");
        quitRow.style.borderTop = "1px solid var(--border)";
        quitRow.style.paddingTop = "10px";
        quitRow.style.marginTop = "2px";
        const quitBtn = el("button", "btn-danger", "Quit AIS");
        quitBtn.type = "button";
        quitBtn.addEventListener("click", () => void AISDesktopService.CloseApp());
        quitRow.appendChild(quitBtn);
        content.appendChild(quitRow);
      } else if (tab === "diagnostics") {
        const controls = el("div");
        controls.style.display = "flex";
        controls.style.gap = "8px";
        const btnOffline = el("button", "btn-secondary", "Offline Check");
        btnOffline.type = "button";
        const btnAuth = el("button", "btn-primary", "Check Native Auth");
        btnAuth.type = "button";
        controls.appendChild(btnOffline);
        controls.appendChild(btnAuth);
        content.appendChild(controls);

        const logBox = el("div", "diag-log");
        logBox.appendChild(el("div", "diag-line INFO", "Running offline diagnostics…"));
        content.appendChild(logBox);

        const runDiag = async (auth: boolean) => {
          btnOffline.disabled = true;
          btnAuth.disabled = true;
          logBox.innerHTML = "";
          logBox.appendChild(el("div", "diag-line INFO", auth ? "Checking native CLI auth status…" : "Checking local state…"));
          try {
            const rep: DoctorReport = await AISDesktopService.RunDoctor(auth);
            logBox.innerHTML = "";
            logBox.appendChild(el("div", "diag-line INFO", `AIS ${rep.version} — ${rep.platform}`));
            for (const line of rep.lines) {
              logBox.appendChild(el("div", `diag-line ${line.level}`, `${line.level} ${line.message}`));
            }
            logBox.appendChild(
              el(
                "div",
                `diag-line ${rep.problems > 0 ? "FAIL" : "OK"}`,
                rep.problems > 0 ? `${rep.problems} issue(s) found` : "No issues found"
              )
            );
          } catch (err) {
            logBox.innerHTML = "";
            logBox.appendChild(el("div", "diag-line FAIL", err instanceof Error ? err.message : String(err)));
          } finally {
            btnOffline.disabled = false;
            btnAuth.disabled = false;
          }
        };

        btnOffline.addEventListener("click", () => void runDiag(false));
        btnAuth.addEventListener("click", () => void runDiag(true));

        const gcBox = el("div", "form-field");
        const gcSummary = el("span", "form-hint", "Checking retained profile roots…");
        const gcRow = el("div");
        gcRow.style.display = "flex";
        gcRow.style.alignItems = "center";
        gcRow.style.justifyContent = "space-between";
        gcRow.style.gap = "8px";
        const logoutLbl = el("label");
        logoutLbl.style.display = "inline-flex";
        logoutLbl.style.alignItems = "center";
        logoutLbl.style.gap = "6px";
        logoutLbl.style.fontSize = "11px";
        const logoutChk = document.createElement("input");
        logoutChk.type = "checkbox";
        logoutLbl.appendChild(logoutChk);
        logoutLbl.appendChild(el("span", "form-hint", "Run native logout first (managed only)"));
        const btnClean = el("button", "btn-danger", "Clean Retained");
        btnClean.type = "button";
        btnClean.disabled = true;
        gcRow.appendChild(logoutLbl);
        gcRow.appendChild(btnClean);
        gcBox.appendChild(gcSummary);
        gcBox.appendChild(gcRow);
        content.appendChild(gcBox);

        let confirmClean = false;
        const loadRetained = async () => {
          confirmClean = false;
          btnClean.textContent = "Clean Retained";
          try {
            const gc: GCReport = await AISDesktopService.GetRetainedRoots();
            if (gc.totalCount === 0) {
              gcSummary.textContent = "Retained roots: 0 (nothing to clean)";
              btnClean.disabled = true;
            } else {
              gcSummary.textContent = `Retained roots: ${gc.totalCount} (${formatBytes(gc.totalBytes)})`;
              btnClean.disabled = false;
            }
          } catch (err) {
            gcSummary.textContent = err instanceof Error ? err.message : String(err);
            btnClean.disabled = true;
          }
        };

        btnClean.addEventListener("click", async () => {
          if (!confirmClean) {
            confirmClean = true;
            btnClean.textContent = "Confirm Delete";
            return;
          }
          btnClean.disabled = true;
          try {
            const res: GCReport = await AISDesktopService.CleanRetainedRoots(logoutChk.checked);
            if (res.errors && res.errors.length > 0) {
              showToast(`Cleaned ${res.deletedCount}/${res.totalCount}; ${res.errors[0]}`, "error");
            } else {
              showToast(`Cleaned ${res.deletedCount} root(s), freed ${formatBytes(res.freedBytes)}`, "success");
            }
          } catch (err) {
            showToast(err instanceof Error ? err.message : String(err), "error");
          } finally {
            await loadRetained();
            void runDiag(false);
          }
        });

        void runDiag(false);
        void loadRetained();
      } else {
        content.appendChild(el("strong", "", `AIS Desktop ${appState.version}`));
        content.appendChild(el("span", "form-hint", `Platform: ${appState.platform}`));
        content.appendChild(
          el(
            "p",
            "form-hint",
            "Local-first AI account manager sharing the Go Core with AIS CLI. Zero telemetry, zero external AIS servers, zero credential storage in UI."
          )
        );
      }
    };

    body.appendChild(tabsBar);
    body.appendChild(content);
    renderTab();
  });
}

/* ---------- WIRE EVENTS & STARTUP ---------- */
function bindEvents(): void {
  btnSearchToggle.innerHTML = ICONS.search;
  btnRefreshAll.innerHTML = ICONS.refresh;
  btnSettings.innerHTML = ICONS.settings;
  modalCloseBtn.innerHTML = ICONS.close;
  const caret = document.getElementById("model-select-caret");
  if (caret) caret.innerHTML = ICONS.chevronDown;

  btnSwitchBest.addEventListener("click", () => {
    void triggerSwitchBest(appState.activeTab);
  });

  btnSearchToggle.addEventListener("click", () => {
    appState.searchOpen = !appState.searchOpen;
    searchBarEl.classList.toggle("hidden", !appState.searchOpen);
    if (appState.searchOpen) {
      searchInputEl.focus();
    } else {
      appState.searchQuery = "";
      searchInputEl.value = "";
      renderAccountList();
    }
  });

  searchInputEl.addEventListener("input", () => {
    appState.searchQuery = searchInputEl.value;
    renderAccountList();
  });

  sortSelectEl.addEventListener("change", () => {
    appState.settings.sortBy = sortSelectEl.value;
    void AISDesktopService.SaveSettings(appState.settings).catch(() => {});
    renderAccountList();
  });

  modelSelectEl.addEventListener("change", () => {
    if (!appState.settings.selectedModelGroup) appState.settings.selectedModelGroup = {};
    appState.settings.selectedModelGroup[appState.activeTab] = modelSelectEl.value;
    void AISDesktopService.SaveSettings(appState.settings).catch(() => {});
    renderAccountList();
  });

  btnRefreshAll.addEventListener("click", () => void triggerRefreshAll());
  btnOpenAdd.addEventListener("click", () =>
    openAddOrLinkModal({
      provider: appState.activeTab === "other" ? "agy" : appState.activeTab,
      suggestedName: "",
      fromDir: "",
      relogin: false,
    })
  );
  btnManage.addEventListener("click", () => openSettingsModal("diagnostics"));
  btnSettings.addEventListener("click", () => openSettingsModal("general"));
  modalCloseBtn.addEventListener("click", closeModal);
  modalOverlayEl.addEventListener("click", (e) => {
    if (e.target === modalOverlayEl) closeModal();
  });

  mediaDark.addEventListener("change", () => {
    if (appState.settings.theme === "system") applyTheme();
  });

  window.addEventListener("click", () => {
    if (appState.miniDropdownProvider) {
      appState.miniDropdownProvider = null;
      if (appState.mode === "mini") renderMiniView();
    }
  });

  window.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      if (!modalOverlayEl.classList.contains("hidden")) {
        closeModal();
      } else if (appState.miniDropdownProvider) {
        appState.miniDropdownProvider = null;
        renderMiniView();
      } else if (appState.searchOpen) {
        appState.searchOpen = false;
        appState.searchQuery = "";
        searchInputEl.value = "";
        searchBarEl.classList.add("hidden");
        renderAccountList();
      }
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "r") {
      e.preventDefault();
      void triggerRefreshAll();
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "m") {
      e.preventDefault();
      void setWindowMode(appState.mode === "mini" ? "compact" : "mini");
      return;
    }
    if (
      appState.mode === "compact" &&
      modalOverlayEl.classList.contains("hidden") &&
      ((e.key === "/" && document.activeElement?.tagName !== "INPUT") ||
        ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f"))
    ) {
      e.preventDefault();
      appState.searchOpen = true;
      searchBarEl.classList.remove("hidden");
      searchInputEl.focus();
    }
  });

  Events.On("ais:state-changed", async () => {
    try {
      appState.inventory = await AISDesktopService.GetState();
      renderAll();
    } catch {
      // Ignore transient read error.
    }
  });

  Events.On("ais:usage-update", (ev) => {
    const payload = ev.data as UsageUpdateEvent;
    if (!payload?.entry?.key) return;
    appState.usage[payload.entry.key] = payload.entry;
    if (appState.mode === "compact") {
      renderModelSelector();
      refreshSingleAccountNode(payload.entry.key);
      if (appState.expandedKey === payload.entry.key) {
        renderAccountList();
      }
    } else {
      renderMiniView();
    }
  });

  Events.On("ais:usage-done", (ev) => {
    const payload = ev.data as UsageDoneEvent;
    appState.refreshing = false;
    if (payload?.updatedAt) appState.usageTime = payload.updatedAt;
    renderTitlebar();
    renderFooter();
    if (appState.mode === "compact") {
      renderModelSelector();
      refreshVisibleQuotaNodes();
    } else {
      renderMiniView();
    }
  });

  Events.On("ais:window-mode", (ev) => {
    const m = ev.data === "mini" ? "mini" : "compact";
    if (appState.mode !== m) {
      appState.mode = m;
      renderAll();
    }
  });

  Events.On("ais:settings-changed", (ev) => {
    const next = ev.data as DesktopSettings;
    if (!next) return;
    appState.settings = next;
    applyTheme();
    applyRefreshTimer();
    renderTitlebar();
  });
}

async function init(): Promise<void> {
  const boot = await AISDesktopService.GetBootstrap();
  appState = createInitialState(boot);
  sortSelectEl.value = appState.settings.sortBy || "name";
  applyTheme();
  bindEvents();
  renderAll();
  applyRefreshTimer();

  if (appState.settings.refreshPolicy !== "manual" && !appState.refreshing) {
    // Non-blocking background refresh after initial local paint.
    window.setTimeout(() => void triggerRefreshAll(), 60);
  }
}

void init();
