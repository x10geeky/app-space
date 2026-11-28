import {
  AlertCircle,
  Globe,
  Pencil,
  Plus,
  Power,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react';
import { useState } from 'react';
import { api, ApiError } from '../lib/api';
import type { CatalogSource } from '../types/api';
import { StatusBadge } from './StatusBadge';

interface CatalogsViewProps {
  catalogs: CatalogSource[];
  onRefresh: () => Promise<void>;
  onNotify: (kind: 'success' | 'error' | 'info', text: string) => void;
}

const BUILTIN_IDS = new Set(['linuxserver', 'bigbear', 'official']);

export function CatalogsView({ catalogs, onRefresh, onNotify }: CatalogsViewProps) {
  const [refreshingId, setRefreshingId] = useState<string | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [editingSource, setEditingSource] = useState<CatalogSource | null>(null);
  const [name, setName] = useState('');
  const [url, setUrl] = useState('');
  const [adapterType, setAdapterType] = useState('custom');
  const [enabled, setEnabled] = useState(true);
  const [saving, setSaving] = useState(false);

  const openAddModal = () => {
    setEditingSource(null);
    setName('');
    setUrl('');
    setAdapterType('custom');
    setEnabled(true);
    setModalOpen(true);
  };

  const openEditModal = (src: CatalogSource) => {
    setEditingSource(src);
    setName(src.name);
    setUrl(src.url);
    setAdapterType(src.adapterType || 'custom');
    setEnabled(src.enabled);
    setModalOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !url.trim()) {
      onNotify('error', 'Repository name and URL are required.');
      return;
    }
    setSaving(true);
    try {
      if (editingSource) {
        await api.updateCatalog(editingSource.id, {
          ...editingSource,
          name: name.trim(),
          url: url.trim(),
          adapterType,
          enabled,
        });
        onNotify('success', `Updated repository "${name.trim()}".`);
      } else {
        await api.addCatalog({
          name: name.trim(),
          url: url.trim(),
          adapterType,
          enabled,
        });
        onNotify('success', `Added repository "${name.trim()}".`);
      }
      setModalOpen(false);
      await onRefresh();
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Failed to save repository',
      );
    } finally {
      setSaving(false);
    }
  };

  const handleToggleEnabled = async (src: CatalogSource) => {
    try {
      await api.updateCatalog(src.id, { ...src, enabled: !src.enabled });
      await onRefresh();
      onNotify(
        'info',
        `${src.name} ${!src.enabled ? 'enabled' : 'disabled'}.`,
      );
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Failed to toggle repository',
      );
    }
  };

  const handleDelete = async (src: CatalogSource) => {
    try {
      await api.deleteCatalog(src.id);
      await onRefresh();
      onNotify('info', `Removed custom repository "${src.name}".`);
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Failed to remove repository',
      );
    }
  };

  const handleRefreshRepo = async (id?: string) => {
    setRefreshingId(id || 'all');
    try {
      await api.refreshCatalogs(id);
      await onRefresh();
      onNotify('success', id ? `Refreshed repository ${id}.` : 'Refreshed all enabled repositories.');
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Repository refresh failed',
      );
    } finally {
      setRefreshingId(null);
    }
  };

  return (
    <div className="space-y-5">
      <div className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-bold text-slate-900">Catalog Sources</h1>
          <p className="text-xs text-slate-500">
            Independent adapter pipelines for LinuxServer.io, BigBearCasaOS, Official Docker Images, and custom URLs
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void handleRefreshRepo()}
            disabled={refreshingId !== null}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${refreshingId === 'all' ? 'animate-spin text-blue-600' : ''}`} />
            <span>Refresh All</span>
          </button>
          <button
            type="button"
            onClick={openAddModal}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold shadow-xs cursor-pointer"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>Add Custom Repository</span>
          </button>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3">
        {catalogs.map((src) => {
          const isBuiltin = BUILTIN_IDS.has(src.id);
          const isRefreshing = refreshingId === src.id || refreshingId === 'all';
          return (
            <div
              key={src.id}
              className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs space-y-3"
            >
              <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
                <div className="space-y-1 min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-sm font-bold text-slate-900">{src.name}</h3>
                    <StatusBadge status={src.enabled ? src.status : 'disabled'} />
                    <span className="px-2 py-0.5 rounded-md bg-slate-100 text-slate-600 text-[11px] font-mono">
                      {src.adapterType}
                    </span>
                    <span className="px-2 py-0.5 rounded-md bg-blue-50 text-blue-700 text-[11px] font-medium">
                      {src.appCount} apps
                    </span>
                    {isBuiltin && (
                      <span className="px-2 py-0.5 rounded-md bg-slate-50 border border-slate-200 text-slate-500 text-[10px] font-medium">
                        Built-in
                      </span>
                    )}
                  </div>
                  <p className="text-xs font-mono text-slate-500 flex items-center gap-1.5 truncate">
                    <Globe className="w-3.5 h-3.5 shrink-0 text-slate-400" />
                    <span className="truncate">{src.url}</span>
                  </p>
                  {src.updatedAt && (
                    <p className="text-[11px] text-slate-400">
                      Last synced: {new Date(src.updatedAt).toLocaleString()}
                    </p>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    onClick={() => void handleRefreshRepo(src.id)}
                    disabled={isRefreshing || !src.enabled}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer disabled:opacity-50"
                  >
                    <RefreshCw className={`w-3.5 h-3.5 ${isRefreshing ? 'animate-spin' : ''}`} />
                    <span>Refresh</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => void handleToggleEnabled(src)}
                    className={`inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border text-xs font-medium cursor-pointer ${
                      src.enabled
                        ? 'border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100'
                        : 'border-slate-200 bg-slate-100 text-slate-600 hover:bg-slate-200'
                    }`}
                  >
                    <Power className="w-3.5 h-3.5" />
                    <span>{src.enabled ? 'Enabled' : 'Disabled'}</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => openEditModal(src)}
                    className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
                  >
                    <Pencil className="w-3.5 h-3.5" />
                    <span>Edit</span>
                  </button>

                  {!isBuiltin && (
                    <button
                      type="button"
                      onClick={() => void handleDelete(src)}
                      className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl border border-rose-200 bg-rose-50 hover:bg-rose-100 text-xs font-medium text-rose-700 cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>Remove</span>
                    </button>
                  )}
                </div>
              </div>

              {src.lastError && (
                <div className="rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-xs text-rose-800 flex items-start gap-2">
                  <AlertCircle className="w-4 h-4 text-rose-600 shrink-0 mt-0.5" />
                  <div>
                    <span className="font-semibold">Independent sync error: </span>
                    <span className="font-mono">{src.lastError}</span>
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>

      {/* Add / Edit Repository Modal */}
      {modalOpen && (
        <div
          className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={() => setModalOpen(false)}
        >
          <form
            onSubmit={(e) => void handleSave(e)}
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-md bg-white rounded-2xl border border-slate-200 shadow-2xl overflow-hidden"
          >
            <div className="px-5 py-4 border-b border-slate-200 bg-slate-50 flex items-center justify-between">
              <h3 className="text-sm font-bold text-slate-900">
                {editingSource ? `Edit ${editingSource.name}` : 'Add Custom Repository'}
              </h3>
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="p-1 rounded-lg text-slate-400 hover:text-slate-700 cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="p-5 space-y-4">
              <label className="block space-y-1">
                <span className="text-xs font-medium text-slate-700">Repository Name</span>
                <input
                  type="text"
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="My Homelab Catalog"
                  className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm focus:border-blue-500 focus:outline-none"
                />
              </label>

              <label className="block space-y-1">
                <span className="text-xs font-medium text-slate-700">Manifest / API URL</span>
                <input
                  type="url"
                  required
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  placeholder="https://example.com/space-catalog.json"
                  className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                />
              </label>

              <label className="block space-y-1">
                <span className="text-xs font-medium text-slate-700">Adapter Type</span>
                <select
                  value={adapterType}
                  onChange={(e) => setAdapterType(e.target.value)}
                  className="w-full px-3 py-2 rounded-xl border border-slate-200 bg-white text-sm font-mono"
                >
                  <option value="custom">custom (Normalized JSON)</option>
                  <option value="linuxserver">linuxserver</option>
                  <option value="bigbear">bigbear</option>
                  <option value="official">official</option>
                </select>
              </label>

              <label className="inline-flex items-center gap-2 text-xs text-slate-700 cursor-pointer">
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={(e) => setEnabled(e.target.checked)}
                />
                <span>Enable repository immediately</span>
              </label>
            </div>

            <div className="px-5 py-3.5 border-t border-slate-200 bg-slate-50 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setModalOpen(false)}
                className="px-4 py-2 rounded-xl border border-slate-200 bg-white text-xs font-medium text-slate-700 cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold cursor-pointer"
              >
                {saving ? 'Saving...' : 'Save Repository'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
