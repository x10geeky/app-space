import {
  AlertTriangle,
  ExternalLink,
  FileCode2,
  FolderOpen,
  Loader2,
  Play,
  RefreshCw,
  RotateCw,
  ScrollText,
  Square,
  Trash2,
  Wrench,
  X,
} from 'lucide-react';
import { useState } from 'react';
import { api, ApiError } from '../lib/api';
import { buildComposeYAMLClient } from '../lib/compose';
import type { InstalledApp } from '../types/api';
import { AppIcon } from './AppIcon';
import { StatusBadge } from './StatusBadge';
import { YamlBlock } from './YamlBlock';

interface InstalledAppsViewProps {
  installed: InstalledApp[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onNotify: (kind: 'success' | 'error' | 'info', text: string) => void;
}

export function InstalledAppsView({
  installed,
  loading,
  onRefresh,
  onNotify,
}: InstalledAppsViewProps) {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [logsApp, setLogsApp] = useState<InstalledApp | null>(null);
  const [logsText, setLogsText] = useState('');
  const [logsLoading, setLogsLoading] = useState(false);

  const [configApp, setConfigApp] = useState<InstalledApp | null>(null);

  // Safe Uninstall Confirmation Dialog state
  const [uninstallApp, setUninstallApp] = useState<InstalledApp | null>(null);
  const [deletePersistentData, setDeletePersistentData] = useState(false);
  const [uninstalling, setUninstalling] = useState(false);

  const handleAction = async (
    app: InstalledApp,
    action: 'start' | 'stop' | 'restart' | 'update' | 'fix-permissions',
  ) => {
    setBusyId(app.id);
    try {
      await api.runInstalledAction(app.id, action);
      await onRefresh();
      onNotify('success', `${app.title}: ${action} completed.`);
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : `Failed to ${action} ${app.title}`,
      );
    } finally {
      setBusyId(null);
    }
  };

  const handleViewLogs = async (app: InstalledApp) => {
    setLogsApp(app);
    setLogsLoading(true);
    setLogsText('');
    try {
      const content = await api.getInstalledLogs(app.id);
      setLogsText(content || 'No log output available yet.');
    } catch (err) {
      setLogsText(err instanceof Error ? err.message : 'Unable to fetch container logs.');
    } finally {
      setLogsLoading(false);
    }
  };

  const openUninstallDialog = (app: InstalledApp) => {
    setUninstallApp(app);
    setDeletePersistentData(false); // ALWAYS unchecked by default for NAS data safety
  };

  const handleConfirmUninstall = async () => {
    if (!uninstallApp) return;
    setUninstalling(true);
    try {
      await api.uninstallApp(uninstallApp.id, deletePersistentData);
      onNotify(
        'info',
        deletePersistentData
          ? `Uninstalled ${uninstallApp.title} and permanently deleted persistent data paths.`
          : `Uninstalled ${uninstallApp.title} (persistent NAS data preserved).`,
      );
      setUninstallApp(null);
      setDeletePersistentData(false);
      await onRefresh();
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Uninstall failed',
      );
    } finally {
      setUninstalling(false);
    }
  };

  return (
    <div className="space-y-5">
      <div className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-bold text-slate-900">Installed Applications</h1>
          <p className="text-xs text-slate-500">
            Manage container lifecycle, logs, Compose definitions, updates, and safe data-preserving uninstalls
          </p>
        </div>
        <button
          type="button"
          onClick={() => void onRefresh()}
          className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          <span>Refresh</span>
        </button>
      </div>

      {loading && installed.length === 0 ? (
        <div className="space-y-3">
          {Array.from({ length: 3 }).map((_, i) => (
            <div key={i} className="h-28 rounded-2xl border border-slate-200 bg-white animate-pulse" />
          ))}
        </div>
      ) : installed.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-12 text-center space-y-2">
          <p className="text-sm font-semibold text-slate-800">No applications installed yet</p>
          <p className="text-xs text-slate-500">
            Install an app from the App Store, Custom App Builder, or Import Center to manage it here.
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {installed.map((app) => {
            const busy = busyId === app.id;
            const dateStr = app.installedAt
              ? new Date(app.installedAt).toLocaleString()
              : 'Unknown';
            return (
              <div
                key={app.id}
                className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs flex flex-col lg:flex-row lg:items-center justify-between gap-4"
              >
                <div className="flex items-start gap-3.5 min-w-0">
                  <AppIcon src={app.iconUrl} name={app.title || app.name} size="md" />
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h3 className="text-sm font-bold text-slate-900">{app.title || app.name}</h3>
                      <StatusBadge status={app.status} />
                      <span className="px-2 py-0.5 rounded-md bg-slate-100 text-slate-600 text-[11px] font-medium">
                        {app.repository || 'Community'}
                      </span>
                    </div>
                    <p className="text-xs font-mono text-slate-500 truncate">
                      {app.image} · v{app.version || 'latest'}
                    </p>
                    <div className="flex flex-wrap items-center gap-3 text-[11px] text-slate-500">
                      <span>Installed: {dateStr}</span>
                      {app.dataPaths?.length > 0 && (
                        <span className="inline-flex items-center gap-1 font-mono truncate max-w-md">
                          <FolderOpen className="w-3 h-3 text-slate-400" />
                          {app.dataPaths[0]}
                          {app.dataPaths.length > 1 ? ` (+${app.dataPaths.length - 1})` : ''}
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                {/* Actions Toolbar */}
                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  {app.webUi && (
                    <a
                      href={app.webUi}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 px-3 py-1.5 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium transition-colors"
                    >
                      <span>Open Web UI</span>
                      <ExternalLink className="w-3 h-3" />
                    </a>
                  )}

                  {app.status === 'stopped' ? (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleAction(app, 'start')}
                      className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-emerald-200 bg-emerald-50 hover:bg-emerald-100 text-emerald-700 text-xs font-medium cursor-pointer disabled:opacity-50"
                    >
                      <Play className="w-3.5 h-3.5" />
                      <span>Start</span>
                    </button>
                  ) : (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleAction(app, 'stop')}
                      className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-slate-700 text-xs font-medium cursor-pointer disabled:opacity-50"
                    >
                      <Square className="w-3.5 h-3.5" />
                      <span>Stop</span>
                    </button>
                  )}

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction(app, 'restart')}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-slate-700 text-xs font-medium cursor-pointer disabled:opacity-50"
                  >
                    <RotateCw className={`w-3.5 h-3.5 ${busy ? 'animate-spin' : ''}`} />
                    <span>Restart</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => void handleViewLogs(app)}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-slate-700 text-xs font-medium cursor-pointer"
                  >
                    <ScrollText className="w-3.5 h-3.5" />
                    <span>Logs</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => setConfigApp(app)}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-slate-700 text-xs font-medium cursor-pointer"
                  >
                    <FileCode2 className="w-3.5 h-3.5" />
                    <span>Config</span>
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction(app, 'update')}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-slate-700 text-xs font-medium cursor-pointer disabled:opacity-50"
                  >
                    <RefreshCw className="w-3.5 h-3.5" />
                    <span>Update</span>
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction(app, 'fix-permissions')}
                    title="Apply 1000:1000 ownership to app data folders and restart"
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-orange-200 bg-orange-50 hover:bg-orange-100 text-orange-700 text-xs font-medium cursor-pointer disabled:opacity-50"
                  >
                    <Wrench className="w-3.5 h-3.5" />
                    <span>Fix Permissions</span>
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => openUninstallDialog(app)}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-rose-200 bg-rose-50 hover:bg-rose-100 text-rose-700 text-xs font-medium cursor-pointer disabled:opacity-50"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    <span>Uninstall</span>
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* Logs Modal */}
      {logsApp && (
        <div
          className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={() => setLogsApp(null)}
        >
          <div
            className="bg-white w-full max-w-3xl rounded-xl sm:rounded-2xl border border-slate-200 shadow-2xl overflow-hidden flex flex-col max-h-[90vh] sm:max-h-[85vh]"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-5 py-3.5 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
              <div>
                <h3 className="text-sm font-bold text-slate-900">
                  Container Logs — {logsApp.title}
                </h3>
                <p className="text-xs font-mono text-slate-500">{logsApp.image}</p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void handleViewLogs(logsApp)}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs text-slate-700 cursor-pointer"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${logsLoading ? 'animate-spin' : ''}`} />
                  <span>Reload</span>
                </button>
                <button
                  type="button"
                  onClick={() => setLogsApp(null)}
                  className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 cursor-pointer"
                >
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>
            <div className="flex-1 bg-slate-950 text-slate-100 p-4 overflow-auto font-mono text-xs leading-relaxed whitespace-pre-wrap">
              {logsLoading ? 'Fetching logs...' : logsText}
            </div>
          </div>
        </div>
      )}

      {/* Configuration Inspector Modal */}
      {configApp && (
        <div
          className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={() => setConfigApp(null)}
        >
          <div
            className="bg-white w-full max-w-3xl rounded-xl sm:rounded-2xl border border-slate-200 shadow-2xl overflow-hidden flex flex-col max-h-[90vh] sm:max-h-[85vh]"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-5 py-3.5 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
              <div>
                <h3 className="text-sm font-bold text-slate-900">
                  Configuration — {configApp.title}
                </h3>
                <p className="text-xs text-slate-500">
                  Deployed Compose YAML and persistent NAS data paths
                </p>
              </div>
              <button
                type="button"
                onClick={() => setConfigApp(null)}
                className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="flex-1 overflow-y-auto p-5 space-y-4">
              <YamlBlock
                title={`${configApp.name}/docker-compose.yml`}
                content={configApp.composeYaml || buildComposeYAMLClient(configApp.config)}
                maxHeightClass="max-h-80"
              />
              {configApp.dataPaths?.length > 0 && (
                <div className="rounded-xl border border-slate-200 p-3.5 space-y-1.5">
                  <h4 className="text-xs font-semibold text-slate-800">Persistent Host Data Paths</h4>
                  <ul className="space-y-1">
                    {configApp.dataPaths.map((dp) => (
                      <li key={dp} className="text-xs font-mono text-slate-600">
                        {dp}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Safe Uninstall Confirmation Dialog */}
      {uninstallApp && (
        <div
          className="fixed inset-0 z-50 bg-slate-900/55 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={() => !uninstalling && setUninstallApp(null)}
        >
          <div
            className="w-full max-w-lg bg-white rounded-2xl border border-slate-200 shadow-2xl overflow-hidden"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <div className="w-8 h-8 rounded-xl bg-rose-100 text-rose-600 flex items-center justify-center">
                  <Trash2 className="w-4 h-4" />
                </div>
                <h3 className="text-sm font-bold text-slate-900">
                  Uninstall {uninstallApp.title}
                </h3>
              </div>
              <button
                type="button"
                disabled={uninstalling}
                onClick={() => setUninstallApp(null)}
                className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="p-6 space-y-4">
              {/* Primary safe option */}
              <div className="rounded-xl border border-blue-200 bg-blue-50/50 p-3.5 text-xs text-slate-700 space-y-1">
                <p className="font-semibold text-slate-900">
                  Default Action: Remove container &amp; stack only (keep persistent data)
                </p>
                <p className="text-slate-600">
                  The container and Compose deployment definition will be removed, while your NAS shared folder configuration and media remain untouched.
                </p>
              </div>

              {/* Unchecked secondary dangerous checkbox */}
              <div
                className={`rounded-xl border p-4 space-y-2.5 transition-colors ${
                  deletePersistentData
                    ? 'border-rose-400 bg-rose-50'
                    : 'border-slate-200 bg-slate-50/60'
                }`}
              >
                <label className="flex items-start gap-2.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={deletePersistentData}
                    onChange={(e) => setDeletePersistentData(e.target.checked)}
                    className="mt-0.5 w-4 h-4 accent-rose-600 cursor-pointer"
                  />
                  <div className="space-y-1">
                    <span className="text-xs font-semibold text-rose-800 flex items-center gap-1.5">
                      <AlertTriangle className="w-3.5 h-3.5 text-rose-600" />
                      Also permanently delete persistent data paths
                    </span>
                    <p className="text-[11px] text-slate-600">
                      Dangerous: irreversible disk deletion. Leave unchecked unless you want to wipe app data below.
                    </p>
                  </div>
                </label>

                <div className="rounded-lg bg-white border border-slate-200/80 p-2.5">
                  <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-400 mb-1">
                    Host Paths Associated With This App
                  </p>
                  {uninstallApp.dataPaths?.length ? (
                    <ul className="space-y-1">
                      {uninstallApp.dataPaths.map((p) => (
                        <li key={p} className="text-xs font-mono text-slate-800 break-all">
                          {p}
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <p className="text-xs text-slate-500">No host bind paths recorded.</p>
                  )}
                </div>
              </div>
            </div>

            <div className="px-6 py-4 border-t border-slate-200 bg-slate-50 flex items-center justify-end gap-2">
              <button
                type="button"
                disabled={uninstalling}
                onClick={() => setUninstallApp(null)}
                className="px-4 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-100 text-xs font-medium text-slate-700 cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={uninstalling}
                onClick={() => void handleConfirmUninstall()}
                className={`inline-flex items-center gap-1.5 px-4 py-2 rounded-xl text-white text-xs font-semibold cursor-pointer ${
                  deletePersistentData
                    ? 'bg-rose-600 hover:bg-rose-700'
                    : 'bg-slate-900 hover:bg-slate-800'
                }`}
              >
                {uninstalling && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>
                  {deletePersistentData
                    ? 'Remove Stack & Delete Data'
                    : 'Remove Container Only'}
                </span>
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
