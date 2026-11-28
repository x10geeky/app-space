import {
  Activity,
  HardDrive,
  Plus,
  RefreshCw,
  Save,
  ShieldAlert,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { api, ApiError } from '../lib/api';
import type { AuditLog, DockerPermissionStatus, StoreSettings } from '../types/api';
import { StatusBadge } from './StatusBadge';

interface SettingsViewProps {
  settings: StoreSettings;
  docker: DockerPermissionStatus;
  auditLogs: AuditLog[];
  onSaveSettings: (next: StoreSettings) => Promise<void>;
  onRefreshDiagnostics: () => Promise<void>;
  onNotify: (kind: 'success' | 'error' | 'info', text: string) => void;
}

export function SettingsView({
  settings,
  docker,
  auditLogs,
  onSaveSettings,
  onRefreshDiagnostics,
  onNotify,
}: SettingsViewProps) {
  const [form, setForm] = useState<StoreSettings>(() => structuredClone(settings));
  const [newShare, setNewShare] = useState('');
  const [saving, setSaving] = useState(false);
  const [checking, setChecking] = useState(false);

  useEffect(() => {
    setForm(structuredClone(settings));
  }, [settings]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      await onSaveSettings(form);
      onNotify('success', 'Store settings and UGOS shared folder defaults saved.');
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Failed to save settings',
      );
    } finally {
      setSaving(false);
    }
  };

  const handleRecheck = async () => {
    setChecking(true);
    try {
      await onRefreshDiagnostics();
      onNotify('info', 'Refreshed P0.1 Docker diagnostics and audit log feed.');
    } finally {
      setChecking(false);
    }
  };

  const addShare = () => {
    const cleaned = newShare.trim().replace(/\/+$/, '');
    if (!cleaned) return;
    setForm({
      ...form,
      sharedFolderBase: cleaned,
      availableShares: form.availableShares.includes(cleaned)
        ? form.availableShares
        : [...form.availableShares, cleaned],
    });
    setNewShare('');
  };

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 xl:grid-cols-12 gap-6">
        {/* Storage & Container Defaults */}
        <form
          onSubmit={(e) => void handleSubmit(e)}
          className="xl:col-span-7 rounded-2xl border border-slate-200/80 bg-white p-5 shadow-xs space-y-5"
        >
          <div className="flex items-center justify-between gap-3">
            <div>
              <h1 className="text-base font-bold text-slate-900">
                UGOS Shared Folders &amp; Container Defaults
              </h1>
              <p className="text-xs text-slate-500">
                Configurable NAS storage paths across detected volumes (never locked to a single volume path)
              </p>
            </div>
            <button
              type="submit"
              disabled={saving}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold cursor-pointer"
            >
              <Save className="w-3.5 h-3.5" />
              <span>{saving ? 'Saving...' : 'Save Settings'}</span>
            </button>
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-slate-700 block">
              Default UGOS Shared Folder Base Path
            </label>
            <input
              type="text"
              value={form.sharedFolderBase}
              onChange={(e) => setForm({ ...form, sharedFolderBase: e.target.value })}
              placeholder="/volume2/docker"
              className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
            />
          </div>

          {/* Available Shares List */}
          <div className="space-y-2">
            <span className="text-xs font-medium text-slate-700 flex items-center gap-1.5">
              <HardDrive className="w-3.5 h-3.5 text-slate-400" />
              Available UGOS Shared Folders
            </span>
            <div className="flex gap-2">
              <input
                type="text"
                value={newShare}
                onChange={(e) => setNewShare(e.target.value)}
                placeholder="/volume3/docker or /mnt/nvme/apps"
                className="flex-1 px-3 py-2 rounded-xl border border-slate-200 text-xs font-mono"
              />
              <button
                type="button"
                onClick={addShare}
                className="inline-flex items-center gap-1 px-3 py-2 rounded-xl bg-slate-900 text-white text-xs font-medium cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>Add Share</span>
              </button>
            </div>
            <div className="flex flex-wrap gap-2 pt-1">
              {form.availableShares.map((share) => (
                <div
                  key={share}
                  className={`inline-flex items-center gap-2 px-3 py-1.5 rounded-xl border text-xs font-mono ${
                    form.sharedFolderBase === share
                      ? 'border-blue-400 bg-blue-50 text-blue-800'
                      : 'border-slate-200 bg-slate-50 text-slate-700'
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => setForm({ ...form, sharedFolderBase: share })}
                    className="cursor-pointer hover:underline"
                    title="Set as default base path"
                  >
                    {share}
                  </button>
                  {form.availableShares.length > 1 && (
                    <button
                      type="button"
                      onClick={() =>
                        setForm({
                          ...form,
                          availableShares: form.availableShares.filter((s) => s !== share),
                        })
                      }
                      className="text-slate-400 hover:text-rose-600 cursor-pointer"
                      aria-label={`Remove share ${share}`}
                    >
                      <Trash2 className="w-3 h-3" />
                    </button>
                  )}
                </div>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4 pt-2 border-t border-slate-100">
            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">Default PUID</span>
              <input
                type="text"
                value={form.defaultPuid}
                onChange={(e) => setForm({ ...form, defaultPuid: e.target.value })}
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
              />
            </label>
            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">Default PGID</span>
              <input
                type="text"
                value={form.defaultPgid}
                onChange={(e) => setForm({ ...form, defaultPgid: e.target.value })}
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
              />
            </label>
            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">Default Time Zone (TZ)</span>
              <input
                type="text"
                value={form.defaultTz}
                onChange={(e) => setForm({ ...form, defaultTz: e.target.value })}
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
              />
            </label>
          </div>
        </form>

        {/* P0.1 Docker Engine Access Diagnostics Card */}
        <section className="xl:col-span-5 rounded-2xl border border-slate-200/80 bg-white p-5 shadow-xs space-y-4">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              {docker.accessible ? (
                <ShieldCheck className="w-5 h-5 text-emerald-600" />
              ) : (
                <ShieldAlert className="w-5 h-5 text-amber-600" />
              )}
              <h2 className="text-sm font-bold text-slate-900">
                P0.1 Docker Engine Diagnostics
              </h2>
            </div>
            <button
              type="button"
              onClick={() => void handleRecheck()}
              disabled={checking}
              className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${checking ? 'animate-spin' : ''}`} />
              <span>Probe Socket</span>
            </button>
          </div>

          <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-4 space-y-2.5 text-xs">
            <div className="flex items-center justify-between">
              <span className="text-slate-500">Execution Mode</span>
              <StatusBadge
                status={docker.accessible ? 'live' : 'simulation'}
                label={docker.mode || (docker.accessible ? 'live' : 'simulation')}
              />
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-slate-500">Socket Path</span>
              <code className="font-mono text-slate-900 truncate">{docker.socketPath}</code>
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-slate-500">Docker Version</span>
              <code className="font-mono text-slate-900">{docker.serverVersion || 'N/A'}</code>
            </div>
            <div className="flex items-center justify-between gap-3">
              <span className="text-slate-500">Architecture</span>
              <code className="font-mono text-slate-900">{docker.architecture || 'x86_64'}</code>
            </div>
          </div>

          <div
            className={`rounded-xl border p-3.5 text-xs leading-relaxed ${
              docker.accessible
                ? 'border-emerald-200 bg-emerald-50 text-emerald-900'
                : 'border-amber-200 bg-amber-50 text-amber-900'
            }`}
          >
            <p className="font-semibold mb-1">Diagnostic Message</p>
            <p>{docker.message || 'Docker daemon socket probe completed.'}</p>
          </div>
        </section>
      </div>

      {/* Operation Audit Logs Table */}
      <section className="rounded-2xl border border-slate-200/80 bg-white shadow-xs overflow-hidden">
        <div className="px-5 py-4 border-b border-slate-200 flex items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Activity className="w-4 h-4 text-blue-600" />
            <div>
              <h2 className="text-sm font-bold text-slate-900">Operation Audit Logs</h2>
              <p className="text-xs text-slate-500">
                Recent installations, lifecycle actions, catalog updates, and settings changes
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={() => void api.getAuditLogs().then(() => void onRefreshDiagnostics())}
            className="inline-flex items-center gap-1 px-3 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Refresh Logs</span>
          </button>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full min-w-[640px] text-left text-xs">
            <thead className="bg-slate-50 text-slate-500 border-b border-slate-200">
              <tr>
                <th className="px-4 py-2.5 font-medium">Timestamp</th>
                <th className="px-4 py-2.5 font-medium">Action</th>
                <th className="px-4 py-2.5 font-medium">Target</th>
                <th className="px-4 py-2.5 font-medium">User</th>
                <th className="px-4 py-2.5 font-medium">Status</th>
                <th className="px-4 py-2.5 font-medium">Details</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {auditLogs.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-4 py-8 text-center text-slate-500">
                    No audit log entries recorded yet.
                  </td>
                </tr>
              ) : (
                auditLogs.map((log) => (
                  <tr key={log.id} className="hover:bg-slate-50/70">
                    <td className="px-4 py-2.5 font-mono text-[11px] text-slate-500 whitespace-nowrap">
                      {log.timestamp ? new Date(log.timestamp).toLocaleString() : '—'}
                    </td>
                    <td className="px-4 py-2.5 font-mono font-semibold text-slate-800 whitespace-nowrap">
                      {log.action}
                    </td>
                    <td className="px-4 py-2.5 text-slate-700 font-medium">{log.target}</td>
                    <td className="px-4 py-2.5 text-slate-600">{log.user}</td>
                    <td className="px-4 py-2.5">
                      <StatusBadge status={log.status} />
                    </td>
                    <td className="px-4 py-2.5 text-slate-500 max-w-md truncate" title={log.details}>
                      {log.details}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
