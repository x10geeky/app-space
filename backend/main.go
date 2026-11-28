package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"ugos-appstore/backend/internal/auth"
	"ugos-appstore/backend/internal/catalogs"
	"ugos-appstore/backend/internal/db"
	"ugos-appstore/backend/internal/engine"
	"ugos-appstore/backend/internal/models"
)

const appVersion = "0.1.0"

type serverConfig struct {
	ListenAddr  string
	DataDir     string
	DBPath      string
	StorageBase string
	FrontendDir string
	AuthMode    string
}

func loadServerConfig(args []string) (serverConfig, error) {
	fs := flag.NewFlagSet("ugos-appstore", flag.ContinueOnError)
	addrFlag := fs.String("addr", "", "HTTP listen address (e.g. 0.0.0.0:8090)")
	portFlag := fs.String("port", "", "HTTP listen port (default 8090)")
	dataDirFlag := fs.String("data-dir", "", "Store metadata directory")
	dbPathFlag := fs.String("db-path", "", "SQLite database file path")
	storageBaseFlag := fs.String("storage-base", "", "Default UGOS shared folder base path")
	frontendDirFlag := fs.String("frontend-dir", "", "Static frontend build directory")
	authModeFlag := fs.String("auth-mode", "", "UGOS auth mode (auto, dev, strict)")

	if err := fs.Parse(args); err != nil {
		return serverConfig{}, err
	}

	storageBase := firstNonEmpty(*storageBaseFlag, os.Getenv("UGOS_STORAGE_BASE"))
	dataDir := firstNonEmpty(*dataDirFlag, os.Getenv("UGOS_DATA_DIR"))
	if dataDir == "" {
		if storageBase != "" {
			dataDir = filepath.Join(filepath.Clean(storageBase), "docker", "ugos-community-store")
		} else {
			dataDir = "./data"
		}
	}
	absDataDir, err := filepath.Abs(dataDir)
	if err == nil {
		dataDir = absDataDir
	}

	dbPath := firstNonEmpty(*dbPathFlag, os.Getenv("UGOS_DB_PATH"))
	if dbPath == "" {
		dbPath = filepath.Join(dataDir, "database", "appstore.db")
	}

	listenAddr := firstNonEmpty(*addrFlag, os.Getenv("UGOS_ADDR"))
	if listenAddr == "" {
		port := firstNonEmpty(*portFlag, os.Getenv("UGOS_PORT"), os.Getenv("PORT"), "8090")
		if strings.Contains(port, ":") {
			listenAddr = port
		} else {
			listenAddr = "0.0.0.0:" + port
		}
	}

	frontendDir := resolveFrontendDir(firstNonEmpty(*frontendDirFlag, os.Getenv("UGOS_FRONTEND_DIR")))
	authMode := firstNonEmpty(*authModeFlag, os.Getenv("UGOS_AUTH_MODE"), "auto")

	return serverConfig{
		ListenAddr:  listenAddr,
		DataDir:     dataDir,
		DBPath:      dbPath,
		StorageBase: storageBase,
		FrontendDir: frontendDir,
		AuthMode:    authMode,
	}, nil
}

func resolveFrontendDir(explicit string) string {
	candidates := make([]string, 0, 5)
	if explicit != "" {
		candidates = append(candidates, explicit)
	}
	candidates = append(candidates,
		"./www",
		"./frontend/dist",
		"../frontend/dist",
		"./dist",
	)
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "www"),
			filepath.Join(exeDir, "..", "www"),
			filepath.Join(exeDir, "frontend", "dist"),
			filepath.Join(exeDir, "..", "frontend", "dist"),
			filepath.Join(exeDir, "dist"),
		)
	}
	for _, c := range candidates {
		index := filepath.Join(c, "index.html")
		if info, err := os.Stat(index); err == nil && !info.IsDir() {
			if abs, absErr := filepath.Abs(c); absErr == nil {
				return abs
			}
			return c
		}
	}
	return explicit
}

// AppServer coordinates HTTP API routing, SQLite persistence, catalog sync, auth, and Docker engine operations.
type AppServer struct {
	store       *db.Store
	auth        *auth.Adapter
	catalogs    *catalogs.Manager
	engine      *engine.Engine
	dataDir     string
	storageBase string
	frontendDir string
	refreshMu   sync.Mutex
}

// NewAppServer initializes persistence, engine, catalogs, and default store settings.
func NewAppServer(cfg serverConfig) (*AppServer, error) {
	for _, sub := range []string{"database", "catalog-cache", "imports", "templates", "deployments"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("create store subdirectory %s: %w", sub, err)
		}
	}

	store, err := db.NewStore(cfg.DBPath)
	if err != nil {
		return nil, err
	}

	cacheDir := filepath.Join(cfg.DataDir, "catalog-cache")
	srv := &AppServer{
		store:       store,
		auth:        auth.NewAdapterWithConfig(cfg.AuthMode, os.Getenv("UGOS_ADMIN_TOKEN")),
		catalogs:    catalogs.NewManager(cacheDir),
		engine:      engine.NewEngine(cfg.DataDir),
		dataDir:     cfg.DataDir,
		storageBase: cfg.StorageBase,
		frontendDir: cfg.FrontendDir,
	}

	if err := srv.ensureInitialSettings(); err != nil {
		return nil, err
	}
	if err := srv.ensureInitialCatalogs(); err != nil {
		log.Printf("warning: initial catalog sync encountered an issue: %v", err)
	}
	return srv, nil
}

// Close closes underlying store resources.
func (s *AppServer) Close() error {
	if s.store != nil {
		return s.store.Close()
	}
	return nil
}

func (s *AppServer) ensureInitialSettings() error {
	existing, found, err := s.store.GetSettings()
	if err != nil {
		return err
	}
	shares := discoverAvailableShares(s.dataDir, existing.SharedFolderBase, s.storageBase)
	if found {
		if existing.SharedFolderBase == "" && len(shares) > 0 {
			existing.SharedFolderBase = shares[0]
		}
		existing.AvailableShares = shares
		return s.store.SaveSettings(existing)
	}

	defaultBase := ""
	if s.storageBase != "" {
		defaultBase = filepath.Clean(s.storageBase)
	} else if len(shares) > 0 {
		defaultBase = shares[0]
	}

	tz := strings.TrimSpace(os.Getenv("TZ"))
	if tz == "" {
		tz = "UTC"
	}
	defaults := models.StoreSettings{
		SharedFolderBase: defaultBase,
		DefaultPUID:      "1000",
		DefaultPGID:      "1000",
		DefaultTZ:        tz,
		AvailableShares:  shares,
	}
	return s.store.SaveSettings(defaults)
}

func discoverAvailableShares(dataDir, configuredBase, envBase string) []string {
	seen := make(map[string]bool)
	shares := make([]string, 0, 4)

	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if clean == "/" || seen[clean] {
			return
		}
		seen[clean] = true
		shares = append(shares, clean)
	}

	// Discover mounted UGOS /volume* shares dynamically without hardcoding /volume1.
	if matches, err := filepath.Glob("/volume*"); err == nil {
		sort.Strings(matches)
		for _, m := range matches {
			if info, statErr := os.Stat(m); statErr == nil && info.IsDir() {
				add(m)
			}
		}
	}

	if envBase != "" {
		add(envBase)
	}
	if configuredBase != "" {
		add(configuredBase)
	}

	if len(shares) == 0 {
		fallback := filepath.Join(dataDir, "shares")
		_ = os.MkdirAll(fallback, 0o755)
		add(fallback)
	}
	return shares
}

func (s *AppServer) ensureInitialCatalogs() error {
	sources, err := s.store.ListCatalogSources()
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		sources = s.catalogs.DefaultSources()
		if err := s.store.SaveCatalogSources(sources); err != nil {
			return err
		}
	}

	apps, err := s.store.ListCatalogApps()
	if err != nil {
		return err
	}
	if len(apps) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err = s.refreshSources(ctx, "")
		return err
	}
	return nil
}

// Handler returns the HTTP handler with CORS and API routes mounted.
func (s *AppServer) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/v1/settings", s.handleUpdateSettings)

	mux.HandleFunc("GET /api/v1/catalogs", s.handleListCatalogs)
	mux.HandleFunc("POST /api/v1/catalogs", s.handleAddCatalog)
	mux.HandleFunc("PUT /api/v1/catalogs/{id}", s.handleUpdateCatalog)
	mux.HandleFunc("DELETE /api/v1/catalogs/{id}", s.handleDeleteCatalog)
	mux.HandleFunc("POST /api/v1/catalogs/refresh", s.handleRefreshCatalogs)

	mux.HandleFunc("GET /api/v1/apps", s.handleListApps)
	mux.HandleFunc("GET /api/v1/apps/{id}", s.handleGetApp)

	mux.HandleFunc("GET /api/v1/templates", s.handleListTemplates)
	mux.HandleFunc("POST /api/v1/templates", s.handleCreateTemplate)
	mux.HandleFunc("PUT /api/v1/templates/{id}", s.handleUpdateTemplate)
	mux.HandleFunc("DELETE /api/v1/templates/{id}", s.handleDeleteTemplate)

	mux.HandleFunc("POST /api/v1/compose/preview", s.handleComposePreview)
	mux.HandleFunc("POST /api/v1/import/compose", s.handleImportCompose)
	mux.HandleFunc("POST /api/v1/import/cli", s.handleImportCLI)

	mux.HandleFunc("GET /api/v1/installed", s.handleListInstalled)
	mux.HandleFunc("POST /api/v1/installed", s.handleDeployApp)
	mux.HandleFunc("POST /api/v1/installed/{id}/action", s.handleInstalledAction)
	mux.HandleFunc("GET /api/v1/installed/{id}/logs", s.handleInstalledLogs)
	mux.HandleFunc("DELETE /api/v1/installed/{id}", s.handleUninstallApp)

	mux.HandleFunc("GET /api/v1/audit-logs", s.handleListAuditLogs)

	mux.HandleFunc("/", s.handleStaticOrNotFound)

	return withCORS(mux)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-UGOS-User, X-UGOS-Role")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *AppServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, false)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	dockerStatus := s.engine.CheckPermissions(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"version":  appVersion,
		"authUser": u,
		"docker":   dockerStatus,
	})
}

func (s *AppServer) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, false); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	settings, found, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		_ = s.ensureInitialSettings()
		settings, _, _ = s.store.GetSettings()
	}
	settings.AvailableShares = discoverAvailableShares(s.dataDir, settings.SharedFolderBase, s.storageBase)
	writeJSON(w, http.StatusOK, settings)
}

func (s *AppServer) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	var req models.StoreSettings
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	base := strings.TrimSpace(req.SharedFolderBase)
	if base == "" {
		writeError(w, http.StatusBadRequest, "sharedFolderBase is required")
		return
	}
	cleanBase := filepath.Clean(base)
	if !filepath.IsAbs(cleanBase) {
		writeError(w, http.StatusBadRequest, "sharedFolderBase must be an absolute path")
		return
	}
	if isForbiddenSystemPath(cleanBase) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("refusing system directory %q as sharedFolderBase", cleanBase))
		return
	}
	req.SharedFolderBase = cleanBase
	if strings.TrimSpace(req.DefaultPUID) == "" {
		req.DefaultPUID = "1000"
	}
	if strings.TrimSpace(req.DefaultPGID) == "" {
		req.DefaultPGID = "1000"
	}
	if strings.TrimSpace(req.DefaultTZ) == "" {
		req.DefaultTZ = "UTC"
	}
	req.AvailableShares = discoverAvailableShares(s.dataDir, req.SharedFolderBase, s.storageBase)

	if err := s.store.SaveSettings(req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(u.Username, "SETTINGS_UPDATE", req.SharedFolderBase, "ok", fmt.Sprintf("Updated base=%s PUID=%s PGID=%s TZ=%s", req.SharedFolderBase, req.DefaultPUID, req.DefaultPGID, req.DefaultTZ))
	writeJSON(w, http.StatusOK, req)
}

func (s *AppServer) handleListCatalogs(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, false); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	sources, err := s.store.ListCatalogSources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sources == nil {
		sources = []models.CatalogSource{}
	}
	writeJSON(w, http.StatusOK, sources)
}

func (s *AppServer) handleAddCatalog(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	var req struct {
		Name        string `json:"name"`
		URL         string `json:"url"`
		AdapterType string `json:"adapterType"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	rawURL := strings.TrimSpace(req.URL)
	if name == "" {
		writeError(w, http.StatusBadRequest, "catalog name is required")
		return
	}
	if err := validateHTTPURL(rawURL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	adapterType := strings.TrimSpace(req.AdapterType)
	if adapterType == "" {
		adapterType = "custom"
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	id := slugify(name)
	if existing, err := s.store.ListCatalogSources(); err == nil {
		for _, item := range existing {
			if item.ID == id {
				id = id + "-" + randomHex(3)
				break
			}
		}
	}

	src := models.CatalogSource{
		ID:          id,
		Name:        name,
		URL:         rawURL,
		AdapterType: adapterType,
		Enabled:     enabled,
		Status:      "disabled",
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}

	if enabled {
		apps, updated := s.catalogs.RefreshSource(r.Context(), src)
		src = updated
		if err := s.store.UpsertCatalogSource(src); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.store.ReplaceCatalogAppsForSource(src.ID, apps); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if err := s.store.UpsertCatalogSource(src); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	s.recordAudit(u.Username, "CATALOG_ADD", src.Name, src.Status, fmt.Sprintf("Added repository %s (%s)", src.URL, src.Status))
	writeJSON(w, http.StatusCreated, src)
}

func (s *AppServer) handleUpdateCatalog(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	sources, err := s.store.ListCatalogSources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var current *models.CatalogSource
	for i := range sources {
		if sources[i].ID == id {
			current = &sources[i]
			break
		}
	}
	if current == nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("catalog source %q not found", id))
		return
	}

	var req struct {
		Name        *string `json:"name"`
		URL         *string `json:"url"`
		AdapterType *string `json:"adapterType"`
		Enabled     *bool   `json:"enabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated := *current
	urlChanged := false
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		updated.Name = strings.TrimSpace(*req.Name)
	}
	if req.URL != nil && strings.TrimSpace(*req.URL) != "" {
		newURL := strings.TrimSpace(*req.URL)
		if newURL != updated.URL {
			if err := validateHTTPURL(newURL); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			urlChanged = true
			updated.URL = newURL
		}
	}
	if req.AdapterType != nil && strings.TrimSpace(*req.AdapterType) != "" {
		updated.AdapterType = strings.TrimSpace(*req.AdapterType)
	}
	if req.Enabled != nil {
		updated.Enabled = *req.Enabled
	}

	if !updated.Enabled {
		updated.Status = "disabled"
		updated.LastError = ""
		updated.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := s.store.UpsertCatalogSource(updated); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if urlChanged || !current.Enabled {
		apps, refreshed := s.catalogs.RefreshSource(r.Context(), updated)
		updated = refreshed
		if err := s.store.UpsertCatalogSource(updated); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(apps) > 0 || updated.Status == "ready" {
			if err := s.store.ReplaceCatalogAppsForSource(updated.ID, apps); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	} else {
		updated.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := s.store.UpsertCatalogSource(updated); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	s.recordAudit(u.Username, "CATALOG_UPDATE", updated.Name, updated.Status, fmt.Sprintf("Updated repository %s", updated.ID))
	writeJSON(w, http.StatusOK, updated)
}

func (s *AppServer) handleDeleteCatalog(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	switch id {
	case "linuxserver", "bigbear", "official":
		writeError(w, http.StatusBadRequest, "built-in repositories cannot be deleted; disable them instead")
		return
	}

	sources, err := s.store.ListCatalogSources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	found := false
	for _, src := range sources {
		if src.ID == id {
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("catalog source %q not found", id))
		return
	}

	if err := s.store.DeleteCatalogSource(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(u.Username, "CATALOG_DELETE", id, "ok", "Deleted custom catalog repository")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *AppServer) handleRefreshCatalogs(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	targetID := strings.TrimSpace(r.URL.Query().Get("id"))
	if targetID == "" && r.Body != nil {
		var body struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
		targetID = strings.TrimSpace(body.ID)
	}

	sources, err := s.refreshSources(r.Context(), targetID)
	if err != nil {
		if errors.Is(err, errNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	targetLabel := targetID
	if targetLabel == "" {
		targetLabel = "all"
	}
	s.recordAudit(u.Username, "CATALOG_REFRESH", targetLabel, "ok", fmt.Sprintf("Refreshed %d catalog source(s)", len(sources)))
	writeJSON(w, http.StatusOK, sources)
}

var errNotFound = errors.New("not found")

func (s *AppServer) refreshSources(ctx context.Context, targetID string) ([]models.CatalogSource, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	sources, err := s.store.ListCatalogSources()
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		sources = s.catalogs.DefaultSources()
	}

	if targetID != "" {
		idx := -1
		for i := range sources {
			if sources[i].ID == targetID {
				idx = i
				break
			}
		}
		if idx == -1 {
			return nil, fmt.Errorf("%w: catalog source %q", errNotFound, targetID)
		}
		if !sources[idx].Enabled {
			sources[idx].Status = "disabled"
			sources[idx].LastError = ""
			sources[idx].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			if err := s.store.SaveCatalogSources(sources); err != nil {
				return nil, err
			}
			return sources, nil
		}
		apps, updated := s.catalogs.RefreshSource(ctx, sources[idx])
		sources[idx] = updated
		if err := s.store.SaveCatalogSources(sources); err != nil {
			return nil, err
		}
		if len(apps) > 0 || updated.Status == "ready" {
			if err := s.store.ReplaceCatalogAppsForSource(updated.ID, apps); err != nil {
				return nil, err
			}
		}
		return sources, nil
	}

	enabledSources := make([]models.CatalogSource, 0, len(sources))
	for _, src := range sources {
		if src.Enabled {
			enabledSources = append(enabledSources, src)
		}
	}

	apps, updatedEnabled := s.catalogs.RefreshAll(ctx, enabledSources)
	updatedByID := make(map[string]models.CatalogSource, len(updatedEnabled))
	for _, src := range updatedEnabled {
		updatedByID[src.ID] = src
	}

	appsByRepo := make(map[string][]models.CatalogApp)
	for _, app := range apps {
		appsByRepo[app.RepositoryID] = append(appsByRepo[app.RepositoryID], app)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for i := range sources {
		if !sources[i].Enabled {
			sources[i].Status = "disabled"
			sources[i].LastError = ""
			continue
		}
		if upd, ok := updatedByID[sources[i].ID]; ok {
			sources[i] = upd
		} else {
			sources[i].UpdatedAt = now
		}
	}

	if err := s.store.SaveCatalogSources(sources); err != nil {
		return nil, err
	}
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		repoApps := appsByRepo[src.ID]
		if len(repoApps) > 0 || src.Status == "ready" {
			if err := s.store.ReplaceCatalogAppsForSource(src.ID, repoApps); err != nil {
				return nil, err
			}
		}
	}
	return sources, nil
}

func (s *AppServer) handleListApps(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, false); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	sources, err := s.store.ListCatalogSources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	enabledRepos := make(map[string]bool, len(sources))
	for _, src := range sources {
		if src.Enabled {
			enabledRepos[src.ID] = true
		}
	}

	apps, err := s.store.ListCatalogApps()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	installed, err := s.store.ListInstalledApps()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	repoID := strings.TrimSpace(r.URL.Query().Get("repoId"))

	filtered := make([]models.CatalogApp, 0, len(apps))
	for _, app := range apps {
		if !enabledRepos[app.RepositoryID] {
			continue
		}
		if repoID != "" && !strings.EqualFold(repoID, "all") && app.RepositoryID != repoID {
			continue
		}
		if category != "" && !strings.EqualFold(category, "All Apps") && !strings.EqualFold(category, "all") && !strings.EqualFold(app.Category, category) {
			continue
		}
		if q != "" && !matchesAppQuery(app, q) {
			continue
		}
		app.Installed = isCatalogAppInstalled(app, installed)
		filtered = append(filtered, app)
	}
	writeJSON(w, http.StatusOK, filtered)
}

func (s *AppServer) handleGetApp(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, false); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	app, found, err := s.store.GetCatalogApp(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("app %q not found", id))
		return
	}
	if installed, err := s.store.ListInstalledApps(); err == nil {
		app.Installed = isCatalogAppInstalled(app, installed)
	}
	writeJSON(w, http.StatusOK, app)
}

func matchesAppQuery(app models.CatalogApp, q string) bool {
	return strings.Contains(strings.ToLower(app.Title), q) ||
		strings.Contains(strings.ToLower(app.Name), q) ||
		strings.Contains(strings.ToLower(app.Description), q) ||
		strings.Contains(strings.ToLower(app.Category), q) ||
		strings.Contains(strings.ToLower(app.Publisher), q) ||
		strings.Contains(strings.ToLower(app.Image), q)
}

func isCatalogAppInstalled(app models.CatalogApp, installed []models.InstalledApp) bool {
	for _, inst := range installed {
		if inst.ID == app.ID || inst.Config.ID == app.ID || strings.EqualFold(inst.Name, app.Name) {
			return true
		}
	}
	return false
}

func (s *AppServer) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, false)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	templates, err := s.store.ListTemplates()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if templates == nil {
		templates = []models.AppConfig{}
	}
	for i := range templates {
		templates[i].Environment = auth.MarkSecretEnvVars(templates[i].Environment)
		if !u.IsAdmin {
			templates[i] = auth.MaskAppConfig(templates[i])
		}
	}
	writeJSON(w, http.StatusOK, templates)
}

func (s *AppServer) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	var cfg models.AppConfig
	if err := decodeJSON(w, r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.prepareTemplateConfig(&cfg, ""); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpsertTemplate(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(u.Username, "TEMPLATE_CREATE", cfg.Title, "ok", fmt.Sprintf("Saved template %s (%s)", cfg.ID, cfg.Image))
	writeJSON(w, http.StatusCreated, cfg)
}

func (s *AppServer) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	if _, found, err := s.store.GetTemplate(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("template %q not found", id))
		return
	}

	var cfg models.AppConfig
	if err := decodeJSON(w, r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.prepareTemplateConfig(&cfg, id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpsertTemplate(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(u.Username, "TEMPLATE_UPDATE", cfg.Title, "ok", fmt.Sprintf("Updated template %s", cfg.ID))
	writeJSON(w, http.StatusOK, cfg)
}

func (s *AppServer) prepareTemplateConfig(cfg *models.AppConfig, forceID string) error {
	cfg.Image = strings.TrimSpace(cfg.Image)
	if cfg.Image == "" {
		return errors.New("image is required")
	}
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.Title = strings.TrimSpace(cfg.Title)
	if cfg.Name == "" {
		if cfg.Title != "" {
			cfg.Name = slugify(cfg.Title)
		} else {
			cfg.Name = slugify(cfg.Image)
		}
	}
	if cfg.Title == "" {
		cfg.Title = cfg.Name
	}
	if forceID != "" {
		cfg.ID = forceID
	} else if strings.TrimSpace(cfg.ID) == "" {
		cfg.ID = "tpl-" + slugify(cfg.Name) + "-" + randomHex(3)
	}
	cfg.Environment = auth.MarkSecretEnvVars(cfg.Environment)
	if compose, err := s.engine.GenerateCompose(*cfg); err == nil {
		cfg.ComposeYAML = compose
	}
	return nil
}

func (s *AppServer) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	if _, found, err := s.store.GetTemplate(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("template %q not found", id))
		return
	}
	if err := s.store.DeleteTemplate(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(u.Username, "TEMPLATE_DELETE", id, "ok", "Deleted custom template")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *AppServer) handleComposePreview(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, true); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	var cfg models.AppConfig
	if err := decodeJSON(w, r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	usedPorts, err := s.usedPortsExcluding(cfg.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res := s.engine.ValidateConfig(cfg, usedPorts)
	writeJSON(w, http.StatusOK, res)
}

func (s *AppServer) handleImportCompose(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	var req struct {
		YAML        string `json:"yaml"`
		ComposeYAML string `json:"composeYaml"`
		ProjectName string `json:"projectName"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	yamlText := req.YAML
	if strings.TrimSpace(yamlText) == "" {
		yamlText = req.ComposeYAML
	}
	res, err := s.engine.ParseComposeYAML(yamlText)
	if err != nil {
		s.recordAudit(u.Username, "IMPORT_COMPOSE", "compose.yaml", "error", err.Error())
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.ProjectName) != "" {
		res.ProjectName = strings.TrimSpace(req.ProjectName)
	}
	for i := range res.Services {
		res.Services[i].Environment = auth.MarkSecretEnvVars(res.Services[i].Environment)
	}
	s.recordAudit(u.Username, "IMPORT_COMPOSE", res.ProjectName, "ok", fmt.Sprintf("Parsed %d service(s)", len(res.Services)))
	writeJSON(w, http.StatusOK, res)
}

func (s *AppServer) handleImportCLI(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	var req struct {
		Command string `json:"command"`
		Cmd     string `json:"cmd"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cmdStr := req.Command
	if strings.TrimSpace(cmdStr) == "" {
		cmdStr = req.Cmd
	}
	res, err := s.engine.ParseDockerCLI(cmdStr)
	if err != nil {
		s.recordAudit(u.Username, "IMPORT_CLI", "docker run", "error", err.Error())
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res.Config.Environment = auth.MarkSecretEnvVars(res.Config.Environment)
	s.recordAudit(u.Username, "IMPORT_CLI", res.Config.Name, "ok", fmt.Sprintf("Parsed docker CLI (%d warning(s))", len(res.Warnings)))
	writeJSON(w, http.StatusOK, res)
}

func (s *AppServer) handleListInstalled(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, false)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	apps, err := s.store.ListInstalledApps()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if apps == nil {
		apps = []models.InstalledApp{}
	}
	for i := range apps {
		apps[i].Config.Environment = auth.MarkSecretEnvVars(apps[i].Config.Environment)
		if !u.IsAdmin {
			apps[i] = auth.MaskInstalledApp(apps[i])
		}
	}
	writeJSON(w, http.StatusOK, apps)
}

func (s *AppServer) handleDeployApp(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}

	var raw map[string]json.RawMessage
	if err := decodeJSON(w, r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req struct {
		Config      *models.AppConfig  `json:"config"`
		ProjectName string             `json:"projectName"`
		ComposeYAML string             `json:"composeYaml"`
		Services    []models.AppConfig `json:"services"`
		Repository  string             `json:"repository"`
		Version     string             `json:"version"`
	}
	rawBytes, _ := json.Marshal(raw)
	if err := json.Unmarshal(rawBytes, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	usedPorts, err := s.usedPortsExcluding("")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var deployed models.InstalledApp
	if len(req.Services) > 0 {
		accumulatedPorts := append([]int(nil), usedPorts...)
		for i := range req.Services {
			svc := &req.Services[i]
			svc.Environment = auth.MarkSecretEnvVars(svc.Environment)
			val := s.engine.ValidateConfig(*svc, accumulatedPorts)
			if !val.Valid {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error":      firstValidationError(val.Issues),
					"validation": val,
				})
				return
			}
			for _, p := range svc.Ports {
				if p.HostPort > 0 {
					accumulatedPorts = append(accumulatedPorts, p.HostPort)
				}
			}
		}
		projectName := strings.TrimSpace(req.ProjectName)
		if projectName == "" {
			projectName = req.Services[0].Name
		}
		deployed, err = s.engine.DeployComposeProject(r.Context(), projectName, req.ComposeYAML, req.Services)
		if err != nil {
			s.recordAudit(u.Username, "APP_INSTALL", projectName, "error", err.Error())
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if req.Repository != "" {
			deployed.Repository = req.Repository
		}
	} else {
		var cfg models.AppConfig
		if req.Config != nil {
			cfg = *req.Config
		} else if err := json.Unmarshal(rawBytes, &cfg); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg.Environment = auth.MarkSecretEnvVars(cfg.Environment)
		if cfg.ID != "" {
			if strings.HasPrefix(cfg.ID, "tpl-") {
				cfg.ID = ""
			} else if _, exists, _ := s.store.GetInstalledApp(cfg.ID); exists {
				cfg.ID = ""
			}
		}
		val := s.engine.ValidateConfig(cfg, usedPorts)
		if !val.Valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":      firstValidationError(val.Issues),
				"validation": val,
			})
			return
		}

		deployed, err = s.engine.DeployApp(r.Context(), cfg)
		if err != nil {
			s.recordAudit(u.Username, "APP_INSTALL", cfg.Name, "error", err.Error())
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if req.Repository != "" {
			deployed.Repository = req.Repository
		} else if cfg.RepositoryID != "" {
			deployed.Repository = s.resolveRepositoryName(cfg.RepositoryID)
		}
		if req.Version != "" {
			deployed.Version = req.Version
		}
	}

	if deployed.Repository == "" {
		deployed.Repository = "Custom"
	}
	if err := s.store.UpsertInstalledApp(deployed); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.recordAudit(u.Username, "APP_INSTALL", deployed.Title, deployed.Status, fmt.Sprintf("Deployed %s (%s)", deployed.Image, deployed.ID))
	writeJSON(w, http.StatusCreated, deployed)
}

func (s *AppServer) resolveRepositoryName(repoID string) string {
	sources, err := s.store.ListCatalogSources()
	if err != nil {
		return repoID
	}
	for _, src := range sources {
		if src.ID == repoID {
			return src.Name
		}
	}
	return repoID
}

func (s *AppServer) handleInstalledAction(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	app, found, err := s.store.GetInstalledApp(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("installed app %q not found", id))
		return
	}

	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	var newStatus string
	switch action {
	case "start", "stop", "restart", "update":
		newStatus, err = s.engine.ContainerAction(r.Context(), app, action)
	case "fix-permissions":
		newStatus, err = s.engine.FixPermissions(r.Context(), app, "1000:1000")
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unsupported action %q", req.Action))
		return
	}
	if err != nil {
		s.recordAudit(u.Username, "APP_"+strings.ToUpper(action), app.Title, "error", err.Error())
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if newStatus != "" {
		app.Status = newStatus
	}
	if err := s.store.UpsertInstalledApp(app); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.recordAudit(u.Username, "APP_"+strings.ToUpper(action), app.Title, app.Status, fmt.Sprintf("Executed %s on %s", action, app.ID))
	writeJSON(w, http.StatusOK, app)
}

func (s *AppServer) handleInstalledLogs(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, false); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	app, found, err := s.store.GetInstalledApp(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("installed app %q not found", id))
		return
	}
	logs, err := s.engine.GetLogs(r.Context(), app)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"id":   id,
		"logs": logs,
	})
}

func (s *AppServer) handleUninstallApp(w http.ResponseWriter, r *http.Request) {
	u, status, msg := s.auth.Authorize(r, true)
	if status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	id := r.PathValue("id")
	app, found, err := s.store.GetInstalledApp(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Sprintf("installed app %q not found", id))
		return
	}

	deleteData := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("deleteData")), "true")
	if err := s.engine.UninstallApp(r.Context(), app, deleteData); err != nil {
		s.recordAudit(u.Username, "APP_UNINSTALL", app.Title, "error", err.Error())
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.DeleteInstalledApp(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	detail := "Removed container/stack (persistent data preserved)"
	if deleteData {
		detail = fmt.Sprintf("Removed container/stack and deleted persistent data paths (%d)", len(app.DataPaths))
	}
	s.recordAudit(u.Username, "APP_UNINSTALL", app.Title, "ok", detail)
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":    true,
		"id":         id,
		"deleteData": deleteData,
	})
}

func (s *AppServer) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	if _, status, msg := s.auth.Authorize(r, false); status != 0 {
		auth.WriteAuthError(w, status, msg)
		return
	}
	logs, err := s.store.ListAuditLogs(200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if logs == nil {
		logs = []models.AuditLog{}
	}
	for i := range logs {
		logs[i].Details = auth.SanitizeAuditDetails(logs[i].Details)
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *AppServer) handleStaticOrNotFound(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "API endpoint not found")
		return
	}
	if s.frontendDir != "" {
		cleanRel := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), "/")
		target := filepath.Join(s.frontendDir, cleanRel)
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			http.ServeFile(w, r, target)
			return
		}
		index := filepath.Join(s.frontendDir, "index.html")
		if info, err := os.Stat(index); err == nil && !info.IsDir() {
			http.ServeFile(w, r, index)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"service": "UGOS Community App Store Backend",
		"version": appVersion,
		"status":  "running",
	})
}

func (s *AppServer) usedPortsExcluding(excludeID string) ([]int, error) {
	apps, err := s.store.ListInstalledApps()
	if err != nil {
		return nil, err
	}
	ports := make([]int, 0)
	for _, app := range apps {
		if excludeID != "" && app.ID == excludeID {
			continue
		}
		for _, p := range app.Config.Ports {
			if p.HostPort > 0 {
				ports = append(ports, p.HostPort)
			}
		}
	}
	return ports, nil
}

func (s *AppServer) recordAudit(user, action, target, status, details string) {
	entry := models.AuditLog{
		ID:        "audit-" + randomHex(6),
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Action:    action,
		Target:    target,
		User:      user,
		Status:    status,
		Details:   auth.SanitizeAuditDetails(details),
	}
	if err := s.store.AddAuditLog(entry); err != nil {
		log.Printf("warning: failed to persist audit log: %v", err)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	limited := http.MaxBytesReader(w, r.Body, 4<<20)
	defer limited.Close()
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON payload: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("error writing JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
	})
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q: must be http or https", u.Scheme)
	}
	if strings.TrimSpace(u.Host) == "" {
		return errors.New("URL host must not be empty")
	}
	return nil
}

func isForbiddenSystemPath(p string) bool {
	switch filepath.Clean(p) {
	case "/", "/bin", "/sbin", "/usr", "/etc", "/lib", "/lib64", "/var", "/boot", "/dev", "/proc", "/sys", "/System", "/Library":
		return true
	default:
		return false
	}
}

func firstValidationError(issues []models.ValidationIssue) string {
	for _, issue := range issues {
		if issue.Level == "error" {
			return issue.Message
		}
	}
	return "validation failed"
}

func slugify(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "item"
	}
	return out
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func main() {
	cfg, err := loadServerConfig(os.Args[1:])
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}

	srv, err := NewAppServer(cfg)
	if err != nil {
		log.Fatalf("failed to initialize app server: %v", err)
	}
	defer srv.Close()

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("UGOS Community App Store v%s listening on %s (data=%s, db=%s)", appVersion, cfg.ListenAddr, cfg.DataDir, cfg.DBPath)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down UGOS Community App Store server...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}
