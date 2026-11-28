package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugos-appstore/backend/internal/auth"
	"ugos-appstore/backend/internal/db"
	"ugos-appstore/backend/internal/models"
)

func TestSQLitePersistenceAcrossReopen(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "database", "appstore.db")

	store, err := db.NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	settings := models.StoreSettings{
		SharedFolderBase: filepath.Join(tmpDir, "volume2"),
		DefaultPUID:      "1024",
		DefaultPGID:      "100",
		DefaultTZ:        "America/Los_Angeles",
		AvailableShares:  []string{filepath.Join(tmpDir, "volume2")},
	}
	if err := store.SaveSettings(settings); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	tpl := models.AppConfig{
		ID:            "tpl-test-1",
		Name:          "notes-app",
		Title:         "Notes 'App' & \"Wiki\"\nLine2",
		ContainerName: "notes-app",
		Image:         "usememos/memos",
		Tag:           "latest",
		NetworkMode:   "bridge",
		Ports:         []models.PortMapping{{HostPort: 5230, ContainerPort: 5230, Protocol: "tcp"}},
		Volumes:       []models.VolumeMapping{{HostPath: filepath.Join(tmpDir, "memos"), ContainerPath: "/var/opt/memos"}},
		Environment:   []models.EnvVar{{Key: "API_SECRET", Value: "s3cr3t|pipe", IsSecret: true}},
		RestartPolicy: "unless-stopped",
	}
	if err := store.UpsertTemplate(tpl); err != nil {
		t.Fatalf("UpsertTemplate failed: %v", err)
	}

	installed := models.InstalledApp{
		ID:          "inst-1",
		Name:        "memos",
		Title:       "Memos",
		Status:      "simulated",
		Image:       "usememos/memos:latest",
		Version:     "latest",
		Repository:  "Custom",
		InstalledAt: "2026-11-16T00:00:00Z",
		Config:      tpl,
		ComposeYAML: "services:\n  memos:\n    image: usememos/memos:latest\n",
		DataPaths:   []string{filepath.Join(tmpDir, "memos")},
	}
	if err := store.UpsertInstalledApp(installed); err != nil {
		t.Fatalf("UpsertInstalledApp failed: %v", err)
	}

	if err := store.AddAuditLog(models.AuditLog{
		ID:        "audit-1",
		Timestamp: "2026-11-16T00:00:00Z",
		Action:    "TEMPLATE_CREATE",
		Target:    "notes-app",
		User:      "admin",
		Status:    "ok",
		Details:   "Created template with special chars: ' \" | \\ \n ok",
	}); err != nil {
		t.Fatalf("AddAuditLog failed: %v", err)
	}
	_ = store.Close()

	// Reopen SQLite store from disk and verify all persisted entities remain intact.
	reopened, err := db.NewStore(dbPath)
	if err != nil {
		t.Fatalf("reopen NewStore failed: %v", err)
	}
	defer reopened.Close()

	gotSettings, found, err := reopened.GetSettings()
	if err != nil || !found {
		t.Fatalf("GetSettings after reopen failed: found=%v err=%v", found, err)
	}
	if gotSettings.SharedFolderBase != settings.SharedFolderBase || gotSettings.DefaultTZ != "America/Los_Angeles" {
		t.Fatalf("unexpected reopened settings: %+v", gotSettings)
	}

	gotTemplates, err := reopened.ListTemplates()
	if err != nil || len(gotTemplates) != 1 {
		t.Fatalf("ListTemplates after reopen failed: len=%d err=%v", len(gotTemplates), err)
	}
	if gotTemplates[0].Title != tpl.Title || gotTemplates[0].Environment[0].Value != "s3cr3t|pipe" {
		t.Fatalf("template corrupted across SQLite reopen: %+v", gotTemplates[0])
	}

	gotInstalled, err := reopened.ListInstalledApps()
	if err != nil || len(gotInstalled) != 1 || gotInstalled[0].ID != "inst-1" {
		t.Fatalf("ListInstalledApps after reopen failed: %+v err=%v", gotInstalled, err)
	}

	gotLogs, err := reopened.ListAuditLogs(10)
	if err != nil || len(gotLogs) != 1 || gotLogs[0].ID != "audit-1" {
		t.Fatalf("ListAuditLogs after reopen failed: %+v err=%v", gotLogs, err)
	}
}

func TestAuthEnforcementAndSecretMasking(t *testing.T) {
	srv := newTestServer(t, t.TempDir(), "auto", "")
	defer srv.Close()
	h := srv.Handler()

	// Viewer must be able to read public catalog/health endpoints.
	res := doRequest(t, h, http.MethodGet, "/api/v1/health", nil, map[string]string{
		"X-UGOS-User": "bob",
		"X-UGOS-Role": "viewer",
	})
	if res.Code != http.StatusOK {
		t.Fatalf("viewer GET /health expected 200, got %d: %s", res.Code, res.Body.String())
	}

	// Viewer must be rejected (403) on all mutating/install endpoints.
	mutating := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPut, "/api/v1/settings", models.StoreSettings{SharedFolderBase: "/tmp/share"}},
		{http.MethodPost, "/api/v1/catalogs", map[string]string{"name": "bad", "url": "https://example.com/apps.json"}},
		{http.MethodPost, "/api/v1/catalogs/refresh", map[string]string{}},
		{http.MethodPost, "/api/v1/templates", models.AppConfig{Name: "test", Image: "nginx"}},
		{http.MethodPost, "/api/v1/installed", map[string]any{"config": models.AppConfig{Name: "test", Image: "nginx"}}},
		{http.MethodPost, "/api/v1/installed/missing/action", map[string]string{"action": "stop"}},
		{http.MethodDelete, "/api/v1/installed/missing?deleteData=false", nil},
		{http.MethodPost, "/api/v1/import/cli", map[string]string{"command": "docker run nginx"}},
	}
	for _, tc := range mutating {
		r := doRequest(t, h, tc.method, tc.path, tc.body, map[string]string{
			"X-UGOS-User": "bob",
			"X-UGOS-Role": "viewer",
		})
		if r.Code != http.StatusForbidden {
			t.Errorf("%s %s with X-UGOS-Role=viewer expected 403, got %d (%s)", tc.method, tc.path, r.Code, r.Body.String())
		}
	}

	// Admin can create a template containing a secret, and viewer reading templates sees it masked.
	adminHeaders := map[string]string{
		"X-UGOS-User": "ugos-admin",
		"X-UGOS-Role": "admin",
	}
	createTpl := doRequest(t, h, http.MethodPost, "/api/v1/templates", models.AppConfig{
		Name:  "pg",
		Title: "PostgreSQL",
		Image: "postgres",
		Tag:   "16",
		Environment: []models.EnvVar{
			{Key: "POSTGRES_PASSWORD", Value: "supersecret123"},
		},
	}, adminHeaders)
	if createTpl.Code != http.StatusCreated {
		t.Fatalf("admin create template failed: %d %s", createTpl.Code, createTpl.Body.String())
	}

	viewerTpls := doRequest(t, h, http.MethodGet, "/api/v1/templates", nil, map[string]string{
		"X-UGOS-User": "bob",
		"X-UGOS-Role": "viewer",
	})
	if viewerTpls.Code != http.StatusOK {
		t.Fatalf("viewer GET /templates failed: %d", viewerTpls.Code)
	}
	if strings.Contains(viewerTpls.Body.String(), "supersecret123") {
		t.Fatalf("viewer GET /templates leaked unmasked secret: %s", viewerTpls.Body.String())
	}

	// Strict auth mode rejects unauthenticated requests with 401 and accepts valid Bearer token.
	strictSrv := newTestServer(t, t.TempDir(), "strict", "top-secret-token")
	defer strictSrv.Close()
	strictH := strictSrv.Handler()

	unauth := doRequest(t, strictH, http.MethodGet, "/api/v1/settings", nil, nil)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("strict mode without credentials expected 401, got %d", unauth.Code)
	}
	badBearer := doRequest(t, strictH, http.MethodGet, "/api/v1/settings", nil, map[string]string{
		"Authorization": "Bearer wrong-token",
	})
	if badBearer.Code != http.StatusUnauthorized {
		t.Fatalf("strict mode invalid bearer expected 401, got %d", badBearer.Code)
	}
	goodBearer := doRequest(t, strictH, http.MethodPost, "/api/v1/templates", models.AppConfig{
		Name:  "redis",
		Image: "redis",
		Tag:   "7",
	}, map[string]string{
		"Authorization": "Bearer top-secret-token",
	})
	if goodBearer.Code != http.StatusCreated {
		t.Fatalf("strict mode valid bearer expected 201, got %d: %s", goodBearer.Code, goodBearer.Body.String())
	}

	// Audit log sanitizer masks inline secrets.
	sanitized := auth.SanitizeAuditDetails("Deployed app with POSTGRES_PASSWORD=hunter2 and API_KEY=abcd1234")
	if strings.Contains(sanitized, "hunter2") || strings.Contains(sanitized, "abcd1234") {
		t.Fatalf("SanitizeAuditDetails did not mask secrets: %s", sanitized)
	}
}

func TestHTTPHandlersAndServerRestartPersistence(t *testing.T) {
	dataDir := t.TempDir()
	srv := newTestServer(t, dataDir, "auto", "")
	h := srv.Handler()

	// 1. Health check returns DockerPermissionStatus.
	healthRes := doRequest(t, h, http.MethodGet, "/api/v1/health", nil, nil)
	if healthRes.Code != http.StatusOK {
		t.Fatalf("GET /health failed: %d %s", healthRes.Code, healthRes.Body.String())
	}
	var healthPayload struct {
		Status string                        `json:"status"`
		Docker models.DockerPermissionStatus `json:"docker"`
	}
	mustUnmarshal(t, healthRes.Body.Bytes(), &healthPayload)
	if healthPayload.Status != "ok" || healthPayload.Docker.Mode == "" {
		t.Fatalf("unexpected health payload: %+v", healthPayload)
	}

	// 2. Settings auto-discovers share paths and never hardcodes /volume1 if absent.
	settingsRes := doRequest(t, h, http.MethodGet, "/api/v1/settings", nil, nil)
	if settingsRes.Code != http.StatusOK {
		t.Fatalf("GET /settings failed: %d", settingsRes.Code)
	}
	var settings models.StoreSettings
	mustUnmarshal(t, settingsRes.Body.Bytes(), &settings)
	if settings.SharedFolderBase == "" || len(settings.AvailableShares) == 0 {
		t.Fatalf("expected non-empty discovered shares, got %+v", settings)
	}

	// 3. Initial catalogs contain 3 sources; broken custom catalog fails independently.
	catRes := doRequest(t, h, http.MethodGet, "/api/v1/catalogs", nil, nil)
	if catRes.Code != http.StatusOK {
		t.Fatalf("GET /catalogs failed: %d", catRes.Code)
	}
	var cats []models.CatalogSource
	mustUnmarshal(t, catRes.Body.Bytes(), &cats)
	if len(cats) < 3 {
		t.Fatalf("expected at least 3 default catalogs, got %d", len(cats))
	}

	// Reject unsafe file:// URL.
	badScheme := doRequest(t, h, http.MethodPost, "/api/v1/catalogs", map[string]string{
		"name": "Local File",
		"url":  "file:///etc/passwd",
	}, nil)
	if badScheme.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for file:// URL, got %d", badScheme.Code)
	}

	// Add broken HTTP custom catalog and confirm independent error status.
	brokenAdd := doRequest(t, h, http.MethodPost, "/api/v1/catalogs", map[string]string{
		"name": "Broken Repo",
		"url":  "http://127.0.0.1:1/nonexistent.json",
	}, nil)
	if brokenAdd.Code != http.StatusCreated {
		t.Fatalf("expected 201 for broken custom repo record, got %d: %s", brokenAdd.Code, brokenAdd.Body.String())
	}
	var brokenSrc models.CatalogSource
	mustUnmarshal(t, brokenAdd.Body.Bytes(), &brokenSrc)
	if brokenSrc.Status != "error" || brokenSrc.LastError == "" {
		t.Fatalf("expected broken custom repo to report status=error, got %+v", brokenSrc)
	}

	// Delete custom repo cleanly; built-in deletion must be rejected.
	delBuiltin := doRequest(t, h, http.MethodDelete, "/api/v1/catalogs/linuxserver", nil, nil)
	if delBuiltin.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting built-in catalog, got %d", delBuiltin.Code)
	}
	delCustom := doRequest(t, h, http.MethodDelete, "/api/v1/catalogs/"+brokenSrc.ID, nil, nil)
	if delCustom.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting custom catalog, got %d", delCustom.Code)
	}

	// 4. Search apps for jellyfin.
	appsRes := doRequest(t, h, http.MethodGet, "/api/v1/apps?q=jellyfin", nil, nil)
	if appsRes.Code != http.StatusOK {
		t.Fatalf("GET /apps?q=jellyfin failed: %d", appsRes.Code)
	}
	var apps []models.CatalogApp
	mustUnmarshal(t, appsRes.Body.Bytes(), &apps)
	if len(apps) == 0 {
		t.Fatalf("expected jellyfin in catalog search results")
	}

	// 5. CLI import flags unsupported --gpus and rejects shell injection.
	cliRes := doRequest(t, h, http.MethodPost, "/api/v1/import/cli", map[string]string{
		"command": "docker run -d --name test-nginx -p 18080:80 -v " + filepath.Join(dataDir, "shares", "nginx") + ":/config -e TZ=UTC --gpus all nginx:latest",
	}, nil)
	if cliRes.Code != http.StatusOK {
		t.Fatalf("POST /import/cli failed: %d %s", cliRes.Code, cliRes.Body.String())
	}
	var cliParsed models.CLIParseResult
	mustUnmarshal(t, cliRes.Body.Bytes(), &cliParsed)
	if len(cliParsed.UnsupportedFlags) == 0 || len(cliParsed.Warnings) == 0 {
		t.Fatalf("expected unsupportedFlags & warnings for --gpus, got %+v", cliParsed)
	}

	injectRes := doRequest(t, h, http.MethodPost, "/api/v1/import/cli", map[string]string{
		"command": "docker run -d nginx; rm -rf /",
	}, nil)
	if injectRes.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for shell chaining injection, got %d", injectRes.Code)
	}

	// 6. Multi-container Compose import.
	composeRes := doRequest(t, h, http.MethodPost, "/api/v1/import/compose", map[string]string{
		"yaml": "services:\n  web:\n    image: nginx:alpine\n    ports:\n      - \"18081:80\"\n  cache:\n    image: redis:7\n",
	}, nil)
	if composeRes.Code != http.StatusOK {
		t.Fatalf("POST /import/compose failed: %d %s", composeRes.Code, composeRes.Body.String())
	}
	var composeParsed models.ComposeParseResult
	mustUnmarshal(t, composeRes.Body.Bytes(), &composeParsed)
	if len(composeParsed.Services) != 2 {
		t.Fatalf("expected 2 parsed compose services, got %d", len(composeParsed.Services))
	}

	// 7. Create template, close & recreate AppServer, verify persistence.
	tplRes := doRequest(t, h, http.MethodPost, "/api/v1/templates", models.AppConfig{
		Name:  "whoami",
		Title: "Whoami",
		Image: "traefik/whoami",
		Tag:   "latest",
		Ports: []models.PortMapping{{HostPort: 18082, ContainerPort: 80, Protocol: "tcp"}},
	}, nil)
	if tplRes.Code != http.StatusCreated {
		t.Fatalf("POST /templates failed: %d %s", tplRes.Code, tplRes.Body.String())
	}
	_ = srv.Close()

	restarted := newTestServer(t, dataDir, "auto", "")
	defer restarted.Close()
	rh := restarted.Handler()

	listTpls := doRequest(t, rh, http.MethodGet, "/api/v1/templates", nil, nil)
	if listTpls.Code != http.StatusOK {
		t.Fatalf("GET /templates after restart failed: %d", listTpls.Code)
	}
	var tpls []models.AppConfig
	mustUnmarshal(t, listTpls.Body.Bytes(), &tpls)
	if len(tpls) != 1 || tpls[0].Name != "whoami" {
		t.Fatalf("expected persisted template after server restart, got %+v", tpls)
	}

	// 8. Deploy app with persistent host directory, run action/logs, uninstall keeping data vs deleting data.
	hostVol := filepath.Join(dataDir, "shares", "app-keep")
	if err := os.MkdirAll(hostVol, 0o755); err != nil {
		t.Fatalf("mkdir hostVol: %v", err)
	}
	markerFile := filepath.Join(hostVol, "important.txt")
	if err := os.WriteFile(markerFile, []byte("nas-data"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	deployRes := doRequest(t, rh, http.MethodPost, "/api/v1/installed", map[string]any{
		"config": models.AppConfig{
			Name:          "keep-test",
			Title:         "Keep Test",
			ContainerName: "keep-test",
			Image:         "nginx",
			Tag:           "alpine",
			NetworkMode:   "bridge",
			Ports:         []models.PortMapping{{HostPort: 18083, ContainerPort: 80, Protocol: "tcp"}},
			Volumes:       []models.VolumeMapping{{HostPath: hostVol, ContainerPath: "/data"}},
			RestartPolicy: "unless-stopped",
		},
		"repository": "Custom",
	}, nil)
	if deployRes.Code != http.StatusCreated {
		t.Fatalf("POST /installed failed: %d %s", deployRes.Code, deployRes.Body.String())
	}
	var deployed models.InstalledApp
	mustUnmarshal(t, deployRes.Body.Bytes(), &deployed)

	for _, action := range []string{"stop", "start", "restart"} {
		actRes := doRequest(t, rh, http.MethodPost, "/api/v1/installed/"+deployed.ID+"/action", map[string]string{
			"action": action,
		}, nil)
		if actRes.Code != http.StatusOK {
			t.Fatalf("action %s failed: %d %s", action, actRes.Code, actRes.Body.String())
		}
	}

	logsRes := doRequest(t, rh, http.MethodGet, "/api/v1/installed/"+deployed.ID+"/logs", nil, nil)
	if logsRes.Code != http.StatusOK {
		t.Fatalf("GET /logs failed: %d %s", logsRes.Code, logsRes.Body.String())
	}

	// Uninstall with deleteData=false must preserve hostVol & markerFile.
	delKeep := doRequest(t, rh, http.MethodDelete, "/api/v1/installed/"+deployed.ID+"?deleteData=false", nil, nil)
	if delKeep.Code != http.StatusOK {
		t.Fatalf("DELETE ?deleteData=false failed: %d %s", delKeep.Code, delKeep.Body.String())
	}
	if _, err := os.Stat(markerFile); err != nil {
		t.Fatalf("persistent data was deleted when deleteData=false: %v", err)
	}

	// Redeploy and uninstall with deleteData=true removes hostVol.
	deploy2 := doRequest(t, rh, http.MethodPost, "/api/v1/installed", map[string]any{
		"config": models.AppConfig{
			Name:          "purge-test",
			Title:         "Purge Test",
			ContainerName: "purge-test",
			Image:         "nginx",
			Tag:           "alpine",
			NetworkMode:   "bridge",
			Ports:         []models.PortMapping{{HostPort: 18084, ContainerPort: 80, Protocol: "tcp"}},
			Volumes:       []models.VolumeMapping{{HostPath: hostVol, ContainerPath: "/data"}},
			RestartPolicy: "unless-stopped",
		},
	}, nil)
	if deploy2.Code != http.StatusCreated {
		t.Fatalf("redeploy failed: %d %s", deploy2.Code, deploy2.Body.String())
	}
	var deployed2 models.InstalledApp
	mustUnmarshal(t, deploy2.Body.Bytes(), &deployed2)

	delPurge := doRequest(t, rh, http.MethodDelete, "/api/v1/installed/"+deployed2.ID+"?deleteData=true", nil, nil)
	if delPurge.Code != http.StatusOK {
		t.Fatalf("DELETE ?deleteData=true failed: %d %s", delPurge.Code, delPurge.Body.String())
	}
	if _, err := os.Stat(hostVol); !os.IsNotExist(err) {
		t.Fatalf("expected hostVol to be deleted when deleteData=true, stat err=%v", err)
	}

	// Verify audit logs recorded all operations.
	auditRes := doRequest(t, rh, http.MethodGet, "/api/v1/audit-logs", nil, nil)
	if auditRes.Code != http.StatusOK {
		t.Fatalf("GET /audit-logs failed: %d", auditRes.Code)
	}
	var auditLogs []models.AuditLog
	mustUnmarshal(t, auditRes.Body.Bytes(), &auditLogs)
	if len(auditLogs) == 0 {
		t.Fatalf("expected non-empty audit logs")
	}
}

func newTestServer(t *testing.T, dataDir, authMode, adminToken string) *AppServer {
	t.Helper()
	t.Setenv("UGOS_ADMIN_TOKEN", adminToken)
	// Point DOCKER_HOST at a non-existent temp socket so tests run deterministically in simulation mode.
	t.Setenv("DOCKER_HOST", "unix://"+filepath.Join(dataDir, "missing-docker.sock"))

	cfg := serverConfig{
		ListenAddr:  "127.0.0.1:0",
		DataDir:     dataDir,
		DBPath:      filepath.Join(dataDir, "database", "appstore.db"),
		StorageBase: filepath.Join(dataDir, "shares"),
		AuthMode:    authMode,
	}
	srv, err := NewAppServer(cfg)
	if err != nil {
		t.Fatalf("NewAppServer failed: %v", err)
	}
	return srv
}

func doRequest(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustUnmarshal(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("unmarshal JSON failed: %v\nbody=%s", err, string(raw))
	}
}
