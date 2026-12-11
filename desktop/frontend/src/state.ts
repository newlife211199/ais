import type {
  AccountDTO,
  BootstrapPayload,
  InventoryPayload,
  ProviderGroupDTO,
  UsageEntryDTO,
} from "../bindings/ais-desktop/models.js";
import type { DesktopSettings, QuotaBucket, QuotaGroup } from "../bindings/ais/core/models.js";

export type ProviderTab = "agy" | "codex" | "claude" | "opencode" | "cursor" | "other";

export const ACCOUNT_KIND_REGISTERED = 0;
export const ACCOUNT_KIND_DEFAULT = 1;
export const ACCOUNT_KIND_UNLINKED = 2;

export const PROFILE_NAME_RE = /^[a-z0-9][a-z0-9_-]{0,47}$/;

export function isValidProfileName(name: string): boolean {
  return name !== "default" && PROFILE_NAME_RE.test(name);
}

export function usageCacheKey(provider: string, kind: number, name: string, dataDir = ""): string {
  if (kind === ACCOUNT_KIND_UNLINKED) {
    return `${provider}:unlinked:${dataDir}`;
  }
  if (kind === ACCOUNT_KIND_DEFAULT) {
    return `${provider}:default`;
  }
  return `${provider}:reg:${name}`;
}

export function quotaTone(fraction: number | null | undefined): "healthy" | "warning" | "critical" | "unknown" {
  if (fraction === null || fraction === undefined || Number.isNaN(fraction)) {
    return "unknown";
  }
  if (fraction >= 0.5) return "healthy";
  if (fraction >= 0.2) return "warning";
  return "critical";
}

export function formatPct(fraction: number | null | undefined): string {
  if (fraction === null || fraction === undefined || Number.isNaN(fraction)) {
    return "—";
  }
  return `${(fraction * 100).toFixed(1)}%`;
}

export function formatShortTime(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
}

export function formatResetLabel(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  if (sameDay) {
    return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
  }
  return (
    d.toLocaleDateString([], { month: "2-digit", day: "2-digit" }) +
    " " +
    d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false })
  );
}

export function isStaleTimestamp(iso?: string, maxAgeMs = 15 * 60 * 1000): boolean {
  if (!iso) return false;
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return false;
  return Date.now() - t > maxAgeMs;
}

export function shortGroupLabel(name: string): string {
  if (name === "Gemini Models") return "Gemini";
  if (name === "Claude and GPT models") return "Claude / GPT";
  return name;
}

export function findBucket(group: QuotaGroup | undefined, windowName: string): QuotaBucket | undefined {
  if (!group || !group.buckets) return undefined;
  return group.buckets.find((b) => b.window === windowName);
}

export const ALL_LIMITS_KEY = "__all__";

export function selectModelGroup(groups: QuotaGroup[] | undefined, preferred: string | undefined): QuotaGroup | undefined {
  if (!groups || groups.length === 0) return undefined;
  if (preferred && preferred !== ALL_LIMITS_KEY) {
    const exact = groups.find((g) => g.name === preferred);
    if (exact) return exact;
  }
  return groups[0];
}

export function selectModelGroups(groups: QuotaGroup[] | undefined, preferred: string | undefined): QuotaGroup[] {
  if (!groups || groups.length === 0) return [];
  if (preferred && preferred !== ALL_LIMITS_KEY) {
    const exact = groups.find((g) => g.name === preferred);
    if (exact) return [exact];
  }
  return groups;
}

export function visibleUnlinkedAccounts(group: ProviderGroupDTO): AccountDTO[] {
  const knownEmails = new Set<string>();
  for (const r of group.registered) {
    const email = (r.email || "").trim().toLowerCase();
    if (email) knownEmails.add(email);
  }
  if (group.default?.email) {
    const email = group.default.email.trim().toLowerCase();
    if (email) knownEmails.add(email);
  }

  const out: AccountDTO[] = [];
  for (const u of group.unlinked) {
    if (u.isDefaultDir && group.registered.length > 0) continue;
    const email = (u.email || "").trim().toLowerCase();
    if (email && knownEmails.has(email)) continue;
    if (email) knownEmails.add(email);
    out.push(u);
  }
  return out;
}

export function collectModelGroups(
  group: ProviderGroupDTO | undefined,
  usage: Record<string, UsageEntryDTO | undefined>
): string[] {
  if (!group) return [];
  const names: string[] = [];
  const seen = new Set<string>();
  const addFromAccount = (acc: AccountDTO | null | undefined) => {
    if (!acc) return;
    const key = usageCacheKey(acc.provider, acc.kind, acc.name, acc.dataDir);
    const entry = usage[key];
    if (!entry || !entry.groups) return;
    for (const g of entry.groups) {
      if (g.name && !seen.has(g.name)) {
        seen.add(g.name);
        names.push(g.name);
      }
    }
  };
  for (const r of group.registered) addFromAccount(r);
  addFromAccount(group.default);
  for (const u of visibleUnlinkedAccounts(group)) addFromAccount(u);
  return names;
}

export interface AppState {
  version: string;
  platform: string;
  mode: "compact" | "mini";
  activeTab: ProviderTab;
  searchOpen: boolean;
  searchQuery: string;
  expandedKey: string | null;
  expandedOtherId: string | null;
  switchingKey: string | null;
  miniDropdownProvider: string | null;
  refreshing: boolean;
  refreshingKeys: Set<string>;
  inspectingOtherIds: Set<string>;
  openCodeIntegrations: Record<string, string[]>;
  inspectingOpenCodeKeys: Set<string>;
  usageTime: string;
  inventory: InventoryPayload;
  usage: Record<string, UsageEntryDTO>;
  settings: DesktopSettings;
  loginInProgress: boolean;
  loginMessage: string;
  loginError: string;
}

export function createInitialState(boot: BootstrapPayload): AppState {
  const usage: Record<string, UsageEntryDTO> = {};
  if (boot.usage) {
    for (const [k, v] of Object.entries(boot.usage)) {
      if (v) usage[k] = v;
    }
  }
  const activeTab = (boot.settings?.activeProvider as ProviderTab) || "agy";
  return {
    version: boot.version || "0.1.0",
    platform: boot.platform || "",
    mode: boot.mode === "mini" ? "mini" : "compact",
    activeTab: ["agy", "codex", "claude", "opencode", "cursor", "other"].includes(activeTab) ? activeTab : "agy",
    searchOpen: false,
    searchQuery: "",
    expandedKey: null,
    expandedOtherId: null,
    switchingKey: null,
    miniDropdownProvider: null,
    refreshing: Boolean(boot.refreshing),
    refreshingKeys: new Set<string>(),
    inspectingOtherIds: new Set<string>(),
    openCodeIntegrations: {},
    inspectingOpenCodeKeys: new Set<string>(),
    usageTime: boot.usageTime || "",
    inventory: boot.inventory,
    usage,
    settings: boot.settings,
    loginInProgress: false,
    loginMessage: "",
    loginError: "",
  };
}
