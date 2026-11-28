import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  EyeOff,
  FileCode2,
  Pencil,
  Play,
  Plus,
  Rocket,
  Save,
  ShieldAlert,
  Sparkles,
  Trash2,
  X,
  XCircle,
} from 'lucide-react';
import { useMemo, useState } from 'react';
import { api, ApiError } from '../lib/api';
import {
  buildComposeYAMLClient,
  createEmptyAppConfig,
  resolveShareRoot,
  sanitizeSlug,
} from '../lib/compose';
import type { AppConfig, StoreSettings, ValidationResult } from '../types/api';
import { AppIcon } from './AppIcon';
import { YamlBlock } from './YamlBlock';

interface CustomAppBuilderProps {
  settings: StoreSettings;
  templates: AppConfig[];
  onRefreshTemplates: () => Promise<void>;
  onLaunchWizard: (config: AppConfig, repositoryLabel?: string) => void;
  onNotify: (kind: 'success' | 'error' | 'info', text: string) => void;
}

export function CustomAppBuilder({
  settings,
  templates,
  onRefreshTemplates,
  onLaunchWizard,
  onNotify,
}: CustomAppBuilderProps) {
  const [config, setConfig] = useState<AppConfig>(() => createEmptyAppConfig(settings));
  const [editingTemplateId, setEditingTemplateId] = useState<string | null>(null);
  const [commandText, setCommandText] = useState('');
  const [newDevice, setNewDevice] = useState('');
  const [newCapability, setNewCapability] = useState('');
  const [revealedSecrets, setRevealedSecrets] = useState<Record<number, boolean>>({});
  const [validation, setValidation] = useState<ValidationResult | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const shareOptions = useMemo(() => {
    const set = new Set<string>();
    if (settings.sharedFolderBase) set.add(settings.sharedFolderBase);
    for (const share of settings.availableShares || []) {
      if (share) set.add(share);
    }
    if (set.size === 0) set.add('/mnt/nas/docker');
    return Array.from(set);
  }, [settings]);

  const defaultShare = resolveShareRoot(settings);

  const handleReset = () => {
    setEditingTemplateId(null);
    setConfig(createEmptyAppConfig(settings));
    setCommandText('');
    setValidation(null);
    setPreviewOpen(false);
  };

  const handleValidateOrPreview = async (showPreview: boolean) => {
    setBusy(true);
    try {
      const res = await api.previewCompose(config);
      setValidation(res);
      if (showPreview) setPreviewOpen(true);
      if (res.valid) {
        onNotify(
          'success',
          res.issues.length > 0
            ? `Compose valid with ${res.issues.length} warning(s).`
            : 'Configuration validated cleanly.',
        );
      } else {
        onNotify('error', 'Validation found errors — review highlights below.');
      }
    } catch (err) {
      onNotify(
        'error',
        err instanceof Error ? err.message : 'Unable to validate configuration',
      );
    } finally {
      setBusy(false);
    }
  };

  const handleSaveTemplate = async () => {
    if (!config.image.trim()) {
      onNotify('error', 'Docker image is required before saving a template.');
      return;
    }
    setBusy(true);
    try {
      const payload: AppConfig = {
        ...config,
        name: sanitizeSlug(config.name || config.title || config.containerName),
        containerName: config.containerName || sanitizeSlug(config.title || config.image),
      };
      if (editingTemplateId) {
        await api.updateTemplate(editingTemplateId, payload);
        onNotify('success', `Updated template "${payload.title || payload.name}".`);
      } else {
        const saved = await api.createTemplate(payload);
        setEditingTemplateId(saved.id || null);
        onNotify('success', `Saved template "${saved.title || saved.name}" to SQLite store.`);
      }
      await onRefreshTemplates();
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Failed to save template',
      );
    } finally {
      setBusy(false);
    }
  };

  const handleLoadTemplate = (tpl: AppConfig) => {
    setEditingTemplateId(tpl.id || null);
    setConfig(structuredClone(tpl));
    setCommandText((tpl.command || []).join(' '));
    setValidation(null);
    setPreviewOpen(false);
  };

  const handleDeleteTemplate = async (tpl: AppConfig) => {
    if (!tpl.id) return;
    setBusy(true);
    try {
      await api.deleteTemplate(tpl.id);
      if (editingTemplateId === tpl.id) handleReset();
      await onRefreshTemplates();
      onNotify('info', `Deleted template "${tpl.title || tpl.name}".`);
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Failed to delete template',
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="grid grid-cols-1 xl:grid-cols-12 gap-6 items-start">
      {/* Left: Saved Custom Templates Library */}
      <aside className="xl:col-span-4 rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs space-y-4">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-bold text-slate-900">Saved Custom Templates</h2>
            <p className="text-xs text-slate-500">
              Persisted in SQLite across restarts ({templates.length})
            </p>
          </div>
          <button
            type="button"
            onClick={handleReset}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-xl bg-blue-50 hover:bg-blue-100 text-blue-700 text-xs font-medium cursor-pointer"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>New</span>
          </button>
        </div>

        {templates.length === 0 ? (
          <div className="rounded-xl border border-dashed border-slate-300 p-6 text-center space-y-1.5">
            <Sparkles className="w-5 h-5 text-slate-400 mx-auto" />
            <p className="text-xs font-medium text-slate-700">No custom templates saved yet</p>
            <p className="text-[11px] text-slate-500">
              Fill the UGOS Manual App form on the right and click <strong>Save Template</strong>.
            </p>
          </div>
        ) : (
          <div className="space-y-2.5">
            {templates.map((tpl) => {
              const active = tpl.id && editingTemplateId === tpl.id;
              return (
                <div
                  key={tpl.id || tpl.name}
                  className={`rounded-xl border p-3 transition-all space-y-2.5 ${
                    active
                      ? 'border-blue-400 bg-blue-50/40'
                      : 'border-slate-200 bg-slate-50/40 hover:border-slate-300'
                  }`}
                >
                  <div className="flex items-start gap-2.5">
                    <AppIcon src={tpl.iconUrl} name={tpl.title || tpl.name} size="sm" />
                    <div className="min-w-0 flex-1">
                      <p className="text-xs font-semibold text-slate-900 truncate">
                        {tpl.title || tpl.name}
                      </p>
                      <p className="text-[11px] font-mono text-slate-500 truncate">
                        {tpl.image}:{tpl.tag || 'latest'}
                      </p>
                    </div>
                  </div>
                  <div className="flex items-center justify-between gap-1.5 pt-1 border-t border-slate-200/60">
                    <div className="flex items-center gap-1">
                      <button
                        type="button"
                        onClick={() => handleLoadTemplate(tpl)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded-lg bg-white border border-slate-200 hover:bg-slate-100 text-[11px] font-medium text-slate-700 cursor-pointer"
                      >
                        <Pencil className="w-3 h-3" />
                        <span>Edit</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleDeleteTemplate(tpl)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded-lg bg-white border border-slate-200 hover:bg-rose-50 hover:text-rose-700 text-[11px] font-medium text-slate-600 cursor-pointer"
                      >
                        <Trash2 className="w-3 h-3" />
                        <span>Delete</span>
                      </button>
                    </div>
                    <button
                      type="button"
                      onClick={() => onLaunchWizard(tpl, 'Custom Template')}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[11px] font-medium cursor-pointer"
                    >
                      <Play className="w-3 h-3" />
                      <span>Install</span>
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </aside>

      {/* Right: UGOS Manual App Installation 17-Field Builder */}
      <section className="xl:col-span-8 rounded-2xl border border-slate-200/80 bg-white shadow-xs overflow-hidden">
        <div className="px-4 sm:px-6 py-3.5 sm:py-4 border-b border-slate-200/80 bg-slate-50/70 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <AppIcon src={config.iconUrl} name={config.title || config.image || 'App'} size="sm" />
            <div>
              <h1 className="text-base font-bold text-slate-900">
                {editingTemplateId ? `Edit Template: ${config.title || config.name}` : 'Custom App Builder'}
              </h1>
              <p className="text-xs text-slate-500">
                UGOS Manual Docker App Specification (all 17 configuration fields)
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => void handleValidateOrPreview(true)}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
            >
              <FileCode2 className="w-3.5 h-3.5" />
              <span>Preview Compose</span>
            </button>
            <button
              type="button"
              onClick={() => void handleValidateOrPreview(false)}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
            >
              <CheckCircle2 className="w-3.5 h-3.5 text-emerald-600" />
              <span>Validate</span>
            </button>
            <button
              type="button"
              onClick={() => void handleSaveTemplate()}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-xl bg-slate-900 hover:bg-slate-800 text-white text-xs font-medium cursor-pointer"
            >
              <Save className="w-3.5 h-3.5" />
              <span>{editingTemplateId ? 'Update Template' : 'Save Template'}</span>
            </button>
            <button
              type="button"
              onClick={() => onLaunchWizard(config, 'Custom App Builder')}
              className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold shadow-xs cursor-pointer"
            >
              <Rocket className="w-3.5 h-3.5" />
              <span>Install App</span>
            </button>
          </div>
        </div>

        <div className="p-4 sm:p-6 space-y-6">
          {/* Validation Messages */}
          {validation && validation.issues.length > 0 && (
            <div className="space-y-2">
              {validation.issues.map((issue, idx) => (
                <div
                  key={idx}
                  className={`rounded-xl border px-3.5 py-2.5 text-xs flex items-start gap-2 ${
                    issue.level === 'error'
                      ? 'border-rose-300 bg-rose-50 text-rose-800'
                      : 'border-amber-200 bg-amber-50 text-amber-800'
                  }`}
                >
                  {issue.level === 'error' ? (
                    <XCircle className="w-4 h-4 shrink-0 text-rose-600 mt-0.5" />
                  ) : (
                    <AlertTriangle className="w-4 h-4 shrink-0 text-amber-600 mt-0.5" />
                  )}
                  <span>
                    <strong className="uppercase mr-1">{issue.level}</strong>
                    <code className="font-mono mr-1">[{issue.field}]</code>
                    {issue.message}
                  </span>
                </div>
              ))}
            </div>
          )}

          {/* Fields 1-6 & 17: Image, Tag, Title, Icon URL, Web UI, Network, Container Name */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">1. Docker Image *</span>
              <input
                type="text"
                value={config.image}
                onChange={(e) => setConfig({ ...config, image: e.target.value })}
                placeholder="e.g. lscr.io/linuxserver/syncthing"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">2. Tag</span>
              <input
                type="text"
                value={config.tag}
                onChange={(e) => setConfig({ ...config, tag: e.target.value })}
                placeholder="latest"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">3. Title</span>
              <input
                type="text"
                value={config.title}
                onChange={(e) =>
                  setConfig({
                    ...config,
                    title: e.target.value,
                    name: sanitizeSlug(e.target.value),
                  })
                }
                placeholder="Syncthing"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm focus:border-blue-500 focus:outline-none"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">17. Container Name</span>
              <input
                type="text"
                value={config.containerName}
                onChange={(e) => setConfig({ ...config, containerName: e.target.value })}
                placeholder="syncthing"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">4. Icon URL</span>
              <input
                type="text"
                value={config.iconUrl}
                onChange={(e) => setConfig({ ...config, iconUrl: e.target.value })}
                placeholder="https://.../icon.png"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">5. Web UI URL</span>
              <input
                type="text"
                value={config.webUi}
                onChange={(e) => setConfig({ ...config, webUi: e.target.value })}
                placeholder="http://nas.local:8384"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">6. Network</span>
              <div className="flex gap-2">
                <select
                  value={
                    ['bridge', 'host', 'none'].includes(config.networkMode)
                      ? config.networkMode
                      : 'custom'
                  }
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      networkMode: e.target.value === 'custom' ? 'ugos_net' : e.target.value,
                    })
                  }
                  className="px-3 py-2 rounded-xl border border-slate-200 bg-white text-sm font-mono"
                >
                  <option value="bridge">bridge</option>
                  <option value="host">host</option>
                  <option value="none">none</option>
                  <option value="custom">custom</option>
                </select>
                {!['bridge', 'host', 'none'].includes(config.networkMode) && (
                  <input
                    type="text"
                    value={config.networkMode}
                    onChange={(e) => setConfig({ ...config, networkMode: e.target.value })}
                    placeholder="custom_net"
                    className="flex-1 px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
                  />
                )}
              </div>
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">15. Restart Policy</span>
              <select
                value={config.restartPolicy}
                onChange={(e) => setConfig({ ...config, restartPolicy: e.target.value })}
                className="w-full px-3 py-2 rounded-xl border border-slate-200 bg-white text-sm font-mono"
              >
                <option value="unless-stopped">unless-stopped</option>
                <option value="always">always</option>
                <option value="on-failure">on-failure</option>
                <option value="no">no</option>
              </select>
            </label>
          </div>

          {/* 7. Ports */}
          <div className="space-y-2.5 pt-2 border-t border-slate-100">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-slate-800">7. Ports</span>
              <button
                type="button"
                onClick={() =>
                  setConfig({
                    ...config,
                    ports: [
                      ...config.ports,
                      { hostPort: 8080, containerPort: 80, protocol: 'tcp' },
                    ],
                  })
                }
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-slate-100 hover:bg-slate-200 text-xs font-medium text-slate-700 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>Add Port</span>
              </button>
            </div>
            {config.ports.map((p, idx) => (
              <div key={idx} className="grid grid-cols-2 sm:grid-cols-12 gap-2 items-center rounded-xl sm:rounded-none border sm:border-0 border-slate-200/80 p-2.5 sm:p-0 bg-slate-50/50 sm:bg-transparent">
                <input
                  type="number"
                  value={p.hostPort}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      ports: config.ports.map((item, i) =>
                        i === idx ? { ...item, hostPort: Number(e.target.value) || 0 } : item,
                      ),
                    })
                  }
                  placeholder="Host"
                  className="col-span-1 sm:col-span-4 px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                />
                <input
                  type="number"
                  value={p.containerPort}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      ports: config.ports.map((item, i) =>
                        i === idx ? { ...item, containerPort: Number(e.target.value) || 0 } : item,
                      ),
                    })
                  }
                  placeholder="Container"
                  className="col-span-1 sm:col-span-4 px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                />
                <select
                  value={p.protocol}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      ports: config.ports.map((item, i) =>
                        i === idx ? { ...item, protocol: e.target.value } : item,
                      ),
                    })
                  }
                  className="col-span-1 sm:col-span-3 px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs uppercase font-mono"
                >
                  <option value="tcp">TCP</option>
                  <option value="udp">UDP</option>
                </select>
                <button
                  type="button"
                  onClick={() =>
                    setConfig({
                      ...config,
                      ports: config.ports.filter((_, i) => i !== idx),
                    })
                  }
                  className="col-span-1 flex justify-end sm:justify-center text-slate-400 hover:text-rose-600 cursor-pointer"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>

          {/* 8. Volumes */}
          <div className="space-y-2.5 pt-2 border-t border-slate-100">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-slate-800">8. Volumes</span>
              <button
                type="button"
                onClick={() =>
                  setConfig({
                    ...config,
                    volumes: [
                      ...config.volumes,
                      {
                        sharedFolder: defaultShare,
                        hostPath: `${defaultShare}/${sanitizeSlug(config.name)}/data`,
                        containerPath: '/data',
                        readOnly: false,
                      },
                    ],
                  })
                }
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-slate-100 hover:bg-slate-200 text-xs font-medium text-slate-700 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>Add Volume</span>
              </button>
            </div>
            {config.volumes.map((v, idx) => (
              <div key={idx} className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center">
                <select
                  value={shareOptions.includes(v.sharedFolder || '') ? v.sharedFolder : shareOptions[0]}
                  onChange={(e) => {
                    const base = e.target.value.replace(/\/+$/, '');
                    const leaf = v.containerPath.split('/').filter(Boolean).pop() || 'data';
                    setConfig({
                      ...config,
                      volumes: config.volumes.map((item, i) =>
                        i === idx
                          ? {
                              ...item,
                              sharedFolder: base,
                              hostPath: `${base}/${sanitizeSlug(config.name)}/${leaf}`,
                            }
                          : item,
                      ),
                    });
                  }}
                  className="sm:col-span-3 px-2 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                >
                  {shareOptions.map((share) => (
                    <option key={share} value={share}>
                      {share}
                    </option>
                  ))}
                </select>
                <input
                  type="text"
                  value={v.hostPath}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      volumes: config.volumes.map((item, i) =>
                        i === idx ? { ...item, hostPath: e.target.value } : item,
                      ),
                    })
                  }
                  placeholder="Host Path"
                  className="sm:col-span-4 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                />
                <input
                  type="text"
                  value={v.containerPath}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      volumes: config.volumes.map((item, i) =>
                        i === idx ? { ...item, containerPath: e.target.value } : item,
                      ),
                    })
                  }
                  placeholder="/config"
                  className="sm:col-span-3 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                />
                <div className="sm:col-span-2 flex items-center justify-between gap-2">
                  <label className="inline-flex items-center gap-1 text-[11px] text-slate-600 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={v.readOnly}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          volumes: config.volumes.map((item, i) =>
                            i === idx ? { ...item, readOnly: e.target.checked } : item,
                          ),
                        })
                      }
                    />
                    <span>RO</span>
                  </label>
                  <button
                    type="button"
                    onClick={() =>
                      setConfig({
                        ...config,
                        volumes: config.volumes.filter((_, i) => i !== idx),
                      })
                    }
                    className="text-slate-400 hover:text-rose-600 cursor-pointer"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>

          {/* 9. Environment Variables */}
          <div className="space-y-2.5 pt-2 border-t border-slate-100">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-slate-800">9. Environment Variables</span>
              <button
                type="button"
                onClick={() =>
                  setConfig({
                    ...config,
                    environment: [...config.environment, { key: '', value: '', isSecret: false }],
                  })
                }
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-slate-100 hover:bg-slate-200 text-xs font-medium text-slate-700 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
                <span>Add Variable</span>
              </button>
            </div>
            {config.environment.map((env, idx) => {
              const revealed = Boolean(revealedSecrets[idx]);
              return (
                <div key={idx} className="grid grid-cols-1 sm:grid-cols-12 gap-2 items-center rounded-xl sm:rounded-none border sm:border-0 border-slate-200/80 p-2.5 sm:p-0 bg-slate-50/50 sm:bg-transparent">
                  <input
                    type="text"
                    value={env.key}
                    onChange={(e) =>
                      setConfig({
                        ...config,
                        environment: config.environment.map((item, i) =>
                          i === idx ? { ...item, key: e.target.value } : item,
                        ),
                      })
                    }
                    placeholder="KEY"
                    className="sm:col-span-4 px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                  />
                  <div className="sm:col-span-5 relative flex items-center">
                    <input
                      type={env.isSecret && !revealed ? 'password' : 'text'}
                      value={env.value}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          environment: config.environment.map((item, i) =>
                            i === idx ? { ...item, value: e.target.value } : item,
                          ),
                        })
                      }
                      placeholder="Value"
                      className="w-full pl-2.5 pr-7 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                    />
                    {env.isSecret && (
                      <button
                        type="button"
                        onClick={() =>
                          setRevealedSecrets((prev) => ({ ...prev, [idx]: !prev[idx] }))
                        }
                        className="absolute right-2 text-slate-400 hover:text-slate-600 cursor-pointer"
                      >
                        {revealed ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                      </button>
                    )}
                  </div>
                  <label className="sm:col-span-2 inline-flex items-center gap-1 text-[11px] text-slate-600 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={Boolean(env.isSecret)}
                      onChange={(e) =>
                        setConfig({
                          ...config,
                          environment: config.environment.map((item, i) =>
                            i === idx ? { ...item, isSecret: e.target.checked } : item,
                          ),
                        })
                      }
                    />
                    <span>Secret</span>
                  </label>
                  <button
                    type="button"
                    onClick={() =>
                      setConfig({
                        ...config,
                        environment: config.environment.filter((_, i) => i !== idx),
                      })
                    }
                    className="col-span-1 flex justify-center text-slate-400 hover:text-rose-600 cursor-pointer"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              );
            })}
          </div>

          {/* 10, 11, 12, 13, 14, 16: Devices, Command, Privileges, Memory, CPU Shares, Capabilities */}
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2 border-t border-slate-100">
            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">11. Container Command</span>
              <input
                type="text"
                value={commandText}
                onChange={(e) => {
                  setCommandText(e.target.value);
                  setConfig({
                    ...config,
                    command: e.target.value.trim() ? e.target.value.trim().split(/\s+/) : [],
                  });
                }}
                placeholder="Optional cmd args"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-xs font-mono"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">13. Memory Limit</span>
              <input
                type="text"
                value={config.memoryLimit}
                onChange={(e) => setConfig({ ...config, memoryLimit: e.target.value })}
                placeholder="e.g. 1g"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-xs font-mono"
              />
            </label>

            <label className="space-y-1">
              <span className="text-xs font-medium text-slate-700">14. CPU Shares</span>
              <input
                type="number"
                min={0}
                value={config.cpuShares || ''}
                onChange={(e) =>
                  setConfig({ ...config, cpuShares: Number(e.target.value) || 0 })
                }
                placeholder="1024"
                className="w-full px-3 py-2 rounded-xl border border-slate-200 text-xs font-mono"
              />
            </label>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {/* 10. Devices */}
            <div className="rounded-xl border border-slate-200 p-3.5 space-y-2">
              <span className="text-xs font-semibold text-slate-800 block">10. Devices</span>
              <div className="flex gap-2">
                <input
                  type="text"
                  value={newDevice}
                  onChange={(e) => setNewDevice(e.target.value)}
                  placeholder="/dev/dri:/dev/dri"
                  className="flex-1 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                />
                <button
                  type="button"
                  onClick={() => {
                    if (!newDevice.trim()) return;
                    setConfig({ ...config, devices: [...config.devices, newDevice.trim()] });
                    setNewDevice('');
                  }}
                  className="px-3 py-1.5 rounded-lg bg-slate-900 text-white text-xs font-medium cursor-pointer"
                >
                  Add
                </button>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {config.devices.map((dev, idx) => (
                  <span
                    key={`${dev}-${idx}`}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-100 text-xs font-mono text-slate-700"
                  >
                    {dev}
                    <button
                      type="button"
                      onClick={() =>
                        setConfig({
                          ...config,
                          devices: config.devices.filter((_, i) => i !== idx),
                        })
                      }
                      className="text-slate-400 hover:text-rose-600 cursor-pointer"
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </span>
                ))}
              </div>
            </div>

            {/* 16. Container Capabilities */}
            <div className="rounded-xl border border-slate-200 p-3.5 space-y-2">
              <span className="text-xs font-semibold text-slate-800 block">
                16. Container Capabilities
              </span>
              <div className="flex gap-2">
                <input
                  type="text"
                  value={newCapability}
                  onChange={(e) => setNewCapability(e.target.value)}
                  placeholder="NET_ADMIN"
                  className="flex-1 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                />
                <button
                  type="button"
                  onClick={() => {
                    if (!newCapability.trim()) return;
                    setConfig({
                      ...config,
                      capabilities: [
                        ...config.capabilities,
                        newCapability.trim().toUpperCase(),
                      ],
                    });
                    setNewCapability('');
                  }}
                  className="px-3 py-1.5 rounded-lg bg-slate-900 text-white text-xs font-medium cursor-pointer"
                >
                  Add
                </button>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {config.capabilities.map((cap, idx) => (
                  <span
                    key={`${cap}-${idx}`}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-100 text-xs font-mono text-slate-700"
                  >
                    {cap}
                    <button
                      type="button"
                      onClick={() =>
                        setConfig({
                          ...config,
                          capabilities: config.capabilities.filter((_, i) => i !== idx),
                        })
                      }
                      className="text-slate-400 hover:text-rose-600 cursor-pointer"
                    >
                      <X className="w-3 h-3" />
                    </button>
                  </span>
                ))}
              </div>
            </div>
          </div>

          {/* 12. Privileges */}
          <div
            className={`rounded-xl border p-3.5 flex items-center justify-between gap-4 ${
              config.privileged ? 'border-amber-300 bg-amber-50/70' : 'border-slate-200 bg-slate-50/50'
            }`}
          >
            <div className="flex items-start gap-2.5">
              <ShieldAlert
                className={`w-4 h-4 mt-0.5 ${config.privileged ? 'text-amber-600' : 'text-slate-400'}`}
              />
              <div>
                <p className="text-xs font-semibold text-slate-900">12. Privileges (Privileged Mode)</p>
                <p className="text-[11px] text-slate-500">
                  Grants extended host capabilities. Keep disabled unless explicitly required.
                </p>
              </div>
            </div>
            <input
              type="checkbox"
              checked={config.privileged}
              onChange={(e) => setConfig({ ...config, privileged: e.target.checked })}
              className="w-4 h-4 cursor-pointer"
            />
          </div>

          {previewOpen && (
            <YamlBlock
              title={`${sanitizeSlug(config.name || 'custom-app')}/docker-compose.yml`}
              content={validation?.composeYaml || buildComposeYAMLClient(config)}
            />
          )}
        </div>
      </section>
    </div>
  );
}
