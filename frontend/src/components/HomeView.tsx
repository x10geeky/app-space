import {
  Activity,
  ArrowRight,
  Box,
  CheckCircle2,
  Database,
  DownloadCloud,
  Hammer,
  HardDrive,
  Layers,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Store,
} from 'lucide-react';
import type {
  CatalogApp,
  CatalogSource,
  DockerPermissionStatus,
  InstalledApp,
  NavSection,
  StoreSettings,
} from '../types/api';
import { AppIcon } from './AppIcon';
import { StatusBadge } from './StatusBadge';

interface HomeViewProps {
  apps: CatalogApp[];
  installed: InstalledApp[];
  catalogs: CatalogSource[];
  docker: DockerPermissionStatus;
  settings: StoreSettings;
  offlineMode: boolean;
  onNavigate: (section: NavSection) => void;
  onOpenImport: () => void;
  onSelectApp: (app: CatalogApp) => void;
  onQuickInstall: (app: CatalogApp) => void;
}

export function HomeView({
  apps,
  installed,
  catalogs,
  docker,
  settings,
  offlineMode,
  onNavigate,
  onOpenImport,
  onSelectApp,
  onQuickInstall,
}: HomeViewProps) {
  const readyCatalogs = catalogs.filter((c) => c.enabled && c.status === 'ready').length;
  const errorCatalogs = catalogs.filter((c) => c.enabled && c.status === 'error').length;
  const runningCount = installed.filter((a) => a.status === 'running').length;
  const featuredApps = apps.slice(0, 6);

  return (
    <div className="space-y-5 sm:space-y-6">
      {/* Hero Banner */}
      <section className="relative overflow-hidden rounded-2xl border border-slate-200/80 bg-gradient-to-br from-white via-blue-50/40 to-orange-50/35 p-4 sm:p-6 shadow-xs">
        <div className="flex flex-col xl:flex-row xl:items-center xl:justify-between gap-5">
          <div className="space-y-2.5 max-w-2xl">
            <div className="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-orange-50 border border-orange-200/80 text-orange-700 text-xs font-medium whitespace-nowrap">
              <Sparkles className="w-3.5 h-3.5 text-orange-600 shrink-0" />
              <span>App Space v0.1.0 · UGOS Pro Ready</span>
            </div>
            <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-slate-900 leading-snug">
              Self-Hosted Apps, Visual Setup &amp; Compose Freedom
            </h1>
            <p className="text-xs sm:text-sm text-slate-600 leading-relaxed">
              Browse curated community catalogs, configure shared folders with visual step-by-step
              validation, import any <code className="text-xs px-1.5 py-0.5 rounded bg-slate-200/70">docker run</code>{' '}
              or Compose stack, and keep full control over your NAS data paths.
            </p>
          </div>

          <div className="flex flex-col sm:flex-row flex-wrap items-stretch sm:items-center gap-2.5 shrink-0">
            <button
              type="button"
              onClick={() => onNavigate('store')}
              className="inline-flex items-center justify-center gap-2 px-4 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium shadow-xs transition-colors cursor-pointer whitespace-nowrap"
            >
              <Store className="w-4 h-4 shrink-0" />
              <span>Browse App Store</span>
            </button>
            <button
              type="button"
              onClick={() => onNavigate('custom')}
              className="inline-flex items-center justify-center gap-2 px-4 py-2.5 rounded-xl bg-white hover:bg-slate-50 text-slate-700 border border-slate-200 text-sm font-medium shadow-xs transition-colors cursor-pointer whitespace-nowrap"
            >
              <Hammer className="w-4 h-4 text-slate-500 shrink-0" />
              <span>Custom App Builder</span>
            </button>
            <button
              type="button"
              onClick={onOpenImport}
              className="inline-flex items-center justify-center gap-2 px-4 py-2.5 rounded-xl bg-orange-600 hover:bg-orange-700 text-white text-sm font-medium shadow-xs transition-colors cursor-pointer whitespace-nowrap"
            >
              <DownloadCloud className="w-4 h-4 shrink-0" />
              <span>Import Compose / CLI</span>
            </button>
          </div>
        </div>
      </section>

      {/* Metrics & P0.1 Docker Engine Diagnostics Row */}
      <section className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-4">
        <div className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs flex flex-col justify-between">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500">Installed Applications</span>
            <div className="w-8 h-8 rounded-xl bg-blue-50 text-blue-600 flex items-center justify-center">
              <Box className="w-4 h-4" />
            </div>
          </div>
          <div className="mt-3 flex items-baseline justify-between">
            <span className="text-2xl font-bold text-slate-900">{installed.length}</span>
            <span className="text-xs text-slate-500">
              {runningCount} running
            </span>
          </div>
          <button
            type="button"
            onClick={() => onNavigate('installed')}
            className="mt-3 inline-flex items-center gap-1 text-xs font-medium text-blue-600 hover:text-blue-700 cursor-pointer"
          >
            <span>Manage containers</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>

        <div className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs flex flex-col justify-between">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500">Catalog Health</span>
            <div className="w-8 h-8 rounded-xl bg-emerald-50 text-emerald-600 flex items-center justify-center">
              <Database className="w-4 h-4" />
            </div>
          </div>
          <div className="mt-3 flex items-baseline justify-between">
            <span className="text-2xl font-bold text-slate-900">{apps.length}</span>
            <span className="text-xs text-slate-500">
              {readyCatalogs}/{catalogs.length} repos ready
              {errorCatalogs > 0 ? ` · ${errorCatalogs} error` : ''}
            </span>
          </div>
          <button
            type="button"
            onClick={() => onNavigate('catalogs')}
            className="mt-3 inline-flex items-center gap-1 text-xs font-medium text-blue-600 hover:text-blue-700 cursor-pointer"
          >
            <span>Inspect sources</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>

        <div className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs flex flex-col justify-between">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500">UGOS Storage Base</span>
            <div className="w-8 h-8 rounded-xl bg-indigo-50 text-indigo-600 flex items-center justify-center">
              <HardDrive className="w-4 h-4" />
            </div>
          </div>
          <div className="mt-3">
            <p className="text-sm font-semibold font-mono text-slate-900 truncate" title={settings.sharedFolderBase}>
              {settings.sharedFolderBase || 'Auto-detect'}
            </p>
            <p className="text-xs text-slate-500 mt-0.5">
              {settings.availableShares.length} detected share{settings.availableShares.length === 1 ? '' : 's'}
            </p>
          </div>
          <button
            type="button"
            onClick={() => onNavigate('settings')}
            className="mt-3 inline-flex items-center gap-1 text-xs font-medium text-blue-600 hover:text-blue-700 cursor-pointer"
          >
            <span>Configure shares &amp; UID</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>

        {/* P0.1 Docker Engine Verification Card */}
        <div
          className={`rounded-2xl border p-4 shadow-xs flex flex-col justify-between ${
            docker.accessible
              ? 'border-emerald-200/80 bg-emerald-50/40'
              : 'border-amber-200/80 bg-amber-50/40'
          }`}
        >
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-600">P0.1 Docker Engine Gate</span>
            {docker.accessible ? (
              <ShieldCheck className="w-5 h-5 text-emerald-600" />
            ) : (
              <ShieldAlert className="w-5 h-5 text-amber-600" />
            )}
          </div>
          <div className="mt-2.5 space-y-1">
            <div className="flex items-center gap-2">
              <StatusBadge
                status={docker.accessible ? 'live' : 'simulation'}
                label={docker.accessible ? 'Live Engine' : 'Simulation Mode'}
              />
              {docker.architecture && (
                <span className="text-[11px] font-mono text-slate-500">{docker.architecture}</span>
              )}
            </div>
            <p className="text-xs text-slate-600 line-clamp-2" title={docker.message}>
              {offlineMode
                ? 'Backend API unreachable — previewing locally.'
                : docker.message || `Socket: ${docker.socketPath}`}
            </p>
          </div>
          <button
            type="button"
            onClick={() => onNavigate('settings')}
            className="mt-3 inline-flex items-center gap-1 text-xs font-medium text-slate-700 hover:text-slate-900 cursor-pointer"
          >
            <Activity className="w-3.5 h-3.5" />
            <span>View P0.1 diagnostics</span>
          </button>
        </div>
      </section>

      {/* Quick Launch Strip */}
      <section className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <button
          type="button"
          onClick={() => onNavigate('store')}
          className="group text-left rounded-2xl border border-slate-200/80 bg-white hover:border-blue-300 hover:shadow-sm p-4 transition-all cursor-pointer"
        >
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-blue-600 text-white flex items-center justify-center shrink-0">
              <Store className="w-5 h-5" />
            </div>
            <div>
              <h3 className="text-sm font-semibold text-slate-900 group-hover:text-blue-600 transition-colors">
                Browse Community Catalog
              </h3>
              <p className="text-xs text-slate-500">
                LinuxServer.io, BigBearCasaOS &amp; Curated Official Apps
              </p>
            </div>
          </div>
        </button>

        <button
          type="button"
          onClick={() => onNavigate('custom')}
          className="group text-left rounded-2xl border border-slate-200/80 bg-white hover:border-blue-300 hover:shadow-sm p-4 transition-all cursor-pointer"
        >
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-indigo-600 text-white flex items-center justify-center shrink-0">
              <Layers className="w-5 h-5" />
            </div>
            <div>
              <h3 className="text-sm font-semibold text-slate-900 group-hover:text-indigo-600 transition-colors">
                Build Custom App Template
              </h3>
              <p className="text-xs text-slate-500">
                All 17 UGOS manual fields with persistent SQLite templates
              </p>
            </div>
          </div>
        </button>

        <button
          type="button"
          onClick={onOpenImport}
          className="group text-left rounded-2xl border border-slate-200/80 bg-white hover:border-blue-300 hover:shadow-sm p-4 transition-all cursor-pointer"
        >
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-orange-600 text-white flex items-center justify-center shrink-0">
              <DownloadCloud className="w-5 h-5" />
            </div>
            <div>
              <h3 className="text-sm font-semibold text-slate-900 group-hover:text-orange-600 transition-colors">
                Import Compose or Docker CLI
              </h3>
              <p className="text-xs text-slate-500">
                Multi-container YAML &amp; safe docker run converter
              </p>
            </div>
          </div>
        </button>
      </section>

      {/* Featured Community Apps */}
      <section className="space-y-3">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-semibold text-slate-900">Featured Community Apps</h2>
            <p className="text-xs text-slate-500">
              Popular NAS workloads pre-configured with UGOS shared folder mappings
            </p>
          </div>
          <button
            type="button"
            onClick={() => onNavigate('store')}
            className="text-xs font-medium text-blue-600 hover:text-blue-700 inline-flex items-center gap-1 cursor-pointer"
          >
            <span>View all {apps.length} apps</span>
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {featuredApps.map((app) => (
            <div
              key={app.id}
              onClick={() => onSelectApp(app)}
              className="group rounded-2xl border border-slate-200/80 bg-white hover:border-blue-300 hover:shadow-md p-4 transition-all cursor-pointer flex flex-col justify-between gap-4"
            >
              <div className="flex items-start gap-3.5">
                <AppIcon src={app.iconUrl} name={app.title || app.name} size="md" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold text-slate-900 truncate group-hover:text-blue-600 transition-colors">
                      {app.title}
                    </h3>
                    {app.installed && (
                      <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-emerald-50 text-emerald-700 border border-emerald-200/80 shrink-0">
                        <CheckCircle2 className="w-3 h-3" />
                        Installed
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-500 mt-0.5">
                    {app.category} · {app.repositoryName}
                  </p>
                  <p className="text-xs text-slate-600 mt-2 line-clamp-2 leading-relaxed">
                    {app.description}
                  </p>
                </div>
              </div>

              <div className="flex items-center justify-between pt-2 border-t border-slate-100">
                <div className="flex items-center gap-1.5">
                  <span className="px-2 py-0.5 rounded-md bg-slate-100 text-slate-600 text-[11px] font-mono">
                    v{app.version || app.tag}
                  </span>
                  {(app.architectures || []).slice(0, 2).map((arch) => (
                    <span
                      key={arch}
                      className="px-1.5 py-0.5 rounded-md bg-slate-50 border border-slate-200/70 text-slate-500 text-[10px] font-mono"
                    >
                      {arch}
                    </span>
                  ))}
                </div>
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    onQuickInstall(app);
                  }}
                  className="px-3 py-1.5 rounded-lg bg-blue-50 hover:bg-blue-600 text-blue-700 hover:text-white text-xs font-medium transition-colors cursor-pointer"
                >
                  {app.installed ? 'Configure' : 'Install'}
                </button>
              </div>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
