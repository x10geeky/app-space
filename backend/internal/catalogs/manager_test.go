package catalogs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ugos-appstore/backend/internal/models"
)

func TestDefaultSourcesAndAllCategories(t *testing.T) {
	lsioServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "OK",
			"data": {
				"repositories": {
					"linuxserver": [
						{
							"name": "jellyfin",
							"github_url": "https://github.com/linuxserver/docker-jellyfin",
							"project_logo": "https://example.com/jellyfin.png",
							"description": "Free Software Media System for streaming personal libraries.",
							"version": "10.10.7-ls60",
							"category": "Media Servers,Music",
							"stable": true,
							"deprecated": false,
							"architectures": [
								{"arch": "x86_64", "tag": "amd64-latest"},
								{"arch": "arm64", "tag": "arm64v8-latest"}
							],
							"config": {
								"application_setup": "https://docs.linuxserver.io/images/docker-jellyfin/",
								"env_vars": [
									{"name": "PUID", "value": "1000", "desc": "User ID"},
									{"name": "PGID", "value": "1000", "desc": "Group ID"},
									{"name": "TZ", "value": "UTC", "desc": "Timezone"}
								],
								"volumes": [
									{"path": "/config", "host_path": "/path/to/config"}
								],
								"ports": [
									{"external": "8096", "internal": "8096", "desc": "HTTP WebUI"}
								]
							}
						},
						{
							"name": "bazarr",
							"github_url": "https://github.com/linuxserver/docker-bazarr",
							"description": "Companion application to Sonarr and Radarr for subtitles.",
							"version": "v1.5.1-ls290",
							"category": "Media Management",
							"stable": true,
							"deprecated": false,
							"architectures": [
								{"arch": "x86_64", "tag": "amd64-latest"},
								{"arch": "arm64", "tag": "arm64v8-latest"}
							],
							"config": {
								"ports": [
									{"external": "6767", "internal": "6767", "desc": "WebUI"}
								],
								"volumes": [
									{"path": "/config", "host_path": "/path/to/bazarr"}
								],
								"env_vars": [
									{"name": "PUID", "value": "1000", "desc": "User ID"}
								]
							}
						},
						{
							"name": "old-deprecated",
							"stable": true,
							"deprecated": true
						}
					]
				}
			}
		}`))
	}))
	defer lsioServer.Close()

	cacheDir := t.TempDir()
	mgr := NewManager(cacheDir)

	defaults := mgr.DefaultSources()
	if len(defaults) != 3 {
		t.Fatalf("expected 3 default sources, got %d", len(defaults))
	}
	if defaults[0].ID != "linuxserver" || defaults[0].AdapterType != "linuxserver" || !defaults[0].Enabled {
		t.Fatalf("unexpected first default source: %+v", defaults[0])
	}
	if defaults[1].ID != "bigbear" || defaults[1].AdapterType != "bigbear" || !defaults[1].Enabled {
		t.Fatalf("unexpected second default source: %+v", defaults[1])
	}
	if defaults[2].ID != "official" || defaults[2].AdapterType != "official" || !defaults[2].Enabled {
		t.Fatalf("unexpected third default source: %+v", defaults[2])
	}

	// Point linuxserver to the local mock server for deterministic offline testing.
	defaults[0].URL = lsioServer.URL

	apps, updated := mgr.RefreshAll(context.Background(), defaults)
	if len(updated) != 3 {
		t.Fatalf("expected 3 updated sources, got %d", len(updated))
	}
	for _, s := range updated {
		if s.Status != "ready" {
			t.Fatalf("expected source %s status 'ready', got %q (lastError=%q)", s.ID, s.Status, s.LastError)
		}
		if s.AppCount == 0 {
			t.Fatalf("expected source %s to return apps", s.ID)
		}
	}

	// Verify live LinuxServer feed parsed both jellyfin (with updated live version) and bazarr, excluding deprecated.
	byID := make(map[string]models.CatalogApp, len(apps))
	categories := make(map[string]int)
	for _, app := range apps {
		if _, dup := byID[app.ID]; dup {
			t.Fatalf("duplicate app ID %q", app.ID)
		}
		byID[app.ID] = app
		categories[app.Category]++

		if app.Ports == nil || app.Volumes == nil || app.Environment == nil || app.Architectures == nil {
			t.Fatalf("app %q has nil slice field", app.ID)
		}
		for _, v := range app.Volumes {
			if strings.Contains(v.HostPath, "/volume1") {
				t.Fatalf("app %q volume hostPath %q must not hardcode /volume1", app.ID, v.HostPath)
			}
		}
	}

	if jf, ok := byID["linuxserver-jellyfin"]; !ok || jf.Version != "10.10.7-ls60" {
		t.Fatalf("expected enriched live jellyfin app, got ok=%v app=%+v", ok, jf)
	}
	if _, ok := byID["linuxserver-bazarr"]; !ok {
		t.Fatalf("expected live bazarr app to be parsed")
	}
	if _, ok := byID["linuxserver-old-deprecated"]; ok {
		t.Fatalf("deprecated image should not be included")
	}

	// Verify BigBear + Official fallback coverage across all 9 app categories (plus All Apps in UI = 10).
	// Also test fallback LinuxServer apps directly to verify PUID/PGID/TZ & curated list.
	lsioFallback := linuxserverCuratedApps()
	for _, reqName := range []string{"jellyfin", "qbittorrent", "plex", "syncthing", "paperless-ngx", "sonarr", "radarr", "wireguard"} {
		found := false
		for _, app := range lsioFallback {
			if app.Name == reqName {
				found = true
				hasPUID, hasPGID, hasTZ := false, false, false
				for _, env := range app.Environment {
					switch env.Key {
					case "PUID":
						hasPUID = true
					case "PGID":
						hasPGID = true
					case "TZ":
						hasTZ = true
					}
				}
				if !hasPUID || !hasPGID || !hasTZ {
					t.Fatalf("linuxserver curated app %q missing PUID/PGID/TZ env vars", reqName)
				}
			}
		}
		if !found {
			t.Fatalf("expected linuxserver curated app %q", reqName)
		}
	}

	for _, reqOfficial := range []string{"official-postgres", "official-redis", "official-gitea", "official-ollama", "official-memos", "official-pihole", "official-portainer", "official-traefik", "official-nextcloud"} {
		if _, ok := byID[reqOfficial]; !ok {
			t.Fatalf("expected official curated app %q", reqOfficial)
		}
	}

	for _, reqBigBear := range []string{"bigbear-immich", "bigbear-home-assistant", "bigbear-vaultwarden", "bigbear-adguard-home", "bigbear-nginx-proxy-manager", "bigbear-stirling-pdf", "bigbear-open-webui", "bigbear-uptime-kuma"} {
		if _, ok := byID[reqBigBear]; !ok {
			t.Fatalf("expected bigbear curated app %q", reqBigBear)
		}
	}

	// Ensure every single one of the 9 categories is populated across the initial 3 catalogs (using full fallback + official + bigbear).
	allSourcesOfflineCheck := []models.CatalogSource{
		{ID: "linuxserver", Name: "LinuxServer.io", URL: "builtin://linuxserver", AdapterType: "linuxserver", Enabled: true},
		{ID: "bigbear", Name: "BigBearCasaOS", URL: "builtin://bigbear-casaos", AdapterType: "bigbear", Enabled: true},
		{ID: "official", Name: "Official Docker Images", URL: "builtin://official-docker", AdapterType: "official", Enabled: true},
	}
	fullApps, _ := mgr.RefreshAll(context.Background(), allSourcesOfflineCheck)
	fullCats := make(map[string]int)
	for _, app := range fullApps {
		fullCats[app.Category]++
	}
	for _, cat := range Categories() {
		if fullCats[cat] == 0 {
			t.Fatalf("category %q has 0 apps across the 3 initial catalogs", cat)
		}
	}
}

func TestIndependentRepoFailureDoesNotBreakOtherSources(t *testing.T) {
	goodCustom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"apps": [
				{
					"name": "dozzle",
					"title": "Dozzle",
					"description": "Real-time Docker log viewer",
					"category": "Utilities",
					"image": "amir20/dozzle:v8.11.0",
					"webUiPort": 8080,
					"ports": [{"hostPort": 8888, "containerPort": 8080, "protocol": "tcp"}]
				}
			]
		}`))
	}))
	defer goodCustom.Close()

	badHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream broken", http.StatusInternalServerError)
	}))
	defer badHTTP.Close()

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{not valid json`))
	}))
	defer badJSON.Close()

	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
		}
	}))
	defer slowServer.Close()

	mgr := NewManager(t.TempDir())
	mgr.httpClient.Timeout = 100 * time.Millisecond

	sources := []models.CatalogSource{
		{ID: "official", Name: "Official Docker Images", URL: DefaultOfficialURL, AdapterType: "official", Enabled: true},
		{ID: "custom-good", Name: "Good Custom", URL: goodCustom.URL, AdapterType: "custom", Enabled: true},
		{ID: "custom-500", Name: "Failing 500", URL: badHTTP.URL, AdapterType: "custom", Enabled: true},
		{ID: "custom-json", Name: "Broken JSON", URL: badJSON.URL, AdapterType: "custom", Enabled: true},
		{ID: "custom-timeout", Name: "Timeout Repo", URL: slowServer.URL, AdapterType: "custom", Enabled: true},
		{ID: "custom-unsafe", Name: "Unsafe Scheme", URL: "file:///etc/passwd", AdapterType: "custom", Enabled: true},
		{ID: "linuxserver", Name: "LinuxServer.io", URL: badHTTP.URL, AdapterType: "linuxserver", Enabled: true},
		{ID: "custom-disabled", Name: "Disabled Repo", URL: goodCustom.URL, AdapterType: "custom", Enabled: false},
	}

	apps, updated := mgr.RefreshAll(context.Background(), sources)
	if len(updated) != len(sources) {
		t.Fatalf("expected %d sources back, got %d", len(sources), len(updated))
	}

	byID := make(map[string]models.CatalogSource, len(updated))
	for _, s := range updated {
		byID[s.ID] = s
	}

	if byID["official"].Status != "ready" || byID["official"].AppCount == 0 {
		t.Fatalf("expected official source ready, got %+v", byID["official"])
	}
	if byID["custom-good"].Status != "ready" || byID["custom-good"].AppCount != 1 {
		t.Fatalf("expected custom-good ready with 1 app, got %+v", byID["custom-good"])
	}
	for _, failID := range []string{"custom-500", "custom-json", "custom-timeout", "custom-unsafe"} {
		s := byID[failID]
		if s.Status != "error" || s.LastError == "" {
			t.Fatalf("expected %s to have status 'error' and non-empty lastError, got %+v", failID, s)
		}
		if s.AppCount != 0 {
			t.Fatalf("expected uncached failing custom repo %s to have 0 apps, got %d", failID, s.AppCount)
		}
	}

	// Failing linuxserver records error on linuxserver while returning curated fallback apps.
	ls := byID["linuxserver"]
	if ls.Status != "error" || ls.LastError == "" || ls.AppCount == 0 {
		t.Fatalf("expected failing linuxserver to record error AND return fallback apps, got %+v", ls)
	}

	if byID["custom-disabled"].Status != "disabled" || byID["custom-disabled"].AppCount != 0 {
		t.Fatalf("expected disabled repo status 'disabled' with 0 apps, got %+v", byID["custom-disabled"])
	}

	// Verify image:tag splitting on custom-good app.
	foundDozzle := false
	for _, app := range apps {
		if app.ID == "custom-good-dozzle" {
			foundDozzle = true
			if app.Image != "amir20/dozzle" || app.Tag != "v8.11.0" {
				t.Fatalf("expected image 'amir20/dozzle' tag 'v8.11.0', got %q:%q", app.Image, app.Tag)
			}
		}
	}
	if !foundDozzle {
		t.Fatalf("expected custom-good-dozzle in combined apps list")
	}
}

func TestDiskCacheWriteAndFallbackRead(t *testing.T) {
	shouldFail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldFail {
			http.Error(w, "down for maintenance", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`[
			{
				"name": "homepage",
				"title": "Homepage",
				"description": "Application dashboard",
				"category": "Utilities",
				"image": "ghcr.io/gethomepage/homepage:latest",
				"webUiPort": 3000
			}
		]`))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	mgr := NewManager(cacheDir)
	src := models.CatalogSource{
		ID:          "my-repo",
		Name:        "My Repo",
		URL:         srv.URL,
		AdapterType: "custom",
		Enabled:     true,
	}

	apps, updated := mgr.RefreshSource(context.Background(), src)
	if updated.Status != "ready" || len(apps) != 1 {
		t.Fatalf("initial refresh failed: status=%s err=%s len=%d", updated.Status, updated.LastError, len(apps))
	}

	cacheFile := filepath.Join(cacheDir, "my-repo.json")
	raw, err := os.ReadFile(cacheFile)
	if err != nil {
		t.Fatalf("expected cache file %s: %v", cacheFile, err)
	}
	var cached cachedCatalogFile
	if err := json.Unmarshal(raw, &cached); err != nil {
		t.Fatalf("invalid cache JSON: %v", err)
	}
	if len(cached.Apps) != 1 || cached.Apps[0].Name != "homepage" {
		t.Fatalf("unexpected cached apps: %+v", cached.Apps)
	}

	// Simulate outage on subsequent refresh: must set Status="error" and return cached apps.
	shouldFail = true
	appsAfterErr, updatedAfterErr := mgr.RefreshSource(context.Background(), src)
	if updatedAfterErr.Status != "error" || updatedAfterErr.LastError == "" {
		t.Fatalf("expected error status after outage, got %+v", updatedAfterErr)
	}
	if len(appsAfterErr) != 1 || appsAfterErr[0].ID != "my-repo-homepage" || updatedAfterErr.AppCount != 1 {
		t.Fatalf("expected cached fallback app after outage, got %+v (appCount=%d)", appsAfterErr, updatedAfterErr.AppCount)
	}
}

func TestBigBearLiveCasaOSFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"list": [
				{
					"name": "vaultwarden",
					"title": {"en_us": "Vaultwarden"},
					"tagline": {"en_us": "Self-hosted password manager"},
					"category": "Utilities",
					"developer": "BigBearTechWorld",
					"image": "vaultwarden/server",
					"tag": "1.33.0",
					"port_map": "8222",
					"index": "/",
					"architectures": ["amd64", "arm64"],
					"ports": [{"host": "8222", "container": "80/tcp", "desc": "Web Vault"}],
					"volumes": [{"host": "/DATA/AppData/vaultwarden/data", "container": "/data"}],
					"envs": [{"name": "ADMIN_TOKEN", "value": "", "desc": "Admin Secret"}]
				}
			]
		}`))
	}))
	defer srv.Close()

	mgr := NewManager(t.TempDir())
	apps, src := mgr.RefreshSource(context.Background(), models.CatalogSource{
		ID:          "bigbear",
		Name:        "BigBearCasaOS",
		URL:         srv.URL,
		AdapterType: "bigbear",
		Enabled:     true,
	})
	if src.Status != "ready" || len(apps) != 1 {
		t.Fatalf("expected ready bigbear with 1 app, got status=%s err=%s len=%d", src.Status, src.LastError, len(apps))
	}
	app := apps[0]
	if app.Title != "Vaultwarden" || app.WebUIPort != 8222 || app.Tag != "1.33.0" {
		t.Fatalf("unexpected parsed bigbear app: %+v", app)
	}
	if len(app.Environment) != 1 || !app.Environment[0].IsSecret {
		t.Fatalf("expected ADMIN_TOKEN env var marked IsSecret=true, got %+v", app.Environment)
	}
}

func TestValidateRepoURL(t *testing.T) {
	cases := []struct {
		url     string
		wantErr bool
	}{
		{"https://example.com/catalog.json", false},
		{"http://127.0.0.1:8080/apps.json", false},
		{"", true},
		{"file:///etc/passwd", true},
		{"ftp://example.com/catalog.json", true},
		{"javascript:alert(1)", true},
		{"data:application/json,{}", true},
		{"https://user:pass@example.com/catalog.json", true},
		{"https:///no-host", true},
		{"http://example.com/\ncatalog.json", true},
	}
	for _, tc := range cases {
		err := ValidateRepoURL(tc.url)
		if (err != nil) != tc.wantErr {
			t.Errorf("ValidateRepoURL(%q) err=%v, wantErr=%v", tc.url, err, tc.wantErr)
		}
	}
}
