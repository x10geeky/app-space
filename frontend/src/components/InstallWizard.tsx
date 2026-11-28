import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Cpu,
  Eye,
  EyeOff,
  FolderOpen,
  HardDrive,
  KeyRound,
  Loader2,
  Network,
  Plus,
  Rocket,
  ShieldAlert,
  Sliders,
  Trash2,
  X,
  XCircle,
} from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { api, ApiError } from '../lib/api';
import { buildComposeYAMLClient, resolveShareRoot, sanitizeSlug } from '../lib/compose';
import type {
  AppConfig,
  InstalledApp,
  StoreSettings,
  ValidationResult,
} from '../types/api';
import { AppIcon } from './AppIcon';
import { YamlBlock } from './YamlBlock';

interface InstallWizardProps {
  initialConfig: AppConfig;
  repositoryLabel?: string;
  versionLabel?: string;
  settings: StoreSettings;
  installedApps: InstalledApp[];
  onClose: () => void;
  onDeployed: (installed: InstalledApp) => void;
}

const STEPS = [
  { id: 1, title: 'Basic Info', icon: Sliders },
  { id: 2, title: 'Storage', icon: FolderOpen },
  { id: 3, title: 'Ports', icon: Network },
  { id: 4, title: 'Environment', icon: KeyRound },
  { id: 5, title: 'Advanced', icon: Cpu },
  { id: 6, title: 'Review & Deploy', icon: Rocket },
] as const;

const STANDARD_NETWORKS = ['bridge', 'host', 'none'];

export function InstallWizard({
  initialConfig,
  repositoryLabel,
  versionLabel,
  settings,
  installedApps,
  onClose,
  onDeployed,
}: InstallWizardProps) {
  const [step, setStep] = useState<number>(1);
  const [config, setConfig] = useState<AppConfig>(() => structuredClone(initialConfig));
  const [customNetwork, setCustomNetwork] = useState<boolean>(
    !STANDARD_NETWORKS.includes(initialConfig.networkMode || 'bridge'),
  );
  const [revealedSecrets, setRevealedSecrets] = useState<Record<number, boolean>>({});
  const [commandInput, setCommandInput] = useState<string>(
    (initialConfig.command || []).join(' '),
  );
  const [newCapability, setNewCapability] = useState('');
  const [newDevice, setNewDevice] = useState('');

  const [validation, setValidation] = useState<ValidationResult | null>(null);
  const [validating, setValidating] = useState(false);

  const [deployState, setDeployState] = useState<
    'idle' | 'pulling' | 'starting' | 'success' | 'error'
  >('idle');
  const [deployError, setDeployError] = useState<string>('');
  const [deployedApp, setDeployedApp] = useState<InstalledApp | null>(null);

  const shareOptions = useMemo(() => {
    const list = new Set<string>();
    if (settings.sharedFolderBase) list.add(settings.sharedFolderBase);
    for (const share of settings.availableShares || []) {
      if (share) list.add(share);
    }
    if (list.size === 0) list.add('/mnt/nas/docker');
    return Array.from(list);
  }, [settings]);

  // Used host ports from currently installed containers
  const usedPortOwners = useMemo(() => {
    const map = new Map<number, string>();
    for (const app of installedApps) {
      for (const p of app.config?.ports || []) {
        if (p.hostPort > 0) {
          map.set(p.hostPort, app.title || app.name);
        }
      }
    }
    return map;
  }, [installedApps]);

  const livePortConflicts = useMemo(() => {
    const conflicts: Record<number, string> = {};
    if (config.networkMode === 'host') return conflicts;
    const seen = new Map<string, number>();
    config.ports.forEach((p, idx) => {
      if (!p.hostPort || p.hostPort < 1 || p.hostPort > 65535) {
        conflicts[idx] = 'Host port must be 1–65535';
        return;
      }
      if (!p.containerPort || p.containerPort < 1 || p.containerPort > 65535) {
        conflicts[idx] = 'Container port must be 1–65535';
        return;
      }
      const key = `${p.hostPort}/${p.protocol || 'tcp'}`;
      if (seen.has(key)) {
        conflicts[idx] = `Duplicate host port ${key} in this app`;
      } else {
        seen.set(key, idx);
      }
      const owner = usedPortOwners.get(p.hostPort);
      if (owner) {
        conflicts[idx] = `Port ${p.hostPort} is already used by ${owner}`;
      }
    });
    return conflicts;
  }, [config.ports, config.networkMode, usedPortOwners]);

  const runPreviewValidation = async (currentCfg: AppConfig) => {
    setValidating(true);
    try {
      const result = await api.previewCompose(currentCfg);
      setValidation(result);
    } catch (err) {
      setValidation({
        valid: false,
        issues: [
          {
            level: 'error',
            field: 'compose',
            message: err instanceof Error ? err.message : 'Validation request failed',
          },
        ],
        composeYaml: buildComposeYAMLClient(currentCfg),
      });
    } finally {
      setValidating(false);
    }
  };

  useEffect(() => {
    if (step === 6) {
      void runPreviewValidation(config);
    }
  }, [step]);

  const handleDeploy = async () => {
    setDeployState('pulling');
    setDeployError('');
    try {
      const latestValidation = await api.previewCompose(config);
      setValidation(latestValidation);
      if (!latestValidation.valid) {
        setDeployState('error');
        setDeployError('Please fix validation errors before deploying.');
        return;
      }

      setDeployState('starting');
      const created = await api.deployApp({
        config: { ...config, composeYaml: latestValidation.composeYaml },
        repository: repositoryLabel || config.repositoryId || 'Community Store',
        version: versionLabel || config.tag || 'latest',
      });
      setDeployedApp(created);
      setDeployState('success');
      onDeployed(created);
    } catch (err) {
      setDeployState('error');
      if (err instanceof ApiError) {
        setDeployError(`${err.message} (HTTP ${err.status})`);
      } else {
        setDeployError(err instanceof Error ? err.message : 'Deployment failed');
      }
    }
  };

  const defaultShare = resolveShareRoot(settings);

  const tzEntry = config.environment.find((e) => e.key === 'TZ');
  const puidEntry = config.environment.find((e) => e.key === 'PUID');
  const pgidEntry = config.environment.find((e) => e.key === 'PGID');

  const upsertEnvKey = (key: string, value: string, label?: string) => {
    setConfig((prev) => {
      const exists = prev.environment.some((e) => e.key === key);
      const nextEnv = exists
        ? prev.environment.map((e) => (e.key === key ? { ...e, value } : e))
        : [...prev.environment, { key, value, label: label || key }];
      return { ...prev, environment: nextEnv };
    });
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-[2px] flex items-center justify-center p-2 sm:p-4">
      <div className="w-full max-w-4xl max-h-[95vh] sm:max-h-[92vh] bg-white rounded-xl sm:rounded-2xl border border-slate-200 shadow-2xl flex flex-col overflow-hidden">
        {/* Header */}
        <div className="px-4 sm:px-6 py-3.5 sm:py-4 border-b border-slate-200 bg-slate-50/80 flex items-center justify-between gap-3 sm:gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <AppIcon src={config.iconUrl} name={config.title || config.name} size="sm" />
            <div className="min-w-0">
              <h2 className="text-base font-bold text-slate-900 truncate">
                Install {config.title || config.name}
              </h2>
              <p className="text-xs text-slate-500 font-mono truncate">
                {config.image}:{config.tag || 'latest'}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-xl text-slate-400 hover:text-slate-700 hover:bg-slate-200/60 cursor-pointer"
            aria-label="Close wizard"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* 6-Step Progress Bar */}
        <div className="px-4 sm:px-6 py-2.5 sm:py-3 border-b border-slate-200/80 bg-white overflow-x-auto">
          <div className="flex items-center justify-between gap-2 min-w-[580px]">
            {STEPS.map((s) => {
              const Icon = s.icon;
              const isCurrent = step === s.id;
              const isDone = step > s.id || deployState === 'success';
              return (
                <button
                  key={s.id}
                  type="button"
                  onClick={() => deployState === 'idle' && setStep(s.id)}
                  className={`flex items-center gap-2 px-3 py-1.5 rounded-xl text-xs font-medium transition-all cursor-pointer ${
                    isCurrent
                      ? 'bg-blue-600 text-white shadow-xs'
                      : isDone
                        ? 'bg-emerald-50 text-emerald-700 border border-emerald-200'
                        : 'bg-slate-100 text-slate-500 hover:bg-slate-200/70'
                  }`}
                >
                  {isDone && !isCurrent ? (
                    <Check className="w-3.5 h-3.5" />
                  ) : (
                    <Icon className="w-3.5 h-3.5" />
                  )}
                  <span>
                    {s.id}. {s.title}
                  </span>
                </button>
              );
            })}
          </div>
        </div>

        {/* Step Content */}
        <div className="flex-1 overflow-y-auto p-4 sm:p-6 space-y-5">
          {/* STEP 1: Basic Info */}
          {step === 1 && (
            <div className="space-y-4">
              <div>
                <h3 className="text-sm font-semibold text-slate-900">Step 1 — Basic Information</h3>
                <p className="text-xs text-slate-500">
                  Set application identity, container image tag, and Docker network mode.
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Application Title</span>
                  <input
                    type="text"
                    value={config.title}
                    onChange={(e) => setConfig({ ...config, title: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm focus:border-blue-500 focus:outline-none"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">App Slug / Service Name</span>
                  <input
                    type="text"
                    value={config.name}
                    onChange={(e) => setConfig({ ...config, name: sanitizeSlug(e.target.value) })}
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Container Name</span>
                  <input
                    type="text"
                    value={config.containerName}
                    onChange={(e) => setConfig({ ...config, containerName: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Web UI URL (Optional)</span>
                  <input
                    type="text"
                    value={config.webUi}
                    onChange={(e) => setConfig({ ...config, webUi: e.target.value })}
                    placeholder="http://nas.local:8080"
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Docker Image</span>
                  <input
                    type="text"
                    value={config.image}
                    onChange={(e) => setConfig({ ...config, image: e.target.value })}
                    placeholder="lscr.io/linuxserver/jellyfin"
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Image Tag</span>
                  <input
                    type="text"
                    value={config.tag}
                    onChange={(e) => setConfig({ ...config, tag: e.target.value })}
                    placeholder="latest"
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                  />
                </label>
              </div>

              <div className="space-y-2 pt-2">
                <span className="text-xs font-medium text-slate-700 block">Network Mode</span>
                <div className="flex flex-wrap gap-2">
                  {STANDARD_NETWORKS.map((mode) => (
                    <button
                      key={mode}
                      type="button"
                      onClick={() => {
                        setCustomNetwork(false);
                        setConfig({ ...config, networkMode: mode });
                      }}
                      className={`px-3.5 py-2 rounded-xl border text-xs font-medium font-mono cursor-pointer ${
                        !customNetwork && config.networkMode === mode
                          ? 'bg-blue-50 border-blue-500 text-blue-700'
                          : 'bg-white border-slate-200 text-slate-600 hover:bg-slate-50'
                      }`}
                    >
                      {mode}
                    </button>
                  ))}
                  <button
                    type="button"
                    onClick={() => setCustomNetwork(true)}
                    className={`px-3.5 py-2 rounded-xl border text-xs font-medium cursor-pointer ${
                      customNetwork
                        ? 'bg-blue-50 border-blue-500 text-blue-700'
                        : 'bg-white border-slate-200 text-slate-600 hover:bg-slate-50'
                    }`}
                  >
                    Custom Network
                  </button>
                </div>

                {customNetwork && (
                  <input
                    type="text"
                    value={config.networkMode}
                    onChange={(e) => setConfig({ ...config, networkMode: e.target.value })}
                    placeholder="e.g. media_net"
                    className="mt-2 w-full sm:w-72 px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono focus:border-blue-500 focus:outline-none"
                  />
                )}

                {config.networkMode === 'host' && (
                  <div className="flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800">
                    <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-amber-600" />
                    <span>
                      <strong>Host networking</strong> shares the NAS host network namespace directly.
                      Container ports bind straight to host interfaces.
                    </span>
                  </div>
                )}
              </div>
            </div>
          )}

          {/* STEP 2: Storage */}
          {step === 2 && (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-4">
                <div>
                  <h3 className="text-sm font-semibold text-slate-900">
                    Step 2 — UGOS Shared Folder &amp; Volume Mappings
                  </h3>
                  <p className="text-xs text-slate-500">
                    Bind container storage to detected UGOS shared folders. Do not point app media inside{' '}
                    <code className="font-mono">ugos-community-store</code>.
                  </p>
                </div>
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
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-blue-50 hover:bg-blue-100 text-blue-700 text-xs font-medium cursor-pointer shrink-0"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>Add Volume</span>
                </button>
              </div>

              {config.volumes.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-300 p-6 text-center text-xs text-slate-500">
                  No persistent volume mappings configured. Add one if this app needs saved state.
                </div>
              ) : (
                <div className="space-y-3">
                  {config.volumes.map((vol, idx) => (
                    <div
                      key={idx}
                      className="rounded-xl border border-slate-200 p-3.5 bg-slate-50/50 space-y-3"
                    >
                      <div className="grid grid-cols-1 md:grid-cols-12 gap-3 items-end">
                        <label className="md:col-span-3 space-y-1">
                          <span className="text-[11px] font-medium text-slate-600 flex items-center gap-1">
                            <HardDrive className="w-3 h-3" />
                            UGOS Shared Folder
                          </span>
                          <select
                            value={
                              shareOptions.includes(vol.sharedFolder || '')
                                ? vol.sharedFolder
                                : shareOptions[0]
                            }
                            onChange={(e) => {
                              const nextShare = e.target.value;
                              const leaf = vol.containerPath.split('/').filter(Boolean).pop() || 'data';
                              const nextHost = `${nextShare.replace(/\/+$/, '')}/${sanitizeSlug(config.name)}/${leaf}`;
                              setConfig((prev) => ({
                                ...prev,
                                volumes: prev.volumes.map((item, i) =>
                                  i === idx
                                    ? { ...item, sharedFolder: nextShare, hostPath: nextHost }
                                    : item,
                                ),
                              }));
                            }}
                            className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                          >
                            {shareOptions.map((share) => (
                              <option key={share} value={share}>
                                {share}
                              </option>
                            ))}
                          </select>
                        </label>

                        <label className="md:col-span-4 space-y-1">
                          <span className="text-[11px] font-medium text-slate-600">Host Path</span>
                          <input
                            type="text"
                            value={vol.hostPath}
                            onChange={(e) =>
                              setConfig((prev) => ({
                                ...prev,
                                volumes: prev.volumes.map((item, i) =>
                                  i === idx ? { ...item, hostPath: e.target.value } : item,
                                ),
                              }))
                            }
                            className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                          />
                        </label>

                        <label className="md:col-span-3 space-y-1">
                          <span className="text-[11px] font-medium text-slate-600">Container Path</span>
                          <input
                            type="text"
                            value={vol.containerPath}
                            onChange={(e) =>
                              setConfig((prev) => ({
                                ...prev,
                                volumes: prev.volumes.map((item, i) =>
                                  i === idx ? { ...item, containerPath: e.target.value } : item,
                                ),
                              }))
                            }
                            className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                          />
                        </label>

                        <div className="md:col-span-2 flex items-center justify-between gap-2 pb-1">
                          <label className="inline-flex items-center gap-1.5 text-xs text-slate-700 cursor-pointer">
                            <input
                              type="checkbox"
                              checked={vol.readOnly}
                              onChange={(e) =>
                                setConfig((prev) => ({
                                  ...prev,
                                  volumes: prev.volumes.map((item, i) =>
                                    i === idx ? { ...item, readOnly: e.target.checked } : item,
                                  ),
                                }))
                              }
                              className="rounded border-slate-300"
                            />
                            <span>Read-only</span>
                          </label>
                          <button
                            type="button"
                            onClick={() =>
                              setConfig((prev) => ({
                                ...prev,
                                volumes: prev.volumes.filter((_, i) => i !== idx),
                              }))
                            }
                            className="p-1.5 rounded-lg text-slate-400 hover:text-rose-600 hover:bg-rose-50 cursor-pointer"
                            aria-label="Remove volume"
                          >
                            <Trash2 className="w-4 h-4" />
                          </button>
                        </div>
                      </div>

                      {!vol.readOnly && (
                        <div className="flex flex-wrap items-center gap-2 pt-2 border-t border-slate-200/70">
                          <span className="text-[11px] font-medium text-slate-600">
                            Folder Owner (UID:GID):
                          </span>
                          <select
                            value={
                              !vol.chown
                                ? ''
                                : vol.chown === '1000:1000'
                                  ? '1000:1000'
                                  : 'custom'
                            }
                            onChange={(e) => {
                              const next = e.target.value === 'custom' ? '1000:1000' : e.target.value;
                              setConfig((prev) => ({
                                ...prev,
                                volumes: prev.volumes.map((item, i) =>
                                  i === idx ? { ...item, chown: next || undefined } : item,
                                ),
                              }));
                            }}
                            className="px-2.5 py-1 rounded-lg border border-slate-200 bg-white text-xs text-slate-700 cursor-pointer"
                          >
                            <option value="">Default (root)</option>
                            <option value="1000:1000">1000:1000 (Non-root container user)</option>
                            <option value="custom">Custom UID:GID</option>
                          </select>
                          {vol.chown && (
                            <input
                              type="text"
                              value={vol.chown}
                              onChange={(e) =>
                                setConfig((prev) => ({
                                  ...prev,
                                  volumes: prev.volumes.map((item, i) =>
                                    i === idx ? { ...item, chown: e.target.value } : item,
                                  ),
                                }))
                              }
                              placeholder="1000:1000"
                              className="w-28 px-2.5 py-1 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                            />
                          )}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* STEP 3: Ports */}
          {step === 3 && (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-4">
                <div>
                  <h3 className="text-sm font-semibold text-slate-900">
                    Step 3 — Port Mappings &amp; Conflict Check
                  </h3>
                  <p className="text-xs text-slate-500">
                    Host ports are validated live against currently deployed containers.
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() =>
                    setConfig({
                      ...config,
                      ports: [
                        ...config.ports,
                        { hostPort: 8081, containerPort: 80, protocol: 'tcp', description: '' },
                      ],
                    })
                  }
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-blue-50 hover:bg-blue-100 text-blue-700 text-xs font-medium cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>Add Port</span>
                </button>
              </div>

              {config.networkMode === 'host' && (
                <div className="rounded-xl border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800">
                  Port forwarding rules are ignored while Network Mode is set to <code className="font-mono">host</code>.
                </div>
              )}

              {config.ports.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-300 p-6 text-center text-xs text-slate-500">
                  No port mappings configured.
                </div>
              ) : (
                <div className="space-y-2.5">
                  {config.ports.map((port, idx) => {
                    const conflictMsg = livePortConflicts[idx];
                    return (
                      <div
                        key={idx}
                        className={`rounded-xl border p-3 ${
                          conflictMsg ? 'border-rose-300 bg-rose-50/50' : 'border-slate-200 bg-slate-50/40'
                        }`}
                      >
                        <div className="grid grid-cols-2 sm:grid-cols-12 gap-3 items-end">
                          <label className="sm:col-span-3 space-y-1">
                            <span className="text-[11px] font-medium text-slate-600">Host Port</span>
                            <input
                              type="number"
                              min={1}
                              max={65535}
                              value={port.hostPort}
                              onChange={(e) =>
                                setConfig((prev) => ({
                                  ...prev,
                                  ports: prev.ports.map((item, i) =>
                                    i === idx ? { ...item, hostPort: Number(e.target.value) || 0 } : item,
                                  ),
                                }))
                              }
                              className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                            />
                          </label>

                          <label className="sm:col-span-3 space-y-1">
                            <span className="text-[11px] font-medium text-slate-600">Container Port</span>
                            <input
                              type="number"
                              min={1}
                              max={65535}
                              value={port.containerPort}
                              onChange={(e) =>
                                setConfig((prev) => ({
                                  ...prev,
                                  ports: prev.ports.map((item, i) =>
                                    i === idx
                                      ? { ...item, containerPort: Number(e.target.value) || 0 }
                                      : item,
                                  ),
                                }))
                              }
                              className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                            />
                          </label>

                          <label className="sm:col-span-2 space-y-1">
                            <span className="text-[11px] font-medium text-slate-600">Protocol</span>
                            <select
                              value={port.protocol || 'tcp'}
                              onChange={(e) =>
                                setConfig((prev) => ({
                                  ...prev,
                                  ports: prev.ports.map((item, i) =>
                                    i === idx ? { ...item, protocol: e.target.value } : item,
                                  ),
                                }))
                              }
                              className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs uppercase font-mono"
                            >
                              <option value="tcp">TCP</option>
                              <option value="udp">UDP</option>
                            </select>
                          </label>

                          <label className="col-span-2 sm:col-span-3 space-y-1">
                            <span className="text-[11px] font-medium text-slate-600">Description</span>
                            <input
                              type="text"
                              value={port.description || ''}
                              onChange={(e) =>
                                setConfig((prev) => ({
                                  ...prev,
                                  ports: prev.ports.map((item, i) =>
                                    i === idx ? { ...item, description: e.target.value } : item,
                                  ),
                                }))
                              }
                              placeholder="Web UI"
                              className="w-full px-2.5 py-2 rounded-lg border border-slate-200 bg-white text-xs"
                            />
                          </label>

                          <div className="sm:col-span-1 flex justify-end pb-1">
                            <button
                              type="button"
                              onClick={() =>
                                setConfig((prev) => ({
                                  ...prev,
                                  ports: prev.ports.filter((_, i) => i !== idx),
                                }))
                              }
                              className="p-1.5 rounded-lg text-slate-400 hover:text-rose-600 hover:bg-rose-100 cursor-pointer"
                              aria-label="Remove port"
                            >
                              <Trash2 className="w-4 h-4" />
                            </button>
                          </div>
                        </div>

                        {conflictMsg && (
                          <p className="mt-2 text-xs text-rose-700 font-medium flex items-center gap-1.5">
                            <XCircle className="w-3.5 h-3.5" />
                            <span>{conflictMsg}</span>
                          </p>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* STEP 4: Environment */}
          {step === 4 && (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-4">
                <div>
                  <h3 className="text-sm font-semibold text-slate-900">
                    Step 4 — Environment, Secrets &amp; Identity
                  </h3>
                  <p className="text-xs text-slate-500">
                    Configure TZ, PUID/PGID permissions, and sensitive keys with masked inputs.
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() =>
                    setConfig({
                      ...config,
                      environment: [
                        ...config.environment,
                        { key: '', value: '', isSecret: false },
                      ],
                    })
                  }
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-blue-50 hover:bg-blue-100 text-blue-700 text-xs font-medium cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>Add Variable</span>
                </button>
              </div>

              {/* Quick PUID / PGID / TZ cards */}
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 rounded-xl border border-slate-200 bg-slate-50/70 p-3.5">
                <label className="space-y-1">
                  <span className="text-[11px] font-medium text-slate-600">Time Zone (TZ)</span>
                  <input
                    type="text"
                    value={tzEntry?.value ?? settings.defaultTz}
                    onChange={(e) => upsertEnvKey('TZ', e.target.value, 'Time Zone')}
                    className="w-full px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                  />
                </label>
                <label className="space-y-1">
                  <span className="text-[11px] font-medium text-slate-600">PUID</span>
                  <input
                    type="text"
                    value={puidEntry?.value ?? settings.defaultPuid}
                    onChange={(e) => upsertEnvKey('PUID', e.target.value, 'User ID')}
                    className="w-full px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                  />
                </label>
                <label className="space-y-1">
                  <span className="text-[11px] font-medium text-slate-600">PGID</span>
                  <input
                    type="text"
                    value={pgidEntry?.value ?? settings.defaultPgid}
                    onChange={(e) => upsertEnvKey('PGID', e.target.value, 'Group ID')}
                    className="w-full px-2.5 py-1.5 rounded-lg border border-slate-200 bg-white text-xs font-mono"
                  />
                </label>
              </div>

              <div className="space-y-2.5">
                {config.environment.map((env, idx) => {
                  const isSecret = Boolean(env.isSecret);
                  const revealed = Boolean(revealedSecrets[idx]);
                  return (
                    <div
                      key={idx}
                      className="grid grid-cols-1 sm:grid-cols-12 gap-2.5 items-center rounded-xl border border-slate-200 p-2.5 bg-white"
                    >
                      <input
                        type="text"
                        value={env.key}
                        onChange={(e) =>
                          setConfig((prev) => ({
                            ...prev,
                            environment: prev.environment.map((item, i) =>
                              i === idx ? { ...item, key: e.target.value } : item,
                            ),
                          }))
                        }
                        placeholder="VARIABLE_KEY"
                        className="sm:col-span-4 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                      />

                      <div className="sm:col-span-5 relative flex items-center">
                        <input
                          type={isSecret && !revealed ? 'password' : 'text'}
                          value={env.value}
                          onChange={(e) =>
                            setConfig((prev) => ({
                              ...prev,
                              environment: prev.environment.map((item, i) =>
                                i === idx ? { ...item, value: e.target.value } : item,
                              ),
                            }))
                          }
                          placeholder="Value"
                          className="w-full pl-2.5 pr-8 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                        />
                        {isSecret && (
                          <button
                            type="button"
                            onClick={() =>
                              setRevealedSecrets((prev) => ({ ...prev, [idx]: !prev[idx] }))
                            }
                            className="absolute right-2 text-slate-400 hover:text-slate-700 cursor-pointer"
                            aria-label={revealed ? 'Hide secret' : 'Show secret'}
                          >
                            {revealed ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                          </button>
                        )}
                      </div>

                      <div className="sm:col-span-3 flex items-center justify-between gap-2">
                        <label className="inline-flex items-center gap-1.5 text-[11px] text-slate-600 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={isSecret}
                            onChange={(e) =>
                              setConfig((prev) => ({
                                ...prev,
                                environment: prev.environment.map((item, i) =>
                                  i === idx ? { ...item, isSecret: e.target.checked } : item,
                                ),
                              }))
                            }
                          />
                          <span>Secret</span>
                        </label>
                        <button
                          type="button"
                          onClick={() =>
                            setConfig((prev) => ({
                              ...prev,
                              environment: prev.environment.filter((_, i) => i !== idx),
                            }))
                          }
                          className="p-1.5 rounded-lg text-slate-400 hover:text-rose-600 hover:bg-rose-50 cursor-pointer"
                          aria-label="Remove variable"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {/* STEP 5: Advanced */}
          {step === 5 && (
            <div className="space-y-4">
              <div>
                <h3 className="text-sm font-semibold text-slate-900">
                  Step 5 — Advanced Container Controls
                </h3>
                <p className="text-xs text-slate-500">
                  Resource limits, Linux capabilities, device passthrough, and privilege level.
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Restart Policy</span>
                  <select
                    value={config.restartPolicy || 'unless-stopped'}
                    onChange={(e) => setConfig({ ...config, restartPolicy: e.target.value })}
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 bg-white text-sm font-mono"
                  >
                    <option value="unless-stopped">unless-stopped</option>
                    <option value="always">always</option>
                    <option value="on-failure">on-failure</option>
                    <option value="no">no</option>
                  </select>
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">Memory Limit</span>
                  <input
                    type="text"
                    value={config.memoryLimit}
                    onChange={(e) => setConfig({ ...config, memoryLimit: e.target.value })}
                    placeholder="e.g. 2g or 512m"
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-xs font-medium text-slate-700">CPU Shares</span>
                  <input
                    type="number"
                    min={0}
                    value={config.cpuShares || ''}
                    onChange={(e) =>
                      setConfig({ ...config, cpuShares: Number(e.target.value) || 0 })
                    }
                    placeholder="1024 (default)"
                    className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
                  />
                </label>
              </div>

              <label className="block space-y-1.5">
                <span className="text-xs font-medium text-slate-700">Container Command Override</span>
                <input
                  type="text"
                  value={commandInput}
                  onChange={(e) => {
                    const raw = e.target.value;
                    setCommandInput(raw);
                    setConfig({
                      ...config,
                      command: raw.trim() ? raw.trim().split(/\s+/) : [],
                    });
                  }}
                  placeholder="Optional command arguments, e.g. --port 8080"
                  className="w-full px-3 py-2 rounded-xl border border-slate-200 text-sm font-mono"
                />
              </label>

              {/* Privileged Toggle + Warning */}
              <div
                className={`rounded-xl border p-4 space-y-2 ${
                  config.privileged
                    ? 'border-amber-300 bg-amber-50/70'
                    : 'border-slate-200 bg-slate-50/50'
                }`}
              >
                <label className="flex items-center justify-between gap-4 cursor-pointer">
                  <div>
                    <span className="text-xs font-semibold text-slate-900 flex items-center gap-1.5">
                      <ShieldAlert
                        className={`w-4 h-4 ${config.privileged ? 'text-amber-600' : 'text-slate-400'}`}
                      />
                      Privileged Mode
                    </span>
                    <p className="text-xs text-slate-500 mt-0.5">
                      Grants full kernel &amp; hardware access. Avoid unless explicitly required (e.g., VPN / hardware tuners).
                    </p>
                  </div>
                  <input
                    type="checkbox"
                    checked={config.privileged}
                    onChange={(e) => setConfig({ ...config, privileged: e.target.checked })}
                    className="w-4 h-4 rounded border-slate-300"
                  />
                </label>
                {config.privileged && (
                  <p className="text-xs font-medium text-amber-800">
                    Security warning: A privileged container can access host NAS drives and kernel devices outside bind mounts.
                  </p>
                )}
              </div>

              {/* Capabilities & Devices */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div className="rounded-xl border border-slate-200 p-3.5 space-y-2.5">
                  <span className="text-xs font-semibold text-slate-800 block">
                    Capabilities (cap_add)
                  </span>
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={newCapability}
                      onChange={(e) => setNewCapability(e.target.value)}
                      placeholder="e.g. NET_ADMIN"
                      className="flex-1 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                    />
                    <button
                      type="button"
                      onClick={() => {
                        if (!newCapability.trim()) return;
                        setConfig({
                          ...config,
                          capabilities: [...config.capabilities, newCapability.trim().toUpperCase()],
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
                        className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-100 text-slate-700 text-xs font-mono"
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

                <div className="rounded-xl border border-slate-200 p-3.5 space-y-2.5">
                  <span className="text-xs font-semibold text-slate-800 block">
                    Hardware Devices
                  </span>
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={newDevice}
                      onChange={(e) => setNewDevice(e.target.value)}
                      placeholder="e.g. /dev/dri:/dev/dri"
                      className="flex-1 px-2.5 py-1.5 rounded-lg border border-slate-200 text-xs font-mono"
                    />
                    <button
                      type="button"
                      onClick={() => {
                        if (!newDevice.trim()) return;
                        setConfig({
                          ...config,
                          devices: [...config.devices, newDevice.trim()],
                        });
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
                        className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-100 text-slate-700 text-xs font-mono"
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
              </div>
            </div>
          )}

          {/* STEP 6: Review & Deploy */}
          {step === 6 && (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-4">
                <div>
                  <h3 className="text-sm font-semibold text-slate-900">
                    Step 6 — Compose Review, Validation &amp; Deployment
                  </h3>
                  <p className="text-xs text-slate-500">
                    Inspect generated Compose YAML and security warnings before confirming installation.
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => void runPreviewValidation(config)}
                  disabled={validating}
                  className="px-3 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
                >
                  {validating ? 'Validating...' : 'Re-validate'}
                </button>
              </div>

              {/* Validation Issues */}
              {validation && validation.issues.length > 0 && (
                <div className="space-y-2">
                  {validation.issues.map((issue, idx) => (
                    <div
                      key={idx}
                      className={`rounded-xl border px-3.5 py-2.5 text-xs flex items-start gap-2.5 ${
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
                      <div>
                        <span className="font-semibold uppercase mr-1.5">[{issue.level}]</span>
                        <span className="font-mono text-[11px] mr-1.5">({issue.field})</span>
                        <span>{issue.message}</span>
                      </div>
                    </div>
                  ))}
                </div>
              )}

              {validation?.valid && validation.issues.length === 0 && (
                <div className="rounded-xl border border-emerald-200 bg-emerald-50/70 px-3.5 py-2.5 text-xs text-emerald-800 flex items-center gap-2">
                  <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
                  <span>All configuration checks passed with zero errors or security warnings.</span>
                </div>
              )}

              {/* Generated Compose YAML */}
              <YamlBlock
                title={`${sanitizeSlug(config.name)}/docker-compose.yml`}
                content={validation?.composeYaml || buildComposeYAMLClient(config)}
              />

              {/* Deployment Progress & Result */}
              {deployState !== 'idle' && (
                <div
                  className={`rounded-xl border p-4 space-y-2 ${
                    deployState === 'success'
                      ? 'border-emerald-200 bg-emerald-50'
                      : deployState === 'error'
                        ? 'border-rose-300 bg-rose-50'
                        : 'border-blue-200 bg-blue-50'
                  }`}
                >
                  {(deployState === 'pulling' || deployState === 'starting') && (
                    <div className="flex items-center gap-3 text-xs font-medium text-blue-900">
                      <Loader2 className="w-4 h-4 animate-spin text-blue-600" />
                      <span>
                        {deployState === 'pulling'
                          ? `Validating stack and preparing image ${config.image}:${config.tag}...`
                          : 'Creating container deployment and registering persistent data paths...'}
                      </span>
                    </div>
                  )}

                  {deployState === 'success' && deployedApp && (
                    <div className="space-y-1">
                      <div className="flex items-center gap-2 text-sm font-semibold text-emerald-900">
                        <CheckCircle2 className="w-4 h-4 text-emerald-600" />
                        <span>
                          Deployed {deployedApp.title} ({deployedApp.status})
                        </span>
                      </div>
                      <p className="text-xs text-emerald-800">
                        Compose definition saved. Manage lifecycle, logs, and Web UI from Installed Apps.
                      </p>
                    </div>
                  )}

                  {deployState === 'error' && (
                    <div className="space-y-1">
                      <div className="flex items-center gap-2 text-xs font-semibold text-rose-900">
                        <XCircle className="w-4 h-4 text-rose-600" />
                        <span>Deployment Failed</span>
                      </div>
                      <p className="text-xs text-rose-800 font-mono">{deployError}</p>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-6 py-4 border-t border-slate-200 bg-slate-50 flex items-center justify-between gap-3">
          <div className="text-xs text-slate-500">
            {Object.keys(livePortConflicts).length > 0 && step === 3
              ? 'Resolve host port conflicts before final deployment.'
              : `Step ${step} of ${STEPS.length}`}
          </div>

          <div className="flex items-center gap-2">
            {deployState === 'success' ? (
              <button
                type="button"
                onClick={onClose}
                className="px-5 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold cursor-pointer"
              >
                Done
              </button>
            ) : (
              <>
                {step > 1 && (
                  <button
                    type="button"
                    onClick={() => setStep((s) => Math.max(1, s - 1))}
                    disabled={deployState === 'pulling' || deployState === 'starting'}
                    className="inline-flex items-center gap-1 px-4 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-100 text-xs font-medium text-slate-700 cursor-pointer disabled:opacity-50"
                  >
                    <ChevronLeft className="w-4 h-4" />
                    <span>Back</span>
                  </button>
                )}

                {step < 6 ? (
                  <button
                    type="button"
                    onClick={() => setStep((s) => Math.min(6, s + 1))}
                    className="inline-flex items-center gap-1 px-5 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold shadow-xs cursor-pointer"
                  >
                    <span>Next</span>
                    <ChevronRight className="w-4 h-4" />
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => void handleDeploy()}
                    disabled={
                      validating ||
                      (validation !== null && !validation.valid) ||
                      deployState === 'pulling' ||
                      deployState === 'starting'
                    }
                    className="inline-flex items-center gap-1.5 px-5 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:bg-slate-300 text-white text-xs font-semibold shadow-xs cursor-pointer disabled:cursor-not-allowed"
                  >
                    {deployState === 'pulling' || deployState === 'starting' ? (
                      <Loader2 className="w-4 h-4 animate-spin" />
                    ) : (
                      <Rocket className="w-4 h-4" />
                    )}
                    <span>Confirm &amp; Install</span>
                  </button>
                )}
              </>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
