import {
  AlertTriangle,
  CheckCircle2,
  Cpu,
  DownloadCloud,
  FileCode2,
  FolderUp,
  Layers,
  Loader2,
  Network,
  Rocket,
  Sliders,
  Terminal,
  Upload,
  X,
  XCircle,
} from 'lucide-react';
import { useRef, useState } from 'react';
import { api, ApiError } from '../lib/api';
import type {
  AppConfig,
  CLIParseResult,
  ComposeParseResult,
  InstalledApp,
} from '../types/api';
import { YamlBlock } from './YamlBlock';

interface ImportCenterProps {
  onClose: () => void;
  onDeployed: (installed: InstalledApp) => void;
  onCustomizeInWizard: (config: AppConfig, sourceLabel: string) => void;
  onNotify: (kind: 'success' | 'error' | 'info', text: string) => void;
}

const SAMPLE_COMPOSE = `services:
  app:
    image: postgres:17-alpine
    container_name: sample-db
    restart: unless-stopped
    ports:
      - "5432:5432"
    environment:
      - POSTGRES_USER=ugos
      - POSTGRES_PASSWORD=change-me
  adminer:
    image: adminer:latest
    container_name: sample-adminer
    restart: unless-stopped
    ports:
      - "8085:8080"`;

const SAMPLE_CLI = `docker run -d \\
  --name jellyfin-imported \\
  -p 8096:8096 \\
  -v /volume2/docker/jellyfin/config:/config \\
  -e PUID=1000 -e PGID=1000 -e TZ=UTC \\
  --restart unless-stopped \\
  lscr.io/linuxserver/jellyfin:latest`;

export function ImportCenter({
  onClose,
  onDeployed,
  onCustomizeInWizard,
  onNotify,
}: ImportCenterProps) {
  const [tab, setTab] = useState<'compose' | 'cli'>('compose');
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  // Compose state
  const [composeText, setComposeText] = useState('');
  const [composeFileName, setComposeFileName] = useState('');
  const [composeResult, setComposeResult] = useState<ComposeParseResult | null>(null);
  const [composeError, setComposeError] = useState('');
  const [composeConfirmed, setComposeConfirmed] = useState(false);

  // CLI state
  const [cliText, setCliText] = useState('');
  const [cliResult, setCliResult] = useState<CLIParseResult | null>(null);
  const [cliError, setCliError] = useState('');
  const [cliConfirmed, setCliConfirmed] = useState(false);

  const [parsing, setParsing] = useState(false);
  const [deploying, setDeploying] = useState(false);

  const handleFileUpload = async (file: File) => {
    setComposeFileName(file.name);
    const content = await file.text();
    setComposeText(content);
    setComposeResult(null);
    setComposeError('');
    setComposeConfirmed(false);
  };

  const handleParseCompose = async () => {
    setParsing(true);
    setComposeError('');
    setComposeConfirmed(false);
    try {
      const parsed = await api.importCompose(composeText);
      setComposeResult(parsed);
    } catch (err) {
      setComposeResult(null);
      setComposeError(err instanceof Error ? err.message : 'Failed to parse Compose YAML');
    } finally {
      setParsing(false);
    }
  };

  const handleDeployCompose = async () => {
    if (!composeResult || !composeConfirmed) return;
    setDeploying(true);
    try {
      const deployed = await api.deployApp({
        projectName: composeResult.projectName || 'compose-stack',
        composeYaml: composeResult.composeYaml,
        services: composeResult.services,
        repository: 'Compose Import',
      });
      onDeployed(deployed);
      onNotify(
        'success',
        `Deployed Compose stack "${deployed.title}" (${composeResult.services.length} service${composeResult.services.length === 1 ? '' : 's'}).`,
      );
      onClose();
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'Compose deployment failed',
      );
    } finally {
      setDeploying(false);
    }
  };

  const handleParseCLI = async () => {
    setParsing(true);
    setCliError('');
    setCliConfirmed(false);
    try {
      const parsed = await api.importCLI(cliText);
      setCliResult(parsed);
    } catch (err) {
      setCliResult(null);
      setCliError(err instanceof Error ? err.message : 'Failed to parse Docker CLI command');
    } finally {
      setParsing(false);
    }
  };

  const handleDeployCLI = async () => {
    if (!cliResult || !cliConfirmed) return;
    setDeploying(true);
    try {
      const deployed = await api.deployApp({
        config: { ...cliResult.config, composeYaml: cliResult.composeYaml },
        repository: 'Docker CLI Import',
        version: cliResult.config.tag || 'latest',
      });
      onDeployed(deployed);
      onNotify('success', `Deployed "${deployed.title}" from Docker CLI.`);
      onClose();
    } catch (err) {
      onNotify(
        'error',
        err instanceof ApiError ? err.message : 'CLI deployment failed',
      );
    } finally {
      setDeploying(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-[2px] flex items-center justify-center p-2 sm:p-4">
      <div className="w-full max-w-5xl max-h-[95vh] sm:max-h-[92vh] bg-white rounded-xl sm:rounded-2xl border border-slate-200 shadow-2xl flex flex-col overflow-hidden">
        {/* Modal Header */}
        <div className="px-4 sm:px-6 py-3.5 sm:py-4 border-b border-slate-200 bg-slate-50/80 flex items-center justify-between gap-3 sm:gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <div className="w-9 h-9 rounded-xl bg-orange-600 text-white flex items-center justify-center shrink-0">
              <DownloadCloud className="w-5 h-5" />
            </div>
            <div className="min-w-0">
              <h2 className="text-base font-bold text-slate-900">Import Center</h2>
              <p className="text-xs text-slate-500 truncate sm:whitespace-normal">
                Convert Docker Compose YAML stacks or <code className="font-mono">docker run</code> commands with full safety inspection
              </p>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-xl text-slate-400 hover:text-slate-700 hover:bg-slate-200/60 cursor-pointer"
            aria-label="Close Import Center"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Tabs */}
        <div className="px-4 sm:px-6 pt-3 border-b border-slate-200 bg-white flex items-center gap-2 overflow-x-auto">
          <button
            type="button"
            onClick={() => setTab('compose')}
            className={`inline-flex items-center gap-2 px-4 py-2.5 text-xs font-semibold border-b-2 transition-colors cursor-pointer ${
              tab === 'compose'
                ? 'border-blue-600 text-blue-600'
                : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            <FileCode2 className="w-4 h-4" />
            <span>Import Docker Compose</span>
          </button>
          <button
            type="button"
            onClick={() => setTab('cli')}
            className={`inline-flex items-center gap-2 px-4 py-2.5 text-xs font-semibold border-b-2 transition-colors cursor-pointer ${
              tab === 'cli'
                ? 'border-blue-600 text-blue-600'
                : 'border-transparent text-slate-500 hover:text-slate-800'
            }`}
          >
            <Terminal className="w-4 h-4" />
            <span>Import Docker CLI</span>
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-4 sm:p-6 space-y-5">
          {tab === 'compose' ? (
            <div className="space-y-5">
              {/* Upload / Paste Toolbar */}
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2">
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept=".yml,.yaml"
                    className="hidden"
                    onChange={(e) => {
                      const file = e.target.files?.[0];
                      if (file) void handleFileUpload(file);
                    }}
                  />
                  <button
                    type="button"
                    onClick={() => fileInputRef.current?.click()}
                    className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
                  >
                    <Upload className="w-3.5 h-3.5 text-blue-600" />
                    <span>Upload .yml / .yaml File</span>
                  </button>
                  {composeFileName && (
                    <span className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-blue-50 text-blue-700 text-xs font-mono">
                      <FolderUp className="w-3.5 h-3.5" />
                      {composeFileName}
                    </span>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setComposeText(SAMPLE_COMPOSE);
                      setComposeFileName('compose.yaml');
                      setComposeResult(null);
                      setComposeError('');
                    }}
                    className="px-3 py-1.5 rounded-lg text-xs text-slate-600 hover:bg-slate-100 cursor-pointer"
                  >
                    Load Multi-Container Example
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleParseCompose()}
                    disabled={parsing || !composeText.trim()}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-900 hover:bg-slate-800 disabled:bg-slate-300 text-white text-xs font-semibold cursor-pointer"
                  >
                    {parsing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Layers className="w-3.5 h-3.5" />}
                    <span>Parse &amp; Inspect YAML</span>
                  </button>
                </div>
              </div>

              <textarea
                value={composeText}
                onChange={(e) => {
                  setComposeText(e.target.value);
                  setComposeConfirmed(false);
                }}
                rows={9}
                placeholder="Paste docker-compose.yml / compose.yaml contents here..."
                className="w-full rounded-xl border border-slate-200 bg-slate-950 text-slate-100 p-4 text-xs font-mono leading-relaxed focus:border-blue-500 focus:outline-none"
              />

              {composeError && (
                <div className="rounded-xl border border-rose-300 bg-rose-50 px-4 py-3 text-xs text-rose-800 flex items-start gap-2">
                  <XCircle className="w-4 h-4 text-rose-600 shrink-0 mt-0.5" />
                  <span>{composeError}</span>
                </div>
              )}

              {composeResult && (
                <div className="space-y-4 rounded-2xl border border-slate-200 bg-slate-50/70 p-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <h3 className="text-sm font-bold text-slate-900">
                        Parsed Stack: {composeResult.projectName || 'compose-project'}
                      </h3>
                      <p className="text-xs text-slate-500">
                        {composeResult.services.length} service{composeResult.services.length === 1 ? '' : 's'} detected
                      </p>
                    </div>
                    {composeResult.services.length === 1 && (
                      <button
                        type="button"
                        onClick={() => {
                          onCustomizeInWizard(composeResult.services[0], 'Compose Import');
                          onClose();
                        }}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
                      >
                        <Sliders className="w-3.5 h-3.5" />
                        <span>Customize in 6-Step Wizard</span>
                      </button>
                    )}
                  </div>

                  {composeResult.warnings?.length > 0 && (
                    <div className="rounded-xl border border-amber-300 bg-amber-50 p-3.5 space-y-1.5">
                      <p className="text-xs font-semibold text-amber-900 flex items-center gap-1.5">
                        <AlertTriangle className="w-4 h-4 text-amber-600" />
                        <span>Compose Parser Warnings ({composeResult.warnings.length})</span>
                      </p>
                      <ul className="list-disc pl-5 text-xs text-amber-800 space-y-0.5">
                        {composeResult.warnings.map((w, i) => (
                          <li key={i}>{w}</li>
                        ))}
                      </ul>
                    </div>
                  )}

                  {/* Service Breakdown Cards */}
                  <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                    {composeResult.services.map((svc, idx) => (
                      <div
                        key={`${svc.name}-${idx}`}
                        className="rounded-xl border border-slate-200 bg-white p-3.5 space-y-2.5"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-xs font-bold text-slate-900">{svc.title || svc.name}</span>
                          <span className="px-2 py-0.5 rounded bg-slate-100 text-slate-700 text-[11px] font-mono">
                            {svc.image}:{svc.tag || 'latest'}
                          </span>
                        </div>
                        <div className="text-[11px] text-slate-600 space-y-1">
                          <p>
                            <span className="text-slate-400">Container:</span>{' '}
                            <code className="font-mono text-slate-800">{svc.containerName || svc.name}</code>
                          </p>
                          <p className="flex items-center gap-1">
                            <Network className="w-3 h-3 text-slate-400" />
                            <span>Network:</span>{' '}
                            <code className="font-mono text-slate-800">{svc.networkMode || 'bridge'}</code>
                            {' · '}
                            <span>Restart:</span>{' '}
                            <code className="font-mono text-slate-800">{svc.restartPolicy || 'no'}</code>
                          </p>
                          {svc.ports?.length > 0 && (
                            <p>
                              <span className="text-slate-400">Ports:</span>{' '}
                              <code className="font-mono text-slate-800">
                                {svc.ports.map((p) => `${p.hostPort}:${p.containerPort}/${p.protocol || 'tcp'}`).join(', ')}
                              </code>
                            </p>
                          )}
                          {svc.volumes?.length > 0 && (
                            <p className="truncate" title={svc.volumes.map((v) => `${v.hostPath}:${v.containerPath}`).join(', ')}>
                              <span className="text-slate-400">Volumes:</span>{' '}
                              <code className="font-mono text-slate-800">
                                {svc.volumes.map((v) => `${v.hostPath}:${v.containerPath}`).join(', ')}
                              </code>
                            </p>
                          )}
                          {svc.devices?.length > 0 && (
                            <p>
                              <span className="text-slate-400">Devices:</span>{' '}
                              <code className="font-mono text-slate-800">{svc.devices.join(', ')}</code>
                            </p>
                          )}
                          {svc.capabilities?.length > 0 && (
                            <p>
                              <span className="text-slate-400">Capabilities:</span>{' '}
                              <code className="font-mono text-slate-800">{svc.capabilities.join(', ')}</code>
                            </p>
                          )}
                          {svc.environment?.length > 0 && (
                            <p className="truncate">
                              <span className="text-slate-400">Env:</span>{' '}
                              <code className="font-mono text-slate-800">
                                {svc.environment
                                  .map((e) => `${e.key}=${e.isSecret ? '••••' : e.value}`)
                                  .join(', ')}
                              </code>
                            </p>
                          )}
                          {svc.command?.length > 0 && (
                            <p className="truncate">
                              <span className="text-slate-400">Command:</span>{' '}
                              <code className="font-mono text-slate-800">{svc.command.join(' ')}</code>
                            </p>
                          )}
                          {svc.privileged && (
                            <span className="inline-block px-1.5 py-0.5 rounded bg-amber-100 text-amber-800 font-semibold text-[10px]">
                              privileged: true
                            </span>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>

                  <YamlBlock title="Normalized Compose Stack" content={composeResult.composeYaml} maxHeightClass="max-h-56" />

                  <div className="rounded-xl border border-slate-200 bg-white p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                    <label className="inline-flex items-start gap-2 text-xs text-slate-700 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={composeConfirmed}
                        onChange={(e) => setComposeConfirmed(e.target.checked)}
                        className="mt-0.5"
                      />
                      <span>
                        I have reviewed all parsed services, volume paths, ports, and warnings and confirm deployment.
                      </span>
                    </label>
                    <button
                      type="button"
                      onClick={() => void handleDeployCompose()}
                      disabled={!composeConfirmed || deploying}
                      className="shrink-0 inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:bg-slate-300 text-white text-xs font-semibold cursor-pointer disabled:cursor-not-allowed"
                    >
                      {deploying ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Rocket className="w-3.5 h-3.5" />}
                      <span>Deploy Compose Stack</span>
                    </button>
                  </div>
                </div>
              )}
            </div>
          ) : (
            <div className="space-y-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="text-xs text-slate-500">
                  Safely tokenized by the backend without executing shell commands. Unsupported flags are explicitly surfaced.
                </p>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setCliText(SAMPLE_CLI);
                      setCliResult(null);
                      setCliError('');
                    }}
                    className="px-3 py-1.5 rounded-lg text-xs text-slate-600 hover:bg-slate-100 cursor-pointer"
                  >
                    Load Example Command
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleParseCLI()}
                    disabled={parsing || !cliText.trim()}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-slate-900 hover:bg-slate-800 disabled:bg-slate-300 text-white text-xs font-semibold cursor-pointer"
                  >
                    {parsing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Terminal className="w-3.5 h-3.5" />}
                    <span>Convert to Compose</span>
                  </button>
                </div>
              </div>

              <textarea
                value={cliText}
                onChange={(e) => {
                  setCliText(e.target.value);
                  setCliConfirmed(false);
                }}
                rows={6}
                placeholder="docker run -d --name myapp -p 8080:80 -v /volume2/docker/myapp:/config nginx:latest"
                className="w-full rounded-xl border border-slate-200 bg-slate-950 text-emerald-300 p-4 text-xs font-mono leading-relaxed focus:border-blue-500 focus:outline-none"
              />

              {cliError && (
                <div className="rounded-xl border border-rose-300 bg-rose-50 px-4 py-3 text-xs text-rose-800 flex items-start gap-2">
                  <XCircle className="w-4 h-4 text-rose-600 shrink-0 mt-0.5" />
                  <span>{cliError}</span>
                </div>
              )}

              {cliResult && (
                <div className="space-y-4 rounded-2xl border border-slate-200 bg-slate-50/70 p-4">
                  {/* Prominent Unsupported Flags & Warnings Banner */}
                  {(cliResult.unsupportedFlags?.length > 0 || cliResult.warnings?.length > 0) && (
                    <div className="rounded-xl border-2 border-amber-400 bg-amber-50 p-4 space-y-2.5">
                      <div className="flex items-center gap-2 text-xs font-bold text-amber-950">
                        <AlertTriangle className="w-4 h-4 text-amber-600 shrink-0" />
                        <span>Unsupported CLI Flags &amp; Conversion Warnings — Review Required</span>
                      </div>

                      {cliResult.unsupportedFlags?.length > 0 && (
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="text-[11px] font-medium text-amber-900 mr-1">
                            Unsupported flags:
                          </span>
                          {cliResult.unsupportedFlags.map((flag, i) => (
                            <span
                              key={`${flag}-${i}`}
                              className="px-2 py-0.5 rounded-md bg-amber-200/80 text-amber-950 border border-amber-300 text-xs font-mono font-semibold"
                            >
                              {flag}
                            </span>
                          ))}
                        </div>
                      )}

                      {cliResult.warnings?.length > 0 && (
                        <ul className="list-disc pl-5 text-xs text-amber-900 space-y-0.5">
                          {cliResult.warnings.map((w, i) => (
                            <li key={i}>{w}</li>
                          ))}
                        </ul>
                      )}
                    </div>
                  )}

                  {cliResult.unsupportedFlags?.length === 0 && cliResult.warnings?.length === 0 && (
                    <div className="rounded-xl border border-emerald-200 bg-emerald-50 px-3.5 py-2.5 text-xs text-emerald-800 flex items-center gap-2">
                      <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
                      <span>All Docker CLI flags mapped cleanly with zero unsupported flags.</span>
                    </div>
                  )}

                  {/* Parsed Config Summary */}
                  <div className="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
                    <div className="rounded-xl border border-slate-200 bg-white p-3 space-y-1">
                      <span className="text-slate-400 flex items-center gap-1">
                        <Cpu className="w-3.5 h-3.5" />
                        Image &amp; Container
                      </span>
                      <p className="font-mono font-semibold text-slate-900">
                        {cliResult.config.image}:{cliResult.config.tag || 'latest'}
                      </p>
                      <p className="font-mono text-slate-600">
                        name: {cliResult.config.containerName || cliResult.config.name}
                      </p>
                    </div>
                    <div className="rounded-xl border border-slate-200 bg-white p-3 space-y-1">
                      <span className="text-slate-400">Ports &amp; Network</span>
                      <p className="font-mono text-slate-800">
                        network: {cliResult.config.networkMode || 'bridge'}
                      </p>
                      <p className="font-mono text-slate-600">
                        {cliResult.config.ports?.length
                          ? cliResult.config.ports.map((p) => `${p.hostPort}:${p.containerPort}/${p.protocol}`).join(', ')
                          : 'No ports'}
                      </p>
                    </div>
                    <div className="rounded-xl border border-slate-200 bg-white p-3 space-y-1">
                      <span className="text-slate-400">Volumes &amp; Env</span>
                      <p className="font-mono text-slate-800">
                        {cliResult.config.volumes?.length || 0} volume(s), {cliResult.config.environment?.length || 0} env var(s)
                      </p>
                      <p className="font-mono text-slate-600 truncate">
                        restart: {cliResult.config.restartPolicy || 'unless-stopped'}
                      </p>
                    </div>
                  </div>

                  <YamlBlock title="Generated docker-compose.yml" content={cliResult.composeYaml} maxHeightClass="max-h-56" />

                  <div className="rounded-xl border border-slate-200 bg-white p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                    <label className="inline-flex items-start gap-2 text-xs text-slate-700 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={cliConfirmed}
                        onChange={(e) => setCliConfirmed(e.target.checked)}
                        className="mt-0.5"
                      />
                      <span>
                        I have reviewed the generated Compose configuration and any unsupported flags or warnings.
                      </span>
                    </label>
                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        type="button"
                        onClick={() => {
                          onCustomizeInWizard(cliResult.config, 'Docker CLI Import');
                          onClose();
                        }}
                        className="inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-50 text-xs font-medium text-slate-700 cursor-pointer"
                      >
                        <Sliders className="w-3.5 h-3.5" />
                        <span>Open in Wizard</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleDeployCLI()}
                        disabled={!cliConfirmed || deploying}
                        className="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:bg-slate-300 text-white text-xs font-semibold cursor-pointer disabled:cursor-not-allowed"
                      >
                        {deploying ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Rocket className="w-3.5 h-3.5" />}
                        <span>Confirm &amp; Install</span>
                      </button>
                    </div>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
