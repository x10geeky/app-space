import {
  DEMO_AUDIT_LOGS,
  DEMO_CATALOG_APPS,
  DEMO_CATALOG_SOURCES,
  DEMO_DOCKER_STATUS,
  DEMO_INSTALLED_APPS,
  DEMO_SETTINGS,
  DEMO_TEMPLATES,
} from '../data/demoData';
import type {
  AppConfig,
  AuditLog,
  CatalogApp,
  CatalogSource,
  CLIParseResult,
  ComposeParseResult,
  DeployPayload,
  HealthResponse,
  InstalledApp,
  StoreSettings,
  ValidationResult,
} from '../types/api';
import {
  buildComposeYAMLClient,
  parseComposeYAMLClient,
  parseDockerCLIClient,
  resolveShareRoot,
  sanitizeSlug,
  validateConfigClient,
} from './compose';

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export interface ApiState {
  offlineMode: boolean;
  lastError?: string;
}

class OfflineStore {
  settings: StoreSettings = structuredClone(DEMO_SETTINGS);
  catalogs: CatalogSource[] = structuredClone(DEMO_CATALOG_SOURCES);
  apps: CatalogApp[] = structuredClone(DEMO_CATALOG_APPS);
  templates: AppConfig[] = structuredClone(DEMO_TEMPLATES);
  installed: InstalledApp[] = structuredClone(DEMO_INSTALLED_APPS);
  logs: AuditLog[] = structuredClone(DEMO_AUDIT_LOGS);

  recordAudit(action: string, target: string, status: string, details: string) {
    this.logs.unshift({
      id: `sim-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
      timestamp: new Date().toISOString(),
      action,
      target,
      user: 'admin (preview)',
      status,
      details,
    });
  }
}

const offlineStore = new OfflineStore();
let _offlineMode = false;
const listeners = new Set<(offline: boolean) => void>();

export function subscribeApiConnection(cb: (offline: boolean) => void): () => void {
  listeners.add(cb);
  cb(_offlineMode);
  return () => {
    listeners.delete(cb);
  };
}

function setOfflineMode(offline: boolean) {
  if (_offlineMode !== offline) {
    _offlineMode = offline;
    listeners.forEach((cb) => cb(offline));
  }
}

export function isOfflineMode(): boolean {
  return _offlineMode;
}

const API_BASE = 'api/v1';

class NetworkUnavailableError extends Error {}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${API_BASE}${path}`, {
      headers: {
        'Content-Type': 'application/json',
        ...(init?.headers || {}),
      },
      ...init,
    });
  } catch (err) {
    throw new NetworkUnavailableError(
      err instanceof Error ? err.message : 'Backend connection failed',
    );
  }

  const contentType = res.headers.get('content-type') || '';
  const text = await res.text();

  // Vite proxy returns 502/504 HTML/plain text when localhost:8090 is down
  if ((res.status === 502 || res.status === 503 || res.status === 504) && !contentType.includes('application/json')) {
    throw new NetworkUnavailableError(`Backend unreachable (${res.status})`);
  }

  let parsed: unknown = null;
  if (text.trim()) {
    try {
      parsed = JSON.parse(text);
    } catch {
      if (!res.ok) {
        if (res.status >= 500 && !contentType.includes('application/json')) {
          throw new NetworkUnavailableError(`Backend returned ${res.status}`);
        }
        throw new ApiError(text || `HTTP ${res.status}`, res.status);
      }
      parsed = text;
    }
  }

  if (!res.ok) {
    const errObj = parsed as Record<string, unknown> | null;
    const msg =
      (errObj && typeof errObj.error === 'string' && errObj.error) ||
      (errObj && typeof errObj.message === 'string' && errObj.message) ||
      `Request failed with status ${res.status}`;
    throw new ApiError(msg, res.status);
  }

  setOfflineMode(false);
  return parsed as T;
}

async function withOfflineFallback<T>(
  liveCall: () => Promise<T>,
  fallbackCall: () => T | Promise<T>,
): Promise<T> {
  try {
    return await liveCall();
  } catch (err) {
    if (err instanceof NetworkUnavailableError) {
      setOfflineMode(true);
      return await fallbackCall();
    }
    throw err;
  }
}

function normalizeHealth(raw: Record<string, unknown>): HealthResponse {
  const authRaw = raw.authUser;
  let authUser = 'ugos-admin';
  let authRole = 'admin';

  if (typeof authRaw === 'string' && authRaw) {
    authUser = authRaw;
  } else if (authRaw && typeof authRaw === 'object') {
    const obj = authRaw as Record<string, unknown>;
    if (typeof obj.username === 'string' && obj.username) authUser = obj.username;
    if (typeof obj.role === 'string' && obj.role) authRole = obj.role;
  }
  if (typeof raw.authRole === 'string' && raw.authRole) {
    authRole = raw.authRole;
  }

  const dockerRaw = (raw.docker || {}) as Record<string, unknown>;
  return {
    status: String(raw.status || 'ok'),
    version: String(raw.version || '0.1.0'),
    authUser,
    authRole,
    docker: {
      accessible: Boolean(dockerRaw.accessible),
      socketPath: String(dockerRaw.socketPath || '/var/run/docker.sock'),
      serverVersion: String(dockerRaw.serverVersion || ''),
      architecture: String(dockerRaw.architecture || ''),
      mode: String(dockerRaw.mode || (dockerRaw.accessible ? 'live' : 'simulation')),
      message: String(dockerRaw.message || ''),
    },
  };
}

export const api = {
  async getHealth(): Promise<HealthResponse> {
    return withOfflineFallback(
      async () => normalizeHealth(await requestJSON<Record<string, unknown>>('/health')),
      () => ({
        status: 'offline-preview',
        version: '0.1.0',
        authUser: 'admin (preview)',
        authRole: 'admin',
        docker: DEMO_DOCKER_STATUS,
      }),
    );
  },

  async getSettings(): Promise<StoreSettings> {
    return withOfflineFallback(
      () => requestJSON<StoreSettings>('/settings'),
      () => structuredClone(offlineStore.settings),
    );
  },

  async updateSettings(settings: StoreSettings): Promise<StoreSettings> {
    return withOfflineFallback(
      () =>
        requestJSON<StoreSettings>('/settings', {
          method: 'PUT',
          body: JSON.stringify(settings),
        }),
      () => {
        offlineStore.settings = structuredClone(settings);
        offlineStore.recordAudit('SETTINGS_UPDATE', settings.sharedFolderBase, 'ok', 'Updated store defaults');
        return structuredClone(offlineStore.settings);
      },
    );
  },

  async getCatalogs(): Promise<CatalogSource[]> {
    return withOfflineFallback(
      async () => (await requestJSON<CatalogSource[]>('/catalogs')) || [],
      () => structuredClone(offlineStore.catalogs),
    );
  },

  async addCatalog(source: Partial<CatalogSource>): Promise<CatalogSource> {
    return withOfflineFallback(
      () =>
        requestJSON<CatalogSource>('/catalogs', {
          method: 'POST',
          body: JSON.stringify(source),
        }),
      () => {
        const created: CatalogSource = {
          id: sanitizeSlug(source.name || `repo-${Date.now()}`),
          name: source.name || 'Custom Repository',
          url: source.url || '',
          adapterType: source.adapterType || 'custom',
          enabled: source.enabled ?? true,
          status: source.enabled === false ? 'disabled' : 'ready',
          appCount: 0,
          updatedAt: new Date().toISOString(),
        };
        offlineStore.catalogs.push(created);
        offlineStore.recordAudit('CATALOG_ADD', created.name, 'ok', created.url);
        return created;
      },
    );
  },

  async updateCatalog(id: string, source: Partial<CatalogSource>): Promise<CatalogSource> {
    return withOfflineFallback(
      () =>
        requestJSON<CatalogSource>(`/catalogs/${encodeURIComponent(id)}`, {
          method: 'PUT',
          body: JSON.stringify(source),
        }),
      () => {
        const idx = offlineStore.catalogs.findIndex((c) => c.id === id);
        if (idx === -1) throw new ApiError('Catalog not found', 404);
        const updated = {
          ...offlineStore.catalogs[idx],
          ...source,
          status: source.enabled === false ? 'disabled' : offlineStore.catalogs[idx].status,
          updatedAt: new Date().toISOString(),
        };
        offlineStore.catalogs[idx] = updated;
        offlineStore.recordAudit('CATALOG_UPDATE', updated.name, 'ok', 'Updated repository configuration');
        return updated;
      },
    );
  },

  async deleteCatalog(id: string): Promise<void> {
    return withOfflineFallback(
      async () => {
        await requestJSON(`/catalogs/${encodeURIComponent(id)}`, { method: 'DELETE' });
      },
      () => {
        offlineStore.catalogs = offlineStore.catalogs.filter((c) => c.id !== id);
        offlineStore.recordAudit('CATALOG_DELETE', id, 'ok', 'Removed repository');
      },
    );
  },

  async refreshCatalogs(id?: string): Promise<CatalogSource[]> {
    return withOfflineFallback(
      async () => {
        const path = id ? `/catalogs/refresh?id=${encodeURIComponent(id)}` : '/catalogs/refresh';
        const res = await requestJSON<CatalogSource[] | { sources?: CatalogSource[]; catalogs?: CatalogSource[] }>(
          path,
          {
            method: 'POST',
            body: id ? JSON.stringify({ id }) : undefined,
          },
        );
        if (Array.isArray(res)) return res;
        if (res && Array.isArray(res.sources)) return res.sources;
        if (res && Array.isArray(res.catalogs)) return res.catalogs;
        return await api.getCatalogs();
      },
      () => {
        offlineStore.catalogs = offlineStore.catalogs.map((c) => {
          if (id && c.id !== id) return c;
          if (!c.enabled) return { ...c, status: 'disabled' };
          return {
            ...c,
            status: 'ready',
            lastError: '',
            updatedAt: new Date().toISOString(),
          };
        });
        offlineStore.recordAudit('CATALOG_REFRESH', id || 'all', 'ok', 'Refreshed catalog metadata');
        return structuredClone(offlineStore.catalogs);
      },
    );
  },

  async getApps(params?: { q?: string; category?: string; repoId?: string }): Promise<CatalogApp[]> {
    return withOfflineFallback(
      async () => {
        const search = new URLSearchParams();
        if (params?.q?.trim()) search.set('q', params.q.trim());
        if (params?.category && params.category !== 'All Apps') search.set('category', params.category);
        if (params?.repoId && params.repoId !== 'all') search.set('repoId', params.repoId);
        const qs = search.toString();
        return (await requestJSON<CatalogApp[]>(`/apps${qs ? `?${qs}` : ''}`)) || [];
      },
      () => {
        const installedNames = new Set(offlineStore.installed.map((i) => i.name.toLowerCase()));
        const enabledRepos = new Set(
          offlineStore.catalogs.filter((c) => c.enabled).map((c) => c.id),
        );
        return offlineStore.apps
          .filter((a) => enabledRepos.has(a.repositoryId))
          .filter((a) => !params?.repoId || params.repoId === 'all' || a.repositoryId === params.repoId)
          .filter((a) => !params?.category || params.category === 'All Apps' || a.category === params.category)
          .filter((a) => {
            if (!params?.q?.trim()) return true;
            const q = params.q.trim().toLowerCase();
            return (
              a.title.toLowerCase().includes(q) ||
              a.name.toLowerCase().includes(q) ||
              a.description.toLowerCase().includes(q) ||
              a.category.toLowerCase().includes(q) ||
              a.publisher.toLowerCase().includes(q)
            );
          })
          .map((a) => ({
            ...a,
            installed: installedNames.has(a.name.toLowerCase()),
          }));
      },
    );
  },

  async getApp(id: string): Promise<CatalogApp> {
    return withOfflineFallback(
      () => requestJSON<CatalogApp>(`/apps/${encodeURIComponent(id)}`),
      () => {
        const found = offlineStore.apps.find((a) => a.id === id);
        if (!found) throw new ApiError('App not found', 404);
        return structuredClone(found);
      },
    );
  },

  async getTemplates(): Promise<AppConfig[]> {
    return withOfflineFallback(
      async () => (await requestJSON<AppConfig[]>('/templates')) || [],
      () => structuredClone(offlineStore.templates),
    );
  },

  async createTemplate(config: AppConfig): Promise<AppConfig> {
    return withOfflineFallback(
      () =>
        requestJSON<AppConfig>('/templates', {
          method: 'POST',
          body: JSON.stringify(config),
        }),
      () => {
        const created: AppConfig = {
          ...structuredClone(config),
          id: config.id || `tpl-${Date.now()}`,
          composeYaml: buildComposeYAMLClient(config),
        };
        offlineStore.templates.unshift(created);
        offlineStore.recordAudit('TEMPLATE_SAVE', created.title || created.name, 'ok', 'Saved custom template');
        return created;
      },
    );
  },

  async updateTemplate(id: string, config: AppConfig): Promise<AppConfig> {
    return withOfflineFallback(
      () =>
        requestJSON<AppConfig>(`/templates/${encodeURIComponent(id)}`, {
          method: 'PUT',
          body: JSON.stringify({ ...config, id }),
        }),
      () => {
        const idx = offlineStore.templates.findIndex((t) => t.id === id);
        const updated: AppConfig = {
          ...structuredClone(config),
          id,
          composeYaml: buildComposeYAMLClient(config),
        };
        if (idx >= 0) offlineStore.templates[idx] = updated;
        else offlineStore.templates.unshift(updated);
        offlineStore.recordAudit('TEMPLATE_UPDATE', updated.title || updated.name, 'ok', 'Updated custom template');
        return updated;
      },
    );
  },

  async deleteTemplate(id: string): Promise<void> {
    return withOfflineFallback(
      async () => {
        await requestJSON(`/templates/${encodeURIComponent(id)}`, { method: 'DELETE' });
      },
      () => {
        offlineStore.templates = offlineStore.templates.filter((t) => t.id !== id);
        offlineStore.recordAudit('TEMPLATE_DELETE', id, 'ok', 'Deleted custom template');
      },
    );
  },

  async previewCompose(config: AppConfig): Promise<ValidationResult> {
    return withOfflineFallback(
      () =>
        requestJSON<ValidationResult>('/compose/preview', {
          method: 'POST',
          body: JSON.stringify(config),
        }),
      () => {
        const usedPorts = offlineStore.installed.flatMap((app) =>
          (app.config?.ports || []).map((p) => p.hostPort),
        );
        return validateConfigClient(config, usedPorts);
      },
    );
  },

  async importCompose(yaml: string): Promise<ComposeParseResult> {
    return withOfflineFallback(
      () =>
        requestJSON<ComposeParseResult>('/import/compose', {
          method: 'POST',
          body: JSON.stringify({ yaml, composeYaml: yaml }),
        }),
      () => parseComposeYAMLClient(yaml, offlineStore.settings),
    );
  },

  async importCLI(command: string): Promise<CLIParseResult> {
    return withOfflineFallback(
      () =>
        requestJSON<CLIParseResult>('/import/cli', {
          method: 'POST',
          body: JSON.stringify({ command, cmd: command }),
        }),
      () => parseDockerCLIClient(command, offlineStore.settings),
    );
  },

  async getInstalledApps(): Promise<InstalledApp[]> {
    return withOfflineFallback(
      async () => (await requestJSON<InstalledApp[]>('/installed')) || [],
      () => structuredClone(offlineStore.installed),
    );
  },

  async deployApp(payload: DeployPayload): Promise<InstalledApp> {
    return withOfflineFallback(
      () =>
        requestJSON<InstalledApp>('/installed', {
          method: 'POST',
          body: JSON.stringify(
            payload.services?.length
              ? {
                  projectName: payload.projectName,
                  composeYaml: payload.composeYaml,
                  services: payload.services,
                  repository: payload.repository || 'Compose Import',
                }
              : {
                  config: payload.config,
                  repository: payload.repository,
                  version: payload.version,
                },
          ),
        }),
      () => {
        const primary = payload.config || payload.services?.[0];
        if (!primary) throw new ApiError('Missing application configuration', 400);
        const shareRoot = resolveShareRoot(offlineStore.settings);
        const dataPaths = Array.from(
          new Set(
            (payload.services || [primary]).flatMap((svc) =>
              (svc.volumes || []).map((v) => v.hostPath || `${shareRoot}/${svc.name}`),
            ),
          ),
        );
        const installed: InstalledApp = {
          id: `app-${Date.now()}`,
          name: payload.projectName || primary.name,
          title: payload.projectName || primary.title || primary.name,
          iconUrl: primary.iconUrl || '',
          status: 'simulated',
          image: primary.tag ? `${primary.image}:${primary.tag}` : primary.image,
          version: payload.version || primary.tag || 'latest',
          webUi: primary.webUi || '',
          repository: payload.repository || primary.repositoryId || 'Custom',
          installedAt: new Date().toISOString(),
          config: structuredClone(primary),
          composeYaml: payload.composeYaml || buildComposeYAMLClient(primary),
          dataPaths,
        };
        offlineStore.installed.unshift(installed);
        offlineStore.recordAudit('APP_INSTALL', installed.title, 'simulated', installed.image);
        return installed;
      },
    );
  },

  async runInstalledAction(id: string, action: 'start' | 'stop' | 'restart' | 'update' | 'fix-permissions'): Promise<InstalledApp | { status: string; message?: string }> {
    return withOfflineFallback(
      () =>
        requestJSON<InstalledApp | { status: string; message?: string }>(
          `/installed/${encodeURIComponent(id)}/action`,
          {
            method: 'POST',
            body: JSON.stringify({ action }),
          },
        ),
      () => {
        const idx = offlineStore.installed.findIndex((a) => a.id === id);
        if (idx === -1) throw new ApiError('Installed app not found', 404);
        const nextStatus =
          action === 'stop' ? 'stopped' : action === 'update' ? 'simulated' : 'simulated';
        offlineStore.installed[idx] = {
          ...offlineStore.installed[idx],
          status: nextStatus,
        };
        offlineStore.recordAudit(
          `APP_${action.toUpperCase()}`,
          offlineStore.installed[idx].title,
          'simulated',
          `Executed ${action} in preview mode`,
        );
        return structuredClone(offlineStore.installed[idx]);
      },
    );
  },

  async getInstalledLogs(id: string): Promise<string> {
    return withOfflineFallback(
      async () => {
        const res = await requestJSON<string | { logs?: string; output?: string }>(
          `/installed/${encodeURIComponent(id)}/logs`,
        );
        if (typeof res === 'string') return res;
        return res?.logs ?? res?.output ?? '';
      },
      () => {
        const found = offlineStore.installed.find((a) => a.id === id);
        const name = found?.config?.containerName || found?.name || id;
        return [
          `[${new Date().toISOString()}] [simulation] Starting container ${name}...`,
          `[${new Date().toISOString()}] [simulation] Mounted volumes: ${(found?.dataPaths || []).join(', ') || 'none'}`,
          `[${new Date().toISOString()}] [simulation] Container is running in offline preview mode (connect Go backend for live Docker logs).`,
        ].join('\n');
      },
    );
  },

  async uninstallApp(id: string, deleteData: boolean): Promise<void> {
    return withOfflineFallback(
      async () => {
        await requestJSON(`/installed/${encodeURIComponent(id)}?deleteData=${deleteData ? 'true' : 'false'}`, {
          method: 'DELETE',
        });
      },
      () => {
        const target = offlineStore.installed.find((a) => a.id === id);
        offlineStore.installed = offlineStore.installed.filter((a) => a.id !== id);
        offlineStore.recordAudit(
          'APP_UNINSTALL',
          target?.title || id,
          'simulated',
          deleteData ? 'Removed container and persistent data paths' : 'Removed container (kept persistent data)',
        );
      },
    );
  },

  async getAuditLogs(): Promise<AuditLog[]> {
    return withOfflineFallback(
      async () => (await requestJSON<AuditLog[]>('/audit-logs')) || [],
      () => structuredClone(offlineStore.logs),
    );
  },
};
