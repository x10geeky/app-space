import {
  AlertTriangle,
  Box,
  CheckCircle2,
  Database,
  DownloadCloud,
  Hammer,
  Home,
  Menu,
  Search,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Store,
  UserCheck,
  X,
  XCircle,
} from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { AppStoreView } from './components/AppStoreView';
import { CatalogsView } from './components/CatalogsView';
import { CustomAppBuilder } from './components/CustomAppBuilder';
import { HomeView } from './components/HomeView';
import { ImportCenter } from './components/ImportCenter';
import { InstalledAppsView } from './components/InstalledAppsView';
import { InstallWizard } from './components/InstallWizard';
import { SettingsView } from './components/SettingsView';
import {
  DEMO_AUDIT_LOGS,
  DEMO_CATALOG_APPS,
  DEMO_CATALOG_SOURCES,
  DEMO_DOCKER_STATUS,
  DEMO_SETTINGS,
} from './data/demoData';
import { api, subscribeApiConnection } from './lib/api';
import { catalogAppToConfig } from './lib/compose';
import type {
  AppConfig,
  AuditLog,
  CatalogApp,
  CatalogSource,
  DockerPermissionStatus,
  InstalledApp,
  NavSection,
  StoreSettings,
} from './types/api';

interface ToastMessage {
  id: number;
  kind: 'success' | 'error' | 'info';
  text: string;
}

const NAV_ITEMS: Array<{
  id: NavSection;
  label: string;
  icon: typeof Home;
}> = [
  { id: 'home', label: 'Home', icon: Home },
  { id: 'store', label: 'App Store', icon: Store },
  { id: 'installed', label: 'Installed Apps', icon: Box },
  { id: 'custom', label: 'Custom Apps', icon: Hammer },
  { id: 'catalogs', label: 'Catalogs', icon: Database },
  { id: 'settings', label: 'Settings', icon: Settings },
];

export default function App() {
  const [section, setSection] = useState<NavSection>('home');
  const [sidebarOpen, setSidebarOpen] = useState(false);

  const [offlineMode, setOfflineMode] = useState(false);
  const [authUser, setAuthUser] = useState('ugos-admin');
  const [authRole, setAuthRole] = useState('admin');
  const [version, setVersion] = useState('0.1.0');
  const [docker, setDocker] = useState<DockerPermissionStatus>(DEMO_DOCKER_STATUS);
  const [settings, setSettings] = useState<StoreSettings>(DEMO_SETTINGS);
  const [catalogs, setCatalogs] = useState<CatalogSource[]>(DEMO_CATALOG_SOURCES);
  const [apps, setApps] = useState<CatalogApp[]>(DEMO_CATALOG_APPS);
  const [installed, setInstalled] = useState<InstalledApp[]>([]);
  const [templates, setTemplates] = useState<AppConfig[]>([]);
  const [auditLogs, setAuditLogs] = useState<AuditLog[]>(DEMO_AUDIT_LOGS);

  const [loadingApps, setLoadingApps] = useState(true);
  const [loadingInstalled, setLoadingInstalled] = useState(true);

  const [globalSearch, setGlobalSearch] = useState('');
  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const [selectedDetailApp, setSelectedDetailApp] = useState<CatalogApp | null>(null);
  const [wizardState, setWizardState] = useState<{
    config: AppConfig;
    repositoryLabel?: string;
    versionLabel?: string;
  } | null>(null);
  const [importOpen, setImportOpen] = useState(false);
  const [toasts, setToasts] = useState<ToastMessage[]>([]);

  const notify = useCallback((kind: 'success' | 'error' | 'info', text: string) => {
    const id = Date.now() + Math.floor(Math.random() * 1000);
    setToasts((prev) => [...prev, { id, kind, text }]);
    setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 4500);
  }, []);

  const loadAll = useCallback(async () => {
    setLoadingApps(true);
    setLoadingInstalled(true);
    try {
      const [healthRes, settingsRes, catalogsRes, appsRes, installedRes, templatesRes, logsRes] =
        await Promise.all([
          api.getHealth(),
          api.getSettings(),
          api.getCatalogs(),
          api.getApps(),
          api.getInstalledApps(),
          api.getTemplates(),
          api.getAuditLogs(),
        ]);
      setAuthUser(healthRes.authUser || 'ugos-admin');
      setAuthRole(healthRes.authRole || 'admin');
      setVersion(healthRes.version || '0.1.0');
      setDocker(healthRes.docker);
      setSettings(settingsRes);
      setCatalogs(catalogsRes);
      setApps(appsRes);
      setInstalled(installedRes);
      setTemplates(templatesRes);
      setAuditLogs(logsRes);
    } finally {
      setLoadingApps(false);
      setLoadingInstalled(false);
    }
  }, []);

  const refreshAppsAndCatalogs = useCallback(async () => {
    await api.refreshCatalogs();
    const [nextCatalogs, nextApps, nextLogs] = await Promise.all([
      api.getCatalogs(),
      api.getApps(),
      api.getAuditLogs(),
    ]);
    setCatalogs(nextCatalogs);
    setApps(nextApps);
    setAuditLogs(nextLogs);
  }, []);

  const reloadCatalogsAndApps = useCallback(async () => {
    const [nextCatalogs, nextApps, nextLogs] = await Promise.all([
      api.getCatalogs(),
      api.getApps(),
      api.getAuditLogs(),
    ]);
    setCatalogs(nextCatalogs);
    setApps(nextApps);
    setAuditLogs(nextLogs);
  }, []);

  const reloadInstalled = useCallback(async () => {
    setLoadingInstalled(true);
    try {
      const [nextInstalled, nextApps, nextLogs] = await Promise.all([
        api.getInstalledApps(),
        api.getApps(),
        api.getAuditLogs(),
      ]);
      setInstalled(nextInstalled);
      setApps(nextApps);
      setAuditLogs(nextLogs);
    } finally {
      setLoadingInstalled(false);
    }
  }, []);

  const reloadTemplates = useCallback(async () => {
    const [nextTemplates, nextLogs] = await Promise.all([
      api.getTemplates(),
      api.getAuditLogs(),
    ]);
    setTemplates(nextTemplates);
    setAuditLogs(nextLogs);
  }, []);

  const refreshDiagnostics = useCallback(async () => {
    const [healthRes, nextLogs] = await Promise.all([
      api.getHealth(),
      api.getAuditLogs(),
    ]);
    setDocker(healthRes.docker);
    setAuthUser(healthRes.authUser || 'ugos-admin');
    setAuthRole(healthRes.authRole || 'admin');
    setAuditLogs(nextLogs);
  }, []);

  useEffect(() => {
    const unsub = subscribeApiConnection(setOfflineMode);
    void loadAll();
    return unsub;
  }, [loadAll]);

  // Global search keyboard shortcut (Cmd+K / Ctrl+K or '/')
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
      } else if (
        e.key === '/' &&
        document.activeElement?.tagName !== 'INPUT' &&
        document.activeElement?.tagName !== 'TEXTAREA'
      ) {
        e.preventDefault();
        searchInputRef.current?.focus();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const handleInstallCatalogApp = (app: CatalogApp) => {
    setSelectedDetailApp(null);
    const cfg = catalogAppToConfig(app, settings);
    setWizardState({
      config: cfg,
      repositoryLabel: app.repositoryName,
      versionLabel: app.version || app.tag,
    });
  };

  const handleLaunchCustomWizard = (cfg: AppConfig, label?: string) => {
    setWizardState({
      config: structuredClone(cfg),
      repositoryLabel: label || 'Custom App',
      versionLabel: cfg.tag || 'latest',
    });
  };

  const handleSaveSettings = async (next: StoreSettings) => {
    const saved = await api.updateSettings(next);
    setSettings(saved);
    const nextLogs = await api.getAuditLogs();
    setAuditLogs(nextLogs);
  };

  const navigate = (target: NavSection) => {
    setSection(target);
    setSidebarOpen(false);
  };

  return (
    <div className="min-h-screen flex bg-[#F3F6FA] text-slate-900">
      {/* Mobile Sidebar Backdrop */}
      {sidebarOpen && (
        <div
          className="fixed inset-0 z-40 bg-slate-900/40 lg:hidden"
          onClick={() => setSidebarOpen(false)}
        />
      )}

      {/* Left UGOS Desktop Sidebar */}
      <aside
        className={`fixed lg:sticky top-0 left-0 z-40 h-screen w-64 shrink-0 bg-white/95 backdrop-blur-md border-r border-slate-200/80 flex flex-col justify-between transition-transform duration-200 ${
          sidebarOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0'
        }`}
      >
        <div className="p-4 space-y-6">
          {/* App Brand */}
          <div className="flex items-center justify-between gap-2 px-1">
            <div className="flex items-center gap-2.5">
              <div className="relative w-9 h-9 rounded-xl shadow-sm shrink-0">
                <img
                  src="./app-icon.png"
                  alt="App Space"
                  className="w-9 h-9 rounded-xl object-cover"
                />
                <span className="absolute -top-1 -right-1 w-2.5 h-2.5 rounded-full bg-orange-500 ring-2 ring-white" />
              </div>
              <div>
                <p className="text-sm font-bold leading-tight text-slate-900">App Space</p>
                <p className="text-[11px] text-slate-500">DXP2800 · v{version}</p>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setSidebarOpen(false)}
              className="lg:hidden p-1 rounded-lg text-slate-400 hover:text-slate-700"
            >
              <X className="w-4 h-4" />
            </button>
          </div>

          {/* 6 Main Navigation Sections */}
          <nav className="space-y-1" aria-label="Primary Navigation">
            {NAV_ITEMS.map((item) => {
              const Icon = item.icon;
              const active = section === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => navigate(item.id)}
                  className={`w-full flex items-center justify-between gap-3 px-3 py-2.5 rounded-xl text-xs font-semibold transition-all cursor-pointer ${
                    active
                      ? 'bg-blue-600 text-white shadow-xs'
                      : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
                  }`}
                >
                  <span className="flex items-center gap-2.5">
                    <Icon className="w-4 h-4" />
                    <span>{item.label}</span>
                  </span>
                  {item.id === 'installed' && installed.length > 0 && (
                    <span
                      className={`px-1.5 py-0.5 rounded-full text-[10px] font-semibold ${
                        active ? 'bg-white/20 text-white' : 'bg-orange-100 text-orange-700'
                      }`}
                    >
                      {installed.length}
                    </span>
                  )}
                  {item.id === 'store' && apps.length > 0 && (
                    <span
                      className={`px-1.5 py-0.5 rounded-full text-[10px] ${
                        active ? 'bg-white/20 text-white' : 'bg-slate-200/80 text-slate-700'
                      }`}
                    >
                      {apps.length}
                    </span>
                  )}
                </button>
              );
            })}
          </nav>
        </div>

        {/* Bottom Storage & Engine Quick Summary */}
        <div className="p-4 border-t border-slate-200/80 space-y-2.5">
          <div className="rounded-xl bg-slate-50 border border-slate-200/80 p-3 space-y-1">
            <p className="text-[10px] font-semibold uppercase tracking-wider text-slate-400">
              Active Share Base
            </p>
            <p className="text-xs font-mono text-slate-700 truncate" title={settings.sharedFolderBase}>
              {settings.sharedFolderBase}
            </p>
          </div>
          <p className="text-[11px] text-slate-400 px-1">
            App Space · UGOS Pro
          </p>
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Top Desktop & Mobile Toolbar */}
        <header className="sticky top-0 z-30 bg-white/95 backdrop-blur-md border-b border-slate-200/80 px-3 sm:px-6 py-2.5 sm:py-3 flex items-center justify-between gap-2 sm:gap-3">
          <div className="flex items-center gap-2 sm:gap-3 flex-1 min-w-0">
            <button
              type="button"
              onClick={() => setSidebarOpen(true)}
              className="lg:hidden p-2.5 rounded-xl border border-slate-200 bg-white text-slate-600 hover:bg-slate-50 cursor-pointer shrink-0"
              aria-label="Open menu"
            >
              <Menu className="w-4 h-4" />
            </button>

            {/* Global Search Shortcut */}
            <div className="relative flex-1 min-w-0 max-w-md">
              <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                ref={searchInputRef}
                type="text"
                value={globalSearch}
                onChange={(e) => {
                  setGlobalSearch(e.target.value);
                  if (section !== 'store') setSection('store');
                }}
                onFocus={() => {
                  if (globalSearch.trim() && section !== 'store') setSection('store');
                }}
                placeholder="Search apps... (⌘K)"
                className="w-full pl-9 pr-3 sm:pr-14 py-2 rounded-xl border border-slate-200 bg-slate-50/80 focus:bg-white focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 text-xs outline-none transition-all"
              />
              <kbd className="hidden sm:inline-flex items-center px-1.5 py-0.5 rounded bg-white border border-slate-200 text-[10px] font-mono text-slate-400 absolute right-2.5 top-1/2 -translate-y-1/2">
                ⌘K
              </kbd>
            </div>
          </div>

          {/* Right Toolbar Pills */}
          <div className="flex items-center gap-1.5 sm:gap-2 shrink-0">
            <button
              type="button"
              onClick={() => setImportOpen(true)}
              className="inline-flex items-center gap-1.5 px-3 sm:px-3.5 py-2 rounded-xl bg-orange-600 hover:bg-orange-700 text-white text-xs font-semibold shadow-xs transition-colors cursor-pointer"
            >
              <DownloadCloud className="w-3.5 h-3.5" />
              <span>Import</span>
            </button>

            <button
              type="button"
              onClick={() => navigate('settings')}
              title={docker.message || docker.socketPath}
              className={`inline-flex items-center gap-1.5 px-2.5 sm:px-3 py-2 sm:py-1.5 rounded-xl border text-xs font-medium cursor-pointer transition-colors ${
                docker.accessible
                  ? 'border-emerald-200 bg-emerald-50 text-emerald-800 hover:bg-emerald-100'
                  : 'border-orange-200 bg-orange-50 text-orange-800 hover:bg-orange-100'
              }`}
            >
              {docker.accessible ? (
                <ShieldCheck className="w-3.5 h-3.5 text-emerald-600 shrink-0" />
              ) : (
                <ShieldAlert className="w-3.5 h-3.5 text-orange-600 shrink-0" />
              )}
              <span className="hidden sm:inline">
                Docker: {docker.accessible ? 'Live' : 'Simulation'}
              </span>
              <span className="sm:hidden">
                {docker.accessible ? 'Live' : 'Sim'}
              </span>
            </button>

            <div className="hidden md:inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border border-slate-200 bg-slate-50 text-xs text-slate-700">
              <UserCheck className="w-3.5 h-3.5 text-blue-600" />
              <span className="font-medium">{authUser}</span>
              <span className="text-[10px] uppercase px-1.5 py-0.2 rounded bg-white border border-slate-200 text-slate-500 font-mono">
                {authRole}
              </span>
            </div>
          </div>
        </header>

        {/* Offline / Preview Banner when Go backend isn't running */}
        {offlineMode && (
          <div className="mx-4 sm:mx-6 mt-4 rounded-xl border border-amber-300 bg-amber-50 px-4 py-2.5 flex flex-wrap items-center justify-between gap-3 text-xs text-amber-900">
            <div className="flex items-center gap-2">
              <AlertTriangle className="w-4 h-4 text-amber-600 shrink-0" />
              <span>
                <strong>Offline Preview Mode:</strong> Go backend (<code className="font-mono">/api/v1</code>) is not reachable. Displaying interactive local simulation data until backend is connected.
              </span>
            </div>
            <button
              type="button"
              onClick={() => void loadAll()}
              className="px-3 py-1 rounded-lg bg-amber-200/70 hover:bg-amber-200 text-amber-950 font-semibold cursor-pointer"
            >
              Retry Connection
            </button>
          </div>
        )}

        {/* Active View */}
        <main className="flex-1 p-3 sm:p-6 pb-24 lg:pb-6 max-w-[1440px] w-full mx-auto min-w-0">
          {section === 'home' && (
            <HomeView
              apps={apps}
              installed={installed}
              catalogs={catalogs}
              docker={docker}
              settings={settings}
              offlineMode={offlineMode}
              onNavigate={navigate}
              onOpenImport={() => setImportOpen(true)}
              onSelectApp={(app) => {
                setSelectedDetailApp(app);
                navigate('store');
              }}
              onQuickInstall={handleInstallCatalogApp}
            />
          )}

          {section === 'store' && (
            <AppStoreView
              apps={apps}
              catalogs={catalogs}
              loading={loadingApps}
              searchQuery={globalSearch}
              onSearchChange={setGlobalSearch}
              selectedApp={selectedDetailApp}
              onSelectApp={setSelectedDetailApp}
              onInstallApp={handleInstallCatalogApp}
              onRefreshCatalogs={refreshAppsAndCatalogs}
            />
          )}

          {section === 'installed' && (
            <InstalledAppsView
              installed={installed}
              loading={loadingInstalled}
              onRefresh={reloadInstalled}
              onNotify={notify}
            />
          )}

          {section === 'custom' && (
            <CustomAppBuilder
              settings={settings}
              templates={templates}
              onRefreshTemplates={reloadTemplates}
              onLaunchWizard={handleLaunchCustomWizard}
              onNotify={notify}
            />
          )}

          {section === 'catalogs' && (
            <CatalogsView
              catalogs={catalogs}
              onRefresh={reloadCatalogsAndApps}
              onNotify={notify}
            />
          )}

          {section === 'settings' && (
            <SettingsView
              settings={settings}
              docker={docker}
              auditLogs={auditLogs}
              onSaveSettings={handleSaveSettings}
              onRefreshDiagnostics={refreshDiagnostics}
              onNotify={notify}
            />
          )}
        </main>
      </div>

      {/* 6-Step Install Wizard Modal */}
      {wizardState && (
        <InstallWizard
          initialConfig={wizardState.config}
          repositoryLabel={wizardState.repositoryLabel}
          versionLabel={wizardState.versionLabel}
          settings={settings}
          installedApps={installed}
          onClose={() => setWizardState(null)}
          onDeployed={() => {
            void reloadInstalled();
            notify('success', `Deployed ${wizardState.config.title || wizardState.config.name}.`);
          }}
        />
      )}

      {/* Import Center Modal */}
      {importOpen && (
        <ImportCenter
          onClose={() => setImportOpen(false)}
          onDeployed={() => void reloadInstalled()}
          onCustomizeInWizard={handleLaunchCustomWizard}
          onNotify={notify}
        />
      )}

      {/* Mobile Bottom Navigation */}
      <nav
        aria-label="Mobile Navigation"
        className="lg:hidden fixed bottom-0 inset-x-0 z-30 bg-white/95 backdrop-blur-md border-t border-slate-200 px-1 py-1 grid grid-cols-5 gap-0.5 shadow-lg"
      >
        {NAV_ITEMS.slice(0, 5).map((item) => {
          const Icon = item.icon;
          const active = section === item.id;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => navigate(item.id)}
              className={`relative flex flex-col items-center justify-center gap-0.5 py-1.5 px-1 rounded-xl text-[10px] font-semibold transition-colors cursor-pointer ${
                active
                  ? 'text-blue-600 bg-blue-50/80'
                  : 'text-slate-500 hover:text-slate-900'
              }`}
            >
              <Icon className="w-4 h-4" />
              <span className="truncate max-w-full">
                {item.id === 'home'
                  ? 'Home'
                  : item.id === 'store'
                    ? 'Store'
                    : item.id === 'installed'
                      ? 'Apps'
                      : item.id === 'custom'
                        ? 'Custom'
                        : 'Repos'}
              </span>
              {item.id === 'installed' && installed.length > 0 && (
                <span className="absolute top-1 right-2.5 min-w-[14px] h-[14px] px-1 rounded-full bg-orange-600 text-white text-[9px] flex items-center justify-center leading-none">
                  {installed.length}
                </span>
              )}
            </button>
          );
        })}
      </nav>

      {/* Toast Stack */}
      {toasts.length > 0 && (
        <div className="fixed bottom-20 lg:bottom-4 right-3 left-3 sm:left-auto sm:right-4 z-[60] flex flex-col gap-2 sm:max-w-sm">
          {toasts.map((t) => (
            <div
              key={t.id}
              className={`rounded-xl border px-4 py-3 shadow-lg text-xs font-medium flex items-start gap-2.5 bg-white ${
                t.kind === 'error'
                  ? 'border-rose-300 text-rose-800'
                  : t.kind === 'success'
                    ? 'border-emerald-300 text-emerald-800'
                    : 'border-blue-200 text-slate-800'
              }`}
            >
              {t.kind === 'error' ? (
                <XCircle className="w-4 h-4 text-rose-600 shrink-0 mt-0.5" />
              ) : (
                <CheckCircle2
                  className={`w-4 h-4 shrink-0 mt-0.5 ${
                    t.kind === 'success' ? 'text-emerald-600' : 'text-blue-600'
                  }`}
                />
              )}
              <span className="flex-1">{t.text}</span>
              <button
                type="button"
                onClick={() => setToasts((prev) => prev.filter((item) => item.id !== t.id))}
                className="text-slate-400 hover:text-slate-600 cursor-pointer"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
