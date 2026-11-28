import {
  BookOpen,
  CheckCircle2,
  Cpu,
  Download,
  ExternalLink,
  FolderOpen,
  Network,
  RefreshCw,
  Search,
  Server,
  Shield,
  X,
} from 'lucide-react';
import { useMemo, useState } from 'react';
import { APP_CATEGORIES, type CatalogApp, type CatalogSource } from '../types/api';
import { AppIcon } from './AppIcon';

interface AppStoreViewProps {
  apps: CatalogApp[];
  catalogs: CatalogSource[];
  loading: boolean;
  searchQuery: string;
  onSearchChange: (q: string) => void;
  selectedApp: CatalogApp | null;
  onSelectApp: (app: CatalogApp | null) => void;
  onInstallApp: (app: CatalogApp) => void;
  onRefreshCatalogs: () => Promise<void>;
}

export function AppStoreView({
  apps,
  catalogs,
  loading,
  searchQuery,
  onSearchChange,
  selectedApp,
  onSelectApp,
  onInstallApp,
  onRefreshCatalogs,
}: AppStoreViewProps) {
  const [selectedCategory, setSelectedCategory] = useState<string>('All Apps');
  const [selectedRepo, setSelectedRepo] = useState<string>('all');
  const [refreshing, setRefreshing] = useState(false);

  const categoryCounts = useMemo(() => {
    const counts: Record<string, number> = { 'All Apps': 0 };
    for (const cat of APP_CATEGORIES) {
      counts[cat] = 0;
    }
    for (const app of apps) {
      if (selectedRepo !== 'all' && app.repositoryId !== selectedRepo) continue;
      counts['All Apps'] = (counts['All Apps'] || 0) + 1;
      counts[app.category] = (counts[app.category] || 0) + 1;
    }
    return counts;
  }, [apps, selectedRepo]);

  const filteredApps = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return apps.filter((app) => {
      if (selectedRepo !== 'all' && app.repositoryId !== selectedRepo) return false;
      if (selectedCategory !== 'All Apps' && app.category !== selectedCategory) return false;
      if (!q) return true;
      return (
        app.title.toLowerCase().includes(q) ||
        app.name.toLowerCase().includes(q) ||
        app.description.toLowerCase().includes(q) ||
        app.publisher.toLowerCase().includes(q) ||
        app.category.toLowerCase().includes(q) ||
        app.image.toLowerCase().includes(q)
      );
    });
  }, [apps, searchQuery, selectedCategory, selectedRepo]);

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await onRefreshCatalogs();
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <div className="space-y-5">
      {/* Header + Search + Repository Filter */}
      <div className="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-xs space-y-4">
        <div className="flex flex-col md:flex-row md:items-center justify-between gap-3">
          <div>
            <h1 className="text-lg font-bold text-slate-900">Community App Store</h1>
            <p className="text-xs text-slate-500">
              {filteredApps.length} application{filteredApps.length === 1 ? '' : 's'} shown across{' '}
              {catalogs.filter((c) => c.enabled).length} enabled repositories
            </p>
          </div>

          <div className="flex flex-col sm:flex-row sm:flex-wrap items-stretch sm:items-center gap-2.5 w-full lg:w-auto">
            <div className="relative flex-1 min-w-0 sm:w-64 lg:w-72">
              <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => onSearchChange(e.target.value)}
                placeholder="Search apps, images, publishers..."
                className="w-full pl-9 pr-8 py-2 rounded-xl border border-slate-200 bg-slate-50/70 focus:bg-white focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 text-sm outline-none transition-all"
              />
              {searchQuery && (
                <button
                  type="button"
                  onClick={() => onSearchChange('')}
                  className="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 cursor-pointer"
                  aria-label="Clear search"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            <div className="flex items-center gap-2">
              <select
                value={selectedRepo}
                onChange={(e) => setSelectedRepo(e.target.value)}
                aria-label="Filter by repository"
                className="flex-1 sm:flex-initial min-w-0 px-3 py-2 rounded-xl border border-slate-200 bg-white text-sm text-slate-700 focus:border-blue-500 focus:outline-none cursor-pointer"
              >
                <option value="all">All Repositories</option>
                {catalogs.map((repo) => (
                  <option key={repo.id} value={repo.id}>
                    {repo.name} ({repo.appCount})
                  </option>
                ))}
              </select>

              <button
                type="button"
                onClick={handleRefresh}
                disabled={refreshing}
                className="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border border-orange-200 bg-orange-50 hover:bg-orange-100 text-xs font-semibold text-orange-700 disabled:opacity-60 transition-colors cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'animate-spin text-orange-600' : 'text-orange-600'}`} />
                <span className="hidden sm:inline">Sync Catalogs</span>
                <span className="sm:hidden">Sync</span>
              </button>
            </div>
          </div>
        </div>

        {/* All 10 Category Pills */}
        <div className="flex items-center gap-1.5 overflow-x-auto pb-1">
          {APP_CATEGORIES.map((category) => {
            const active = selectedCategory === category;
            const count = categoryCounts[category] ?? 0;
            return (
              <button
                key={category}
                type="button"
                onClick={() => setSelectedCategory(category)}
                className={`shrink-0 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full text-xs font-medium transition-all cursor-pointer ${
                  active
                    ? 'bg-blue-600 text-white shadow-xs'
                    : 'bg-slate-100 hover:bg-slate-200/80 text-slate-600'
                }`}
              >
                <span>{category}</span>
                <span
                  className={`px-1.5 py-0.2 rounded-full text-[10px] ${
                    active ? 'bg-white/20 text-white' : 'bg-white text-slate-500'
                  }`}
                >
                  {count}
                </span>
              </button>
            );
          })}
        </div>
      </div>

      {/* App Grid */}
      {loading ? (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {Array.from({ length: 6 }).map((_, idx) => (
            <div
              key={idx}
              className="h-44 rounded-2xl border border-slate-200/80 bg-white p-4 animate-pulse"
            />
          ))}
        </div>
      ) : filteredApps.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-12 text-center">
          <p className="text-sm font-semibold text-slate-800">No applications match your filters</p>
          <p className="text-xs text-slate-500 mt-1">
            Try clearing your search term, choosing All Apps, or checking enabled repositories in Catalogs.
          </p>
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {filteredApps.map((app) => (
            <article
              key={app.id}
              onClick={() => onSelectApp(app)}
              className="group rounded-2xl border border-slate-200/80 bg-white hover:border-blue-300 hover:shadow-md p-4 transition-all cursor-pointer flex flex-col justify-between gap-3.5"
            >
              <div className="space-y-3">
                <div className="flex items-start gap-3.5">
                  <AppIcon src={app.iconUrl} name={app.title || app.name} size="md" />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-start justify-between gap-2">
                      <h3 className="text-sm font-semibold text-slate-900 truncate group-hover:text-blue-600 transition-colors">
                        {app.title}
                      </h3>
                      {app.installed && (
                        <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-semibold bg-emerald-50 text-emerald-700 border border-emerald-200/80 shrink-0">
                          <CheckCircle2 className="w-3 h-3" />
                          Installed
                        </span>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5 mt-1">
                      <span className="text-[11px] font-medium text-blue-700 bg-blue-50 px-2 py-0.5 rounded-md">
                        {app.category}
                      </span>
                      <span className="text-[11px] text-slate-500 truncate">
                        by {app.publisher || 'Community'}
                      </span>
                    </div>
                  </div>
                </div>

                <p className="text-xs text-slate-600 line-clamp-2 leading-relaxed">
                  {app.description}
                </p>
              </div>

              <div className="space-y-2.5 pt-2.5 border-t border-slate-100">
                <div className="flex items-center justify-between gap-2 text-[11px]">
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-slate-100 text-slate-700 font-medium truncate max-w-[140px]">
                    {app.repositoryName}
                  </span>
                  <div className="flex items-center gap-1">
                    <span className="px-1.5 py-0.5 rounded bg-slate-50 border border-slate-200/80 text-slate-600 font-mono">
                      {app.version || app.tag}
                    </span>
                    {(app.architectures || ['amd64']).map((arch) => (
                      <span
                        key={arch}
                        className="px-1.5 py-0.5 rounded bg-slate-50 border border-slate-200/80 text-slate-500 font-mono uppercase text-[10px]"
                      >
                        {arch}
                      </span>
                    ))}
                  </div>
                </div>

                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px] font-mono text-slate-400 truncate">
                    {app.image}:{app.tag || 'latest'}
                  </span>
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      onInstallApp(app);
                    }}
                    className="shrink-0 inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium shadow-xs transition-colors cursor-pointer"
                  >
                    <Download className="w-3.5 h-3.5" />
                    <span>{app.installed ? 'Install Another' : 'Install'}</span>
                  </button>
                </div>
              </div>
            </article>
          ))}
        </div>
      )}

      {/* Application Detail Drawer / Modal */}
      {selectedApp && (
        <div
          className="fixed inset-0 z-50 bg-slate-900/45 backdrop-blur-[2px] flex justify-end"
          onClick={() => onSelectApp(null)}
        >
          <div
            className="w-full max-w-2xl bg-white h-full shadow-2xl border-l border-slate-200 flex flex-col overflow-hidden animate-in"
            onClick={(e) => e.stopPropagation()}
          >
            {/* Drawer Header */}
            <div className="p-6 border-b border-slate-200/80 flex items-start justify-between gap-4 bg-slate-50/70">
              <div className="flex items-start gap-4 min-w-0">
                <AppIcon src={selectedApp.iconUrl} name={selectedApp.title || selectedApp.name} size="xl" />
                <div className="min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <h2 className="text-xl font-bold text-slate-900">{selectedApp.title}</h2>
                    {selectedApp.installed && (
                      <span className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-medium bg-emerald-50 text-emerald-700 border border-emerald-200">
                        <CheckCircle2 className="w-3.5 h-3.5" />
                        Installed
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-500 mt-1">
                    {selectedApp.publisher} · {selectedApp.repositoryName} · {selectedApp.category}
                  </p>
                  <div className="flex flex-wrap items-center gap-1.5 mt-2">
                    <span className="px-2 py-0.5 rounded-md bg-white border border-slate-200 text-slate-700 text-xs font-mono">
                      Version {selectedApp.version || selectedApp.tag}
                    </span>
                    <span className="px-2 py-0.5 rounded-md bg-white border border-slate-200 text-slate-600 text-xs font-mono">
                      {selectedApp.image}:{selectedApp.tag}
                    </span>
                    {(selectedApp.architectures || []).map((arch) => (
                      <span
                        key={arch}
                        className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-blue-50 text-blue-700 text-xs font-mono"
                      >
                        <Cpu className="w-3 h-3" />
                        {arch}
                      </span>
                    ))}
                  </div>
                </div>
              </div>
              <button
                type="button"
                onClick={() => onSelectApp(null)}
                className="p-2 rounded-xl text-slate-400 hover:text-slate-700 hover:bg-slate-200/60 transition-colors cursor-pointer"
                aria-label="Close detail drawer"
              >
                <X className="w-5 h-5" />
              </button>
            </div>

            {/* Drawer Body */}
            <div className="flex-1 overflow-y-auto p-6 space-y-6">
              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-500">
                  Overview
                </h3>
                <p className="text-sm text-slate-700 leading-relaxed">{selectedApp.description}</p>
                {selectedApp.documentation && (
                  <a
                    href={selectedApp.documentation}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1.5 text-xs font-medium text-blue-600 hover:text-blue-700 mt-1"
                  >
                    <BookOpen className="w-3.5 h-3.5" />
                    <span>Official Documentation</span>
                    <ExternalLink className="w-3 h-3" />
                  </a>
                )}
              </section>

              {selectedApp.instructions && (
                <section className="rounded-xl border border-blue-200/80 bg-blue-50/50 p-4 space-y-1">
                  <div className="flex items-center gap-2 text-xs font-semibold text-blue-900">
                    <Shield className="w-4 h-4 text-blue-600" />
                    <span>Installation Notes</span>
                  </div>
                  <p className="text-xs text-blue-900/80 leading-relaxed">
                    {selectedApp.instructions}
                  </p>
                </section>
              )}

              {/* Network & Version */}
              <section className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="rounded-xl border border-slate-200 p-3.5 bg-slate-50/50">
                  <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
                    <Network className="w-3.5 h-3.5" />
                    <span>Network Requirement</span>
                  </div>
                  <p className="text-sm font-semibold text-slate-900 mt-1 font-mono">
                    {selectedApp.networkMode || 'bridge'}
                  </p>
                  {selectedApp.webUiPort > 0 && (
                    <p className="text-xs text-slate-500 mt-0.5">
                      Web UI Port {selectedApp.webUiPort} ({selectedApp.webUiPath || '/'})
                    </p>
                  )}
                </div>

                <div className="rounded-xl border border-slate-200 p-3.5 bg-slate-50/50">
                  <div className="flex items-center gap-2 text-xs font-medium text-slate-500">
                    <Server className="w-3.5 h-3.5" />
                    <span>Restart Policy</span>
                  </div>
                  <p className="text-sm font-semibold text-slate-900 mt-1 font-mono">
                    {selectedApp.restartPolicy || 'unless-stopped'}
                  </p>
                  <p className="text-xs text-slate-500 mt-0.5">
                    Target: UGOS Pro x86_64 / Docker
                  </p>
                </div>
              </section>

              {/* Default Ports */}
              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-500">
                  Default Ports ({selectedApp.ports?.length || 0})
                </h3>
                {selectedApp.ports?.length ? (
                  <div className="rounded-xl border border-slate-200 overflow-hidden">
                    <table className="w-full text-left text-xs">
                      <thead className="bg-slate-50 text-slate-500 border-b border-slate-200">
                        <tr>
                          <th className="px-3.5 py-2 font-medium">Host Port</th>
                          <th className="px-3.5 py-2 font-medium">Container Port</th>
                          <th className="px-3.5 py-2 font-medium">Protocol</th>
                          <th className="px-3.5 py-2 font-medium">Purpose</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100">
                        {selectedApp.ports.map((p, idx) => (
                          <tr key={`${p.hostPort}-${p.containerPort}-${idx}`}>
                            <td className="px-3.5 py-2 font-mono text-slate-900">{p.hostPort}</td>
                            <td className="px-3.5 py-2 font-mono text-slate-700">{p.containerPort}</td>
                            <td className="px-3.5 py-2 uppercase font-mono text-slate-500">
                              {p.protocol || 'tcp'}
                            </td>
                            <td className="px-3.5 py-2 text-slate-600">{p.description || 'Service port'}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : (
                  <p className="text-xs text-slate-500">No default port mappings declared.</p>
                )}
              </section>

              {/* Default Volumes */}
              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-500 flex items-center gap-1.5">
                  <FolderOpen className="w-3.5 h-3.5" />
                  <span>Default Volume Mappings ({selectedApp.volumes?.length || 0})</span>
                </h3>
                {selectedApp.volumes?.length ? (
                  <div className="space-y-2">
                    {selectedApp.volumes.map((v, idx) => (
                      <div
                        key={`${v.containerPath}-${idx}`}
                        className="rounded-xl border border-slate-200 px-3.5 py-2.5 text-xs flex items-center justify-between gap-3 bg-slate-50/40"
                      >
                        <div className="min-w-0">
                          <p className="font-mono text-slate-800 truncate">{v.hostPath}</p>
                          <p className="text-slate-500 mt-0.5">
                            Mounted to <span className="font-mono text-slate-700">{v.containerPath}</span>
                          </p>
                        </div>
                        <span className="px-2 py-0.5 rounded bg-white border border-slate-200 text-slate-600 text-[10px] font-mono shrink-0">
                          {v.readOnly ? 'RO' : 'RW'}
                        </span>
                      </div>
                    ))}
                  </div>
                ) : (
                  <p className="text-xs text-slate-500">No persistent volumes declared.</p>
                )}
              </section>

              {/* Environment Variables */}
              <section className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-500">
                  Default Environment Variables ({selectedApp.environment?.length || 0})
                </h3>
                {selectedApp.environment?.length ? (
                  <div className="rounded-xl border border-slate-200 overflow-hidden">
                    <table className="w-full text-left text-xs">
                      <thead className="bg-slate-50 text-slate-500 border-b border-slate-200">
                        <tr>
                          <th className="px-3.5 py-2 font-medium">Variable</th>
                          <th className="px-3.5 py-2 font-medium">Default</th>
                          <th className="px-3.5 py-2 font-medium">Notes</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-100">
                        {selectedApp.environment.map((env, idx) => (
                          <tr key={`${env.key}-${idx}`}>
                            <td className="px-3.5 py-2 font-mono font-medium text-slate-800">{env.key}</td>
                            <td className="px-3.5 py-2 font-mono text-slate-600">
                              {env.isSecret ? '••••••••' : env.value || '—'}
                            </td>
                            <td className="px-3.5 py-2 text-slate-500">
                              {env.description || env.label || '—'}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : (
                  <p className="text-xs text-slate-500">No default environment variables declared.</p>
                )}
              </section>
            </div>

            {/* Drawer Footer CTA */}
            <div className="p-4 border-t border-slate-200 bg-slate-50 flex items-center justify-between gap-3">
              <span className="text-xs text-slate-500">
                Opens the 6-Step Visual Install Wizard before creating containers.
              </span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => onSelectApp(null)}
                  className="px-4 py-2 rounded-xl border border-slate-200 bg-white hover:bg-slate-100 text-xs font-medium text-slate-700 cursor-pointer"
                >
                  Close
                </button>
                <button
                  type="button"
                  onClick={() => onInstallApp(selectedApp)}
                  className="inline-flex items-center gap-1.5 px-5 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold shadow-xs cursor-pointer"
                >
                  <Download className="w-4 h-4" />
                  <span>Install App</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
