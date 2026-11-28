package catalogs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"ugos-appstore/backend/internal/models"
)

const (
	// DefaultLinuxServerURL is the official LinuxServer.io images API endpoint.
	DefaultLinuxServerURL = "https://api.linuxserver.io/api/v1/images?include_config=true&include_deprecated=false"
	// DefaultBigBearURL identifies the built-in curated BigBear / CasaOS catalog adapter.
	DefaultBigBearURL = "builtin://bigbear-casaos"
	// DefaultOfficialURL identifies the curated Official Docker Images adapter.
	DefaultOfficialURL = "builtin://official-docker"

	maxCatalogPayloadBytes = 16 << 20 // 16 MiB safety cap for remote catalog payloads.
	defaultHTTPTimeout     = 8 * time.Second
)

// Canonical application categories supported by the store UI and filters.
const (
	CategoryMedia        = "Media"
	CategoryDownload     = "Download"
	CategoryAIML         = "AI & Machine Learning"
	CategorySmartHome    = "Smart Home"
	CategoryNetwork      = "Network"
	CategoryProductivity = "Productivity"
	CategoryDevelopment  = "Development"
	CategoryDatabase     = "Database"
	CategoryUtilities    = "Utilities"
)

// Categories returns the 9 canonical app categories in display order.
func Categories() []string {
	return []string{
		CategoryMedia,
		CategoryDownload,
		CategoryAIML,
		CategorySmartHome,
		CategoryNetwork,
		CategoryProductivity,
		CategoryDevelopment,
		CategoryDatabase,
		CategoryUtilities,
	}
}

type cachedCatalogFile struct {
	Source models.CatalogSource `json:"source"`
	Apps   []models.CatalogApp  `json:"apps"`
}

// Manager coordinates catalog repository adapters, independent error handling, and disk caching.
type Manager struct {
	cacheDir   string
	httpClient *http.Client
	mu         sync.RWMutex
}

// NewManager creates a catalog Manager storing normalized JSON caches under cacheDir.
func NewManager(cacheDir string) *Manager {
	client := &http.Client{
		Timeout: defaultHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return fmt.Errorf("redirect to unsupported URL scheme %q blocked", req.URL.Scheme)
			}
			return nil
		},
	}
	return &Manager{
		cacheDir:   strings.TrimSpace(cacheDir),
		httpClient: client,
	}
}

// DefaultSources returns the 3 pre-configured community and official catalog sources.
func (m *Manager) DefaultSources() []models.CatalogSource {
	return []models.CatalogSource{
		{
			ID:          "linuxserver",
			Name:        "LinuxServer.io",
			URL:         DefaultLinuxServerURL,
			AdapterType: "linuxserver",
			Enabled:     true,
			Status:      "ready",
		},
		{
			ID:          "bigbear",
			Name:        "BigBearCasaOS",
			URL:         DefaultBigBearURL,
			AdapterType: "bigbear",
			Enabled:     true,
			Status:      "ready",
		},
		{
			ID:          "official",
			Name:        "Official Docker Images",
			URL:         DefaultOfficialURL,
			AdapterType: "official",
			Enabled:     true,
			Status:      "ready",
		},
	}
}

// RefreshSource refreshes a single catalog source independently, falling back to cached or
// curated metadata if a remote fetch or parse fails while recording Status="error" and LastError.
func (m *Manager) RefreshSource(ctx context.Context, src models.CatalogSource) ([]models.CatalogApp, models.CatalogSource) {
	if ctx == nil {
		ctx = context.Background()
	}

	now := time.Now().UTC().Format(time.RFC3339)
	src.AdapterType = strings.ToLower(strings.TrimSpace(src.AdapterType))
	if src.AdapterType == "" {
		src.AdapterType = "custom"
	}

	if !src.Enabled {
		src.Status = "disabled"
		src.LastError = ""
		src.AppCount = 0
		src.UpdatedAt = now
		return []models.CatalogApp{}, src
	}

	apps, fallbackApps, err := m.loadAdapter(ctx, src)
	if err != nil {
		src.Status = "error"
		src.LastError = err.Error()
		src.UpdatedAt = now

		if cachedApps, _, ok := m.LoadCachedSource(src.ID); ok && len(cachedApps) > 0 {
			normalized := normalizeApps(cachedApps, src)
			src.AppCount = len(normalized)
			return normalized, src
		}
		if len(fallbackApps) > 0 {
			normalized := normalizeApps(fallbackApps, src)
			src.AppCount = len(normalized)
			return normalized, src
		}
		src.AppCount = 0
		return []models.CatalogApp{}, src
	}

	normalized := normalizeApps(apps, src)
	src.Status = "ready"
	src.LastError = ""
	src.AppCount = len(normalized)
	src.UpdatedAt = now

	// Persist normalized catalog metadata on successful refresh.
	_ = m.saveCache(src, normalized)
	return normalized, src
}

// RefreshAll refreshes all provided catalog sources concurrently and independently.
// A failing repository records Status="error" on that source without failing other sources.
func (m *Manager) RefreshAll(ctx context.Context, sources []models.CatalogSource) ([]models.CatalogApp, []models.CatalogSource) {
	if ctx == nil {
		ctx = context.Background()
	}

	updatedSources := make([]models.CatalogSource, len(sources))
	perSourceApps := make([][]models.CatalogApp, len(sources))

	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func(idx int, s models.CatalogSource) {
			defer wg.Done()
			apps, updated := m.RefreshSource(ctx, s)
			perSourceApps[idx] = apps
			updatedSources[idx] = updated
		}(i, src)
	}
	wg.Wait()

	allApps := make([]models.CatalogApp, 0)
	seenIDs := make(map[string]bool)
	for _, apps := range perSourceApps {
		for _, app := range apps {
			if seenIDs[app.ID] {
				continue
			}
			seenIDs[app.ID] = true
			allApps = append(allApps, app)
		}
	}

	return allApps, updatedSources
}

func (m *Manager) loadAdapter(ctx context.Context, src models.CatalogSource) ([]models.CatalogApp, []models.CatalogApp, error) {
	switch src.AdapterType {
	case "linuxserver":
		return m.fetchLinuxServer(ctx, src)
	case "bigbear":
		return m.fetchBigBear(ctx, src)
	case "official":
		return m.fetchOfficial(ctx, src)
	case "custom":
		apps, err := m.fetchCustom(ctx, src)
		return apps, nil, err
	default:
		return nil, nil, fmt.Errorf("unsupported catalog adapter type %q", src.AdapterType)
	}
}

func (m *Manager) fetchURL(ctx context.Context, rawURL string) ([]byte, error) {
	if err := ValidateRepoURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request for %s: %w", rawURL, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "UGOS-Community-App-Store/0.1.0")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch repository %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("repository %s returned HTTP %d", rawURL, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogPayloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", rawURL, err)
	}
	if len(body) > maxCatalogPayloadBytes {
		return nil, fmt.Errorf("repository %s payload exceeds %d MiB limit", rawURL, maxCatalogPayloadBytes/(1<<20))
	}
	return body, nil
}

// LoadCachedSource reads cached normalized catalog metadata for sourceID from cacheDir.
func (m *Manager) LoadCachedSource(sourceID string) ([]models.CatalogApp, models.CatalogSource, bool) {
	if m.cacheDir == "" {
		return nil, models.CatalogSource{}, false
	}
	cachePath := m.cachePath(sourceID)
	if cachePath == "" {
		return nil, models.CatalogSource{}, false
	}

	m.mu.RLock()
	raw, err := os.ReadFile(cachePath)
	m.mu.RUnlock()
	if err != nil {
		return nil, models.CatalogSource{}, false
	}

	var wrapped cachedCatalogFile
	if err := json.Unmarshal(raw, &wrapped); err == nil && (len(wrapped.Apps) > 0 || wrapped.Source.ID != "") {
		if wrapped.Apps == nil {
			wrapped.Apps = []models.CatalogApp{}
		}
		return wrapped.Apps, wrapped.Source, true
	}

	// Also tolerate a bare JSON array if written externally.
	var bare []models.CatalogApp
	if err := json.Unmarshal(raw, &bare); err == nil {
		return bare, models.CatalogSource{ID: sourceID}, true
	}
	return nil, models.CatalogSource{}, false
}

func (m *Manager) saveCache(src models.CatalogSource, apps []models.CatalogApp) error {
	if m.cacheDir == "" {
		return nil
	}
	cachePath := m.cachePath(src.ID)
	if cachePath == "" {
		return fmt.Errorf("invalid source id %q for cache file", src.ID)
	}

	payload, err := json.MarshalIndent(cachedCatalogFile{
		Source: src,
		Apps:   apps,
	}, "", "  ")
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := os.MkdirAll(m.cacheDir, 0o755); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(m.cacheDir, ".cache-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(payload); err != nil {
		tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, cachePath)
}

func (m *Manager) cachePath(sourceID string) string {
	safe := sanitizeSlug(sourceID)
	if safe == "" {
		return ""
	}
	return filepath.Join(m.cacheDir, safe+".json")
}

func isBuiltinURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return true
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "builtin://") || strings.HasPrefix(lower, "curated://")
}

// NormalizeCategory maps upstream repository category names onto the 9 canonical store categories.
func NormalizeCategory(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return CategoryUtilities
	}

	// Exact match fast-path.
	for _, c := range Categories() {
		if strings.ToLower(c) == lower {
			return c
		}
	}

	switch {
	case strings.Contains(lower, "ai") || strings.Contains(lower, "machine learning") || strings.Contains(lower, "llm"):
		return CategoryAIML
	case strings.Contains(lower, "smart home") || strings.Contains(lower, "home automation") || strings.Contains(lower, "iot") || strings.Contains(lower, "mqtt"):
		return CategorySmartHome
	case strings.Contains(lower, "database") || strings.Contains(lower, "sql") || strings.Contains(lower, "redis") || strings.Contains(lower, "mongo"):
		return CategoryDatabase
	case strings.Contains(lower, "download") || strings.Contains(lower, "torrent") || strings.Contains(lower, "usenet") || strings.Contains(lower, "pvr") || strings.Contains(lower, "nzb"):
		return CategoryDownload
	case strings.Contains(lower, "media") || strings.Contains(lower, "video") || strings.Contains(lower, "music") || strings.Contains(lower, "photo") || strings.Contains(lower, "streaming") || strings.Contains(lower, "audiobook") || strings.Contains(lower, "ebook"):
		return CategoryMedia
	case strings.Contains(lower, "network") || strings.Contains(lower, "dns") || strings.Contains(lower, "vpn") || strings.Contains(lower, "proxy") || strings.Contains(lower, "firewall") || strings.Contains(lower, "wireguard"):
		return CategoryNetwork
	case strings.Contains(lower, "develop") || strings.Contains(lower, "git") || strings.Contains(lower, "code") || strings.Contains(lower, "ci/cd") || strings.Contains(lower, "programming"):
		return CategoryDevelopment
	case strings.Contains(lower, "productiv") || strings.Contains(lower, "document") || strings.Contains(lower, "office") || strings.Contains(lower, "note") || strings.Contains(lower, "sync") || strings.Contains(lower, "cloud") || strings.Contains(lower, "collaboration"):
		return CategoryProductivity
	default:
		return CategoryUtilities
	}
}

func normalizeApps(apps []models.CatalogApp, src models.CatalogSource) []models.CatalogApp {
	out := make([]models.CatalogApp, 0, len(apps))
	seen := make(map[string]bool, len(apps))
	for _, app := range apps {
		n := normalizeApp(app, src)
		if n.ID == "" || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		out = append(out, n)
	}
	return out
}

func normalizeApp(app models.CatalogApp, src models.CatalogSource) models.CatalogApp {
	app.Name = strings.TrimSpace(app.Name)
	app.Title = strings.TrimSpace(app.Title)
	if app.Name == "" {
		app.Name = sanitizeSlug(app.Title)
	}
	if app.Name == "" {
		app.Name = sanitizeSlug(app.ID)
	}
	if app.Title == "" {
		app.Title = humanizeName(app.Name)
	}

	repoSlug := sanitizeSlug(src.ID)
	appSlug := sanitizeSlug(app.Name)
	if repoSlug == "" {
		repoSlug = "repo"
	}
	if appSlug == "" {
		appSlug = sanitizeSlug(app.ID)
	}
	if appSlug != "" {
		prefix := repoSlug + "-"
		if strings.HasPrefix(app.ID, prefix) {
			// Keep existing repository-prefixed ID.
		} else {
			app.ID = prefix + appSlug
		}
	}

	app.RepositoryID = src.ID
	app.RepositoryName = src.Name
	if strings.TrimSpace(app.Publisher) == "" {
		app.Publisher = src.Name
	}
	app.Category = NormalizeCategory(app.Category)

	img, tag := splitImageTag(app.Image, app.Tag)
	app.Image = img
	app.Tag = tag
	if strings.TrimSpace(app.Version) == "" {
		app.Version = app.Tag
	}

	if strings.TrimSpace(app.NetworkMode) == "" {
		app.NetworkMode = "bridge"
	}
	if strings.TrimSpace(app.RestartPolicy) == "" {
		app.RestartPolicy = "unless-stopped"
	}
	if app.WebUIPort > 0 && strings.TrimSpace(app.WebUIPath) == "" {
		app.WebUIPath = "/"
	}

	app.Architectures = normalizeArchitectures(app.Architectures)
	if app.Ports == nil {
		app.Ports = []models.PortMapping{}
	}
	for i := range app.Ports {
		if strings.TrimSpace(app.Ports[i].Protocol) == "" {
			app.Ports[i].Protocol = "tcp"
		} else {
			app.Ports[i].Protocol = strings.ToLower(strings.TrimSpace(app.Ports[i].Protocol))
		}
	}
	if app.Volumes == nil {
		app.Volumes = []models.VolumeMapping{}
	}
	if app.Environment == nil {
		app.Environment = []models.EnvVar{}
	}
	if strings.TrimSpace(app.IconURL) == "" && appSlug != "" {
		app.IconURL = fmt.Sprintf("https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/%s.png", appSlug)
	}
	return app
}

func normalizeArchitectures(archs []string) []string {
	if len(archs) == 0 {
		return []string{"amd64", "arm64"}
	}
	seen := make(map[string]bool, len(archs))
	out := make([]string, 0, len(archs))
	for _, a := range archs {
		norm := strings.ToLower(strings.TrimSpace(a))
		switch norm {
		case "x86_64", "amd64", "x64":
			norm = "amd64"
		case "aarch64", "arm64", "arm64v8":
			norm = "arm64"
		case "armv7", "armhf", "arm/v7":
			norm = "armhf"
		case "":
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	if len(out) == 0 {
		return []string{"amd64", "arm64"}
	}
	return out
}

func splitImageTag(image, tag string) (string, string) {
	image = strings.TrimSpace(image)
	tag = strings.TrimSpace(tag)
	if image == "" {
		if tag == "" {
			tag = "latest"
		}
		return "", tag
	}

	// Preserve registry port (e.g. ghcr.io:5000/org/app) by inspecting only after the last '/'.
	lastSlash := strings.LastIndex(image, "/")
	lastColon := strings.LastIndex(image, ":")
	if lastColon > lastSlash {
		parsedTag := strings.TrimSpace(image[lastColon+1:])
		base := strings.TrimSpace(image[:lastColon])
		if tag == "" && parsedTag != "" {
			tag = parsedTag
		}
		image = base
	}
	if tag == "" {
		tag = "latest"
	}
	return image, tag
}

func sanitizeSlug(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func humanizeName(slug string) string {
	parts := strings.Split(strings.ReplaceAll(slug, "_", "-"), "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

func parsePortNumber(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.Index(trimmed, "/"); idx != -1 {
		trimmed = trimmed[:idx]
	}
	n, err := strconv.Atoi(strings.TrimSpace(trimmed))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func parsePortAndProto(raw string) (int, string) {
	trimmed := strings.TrimSpace(raw)
	proto := "tcp"
	if idx := strings.Index(trimmed, "/"); idx != -1 {
		p := strings.ToLower(strings.TrimSpace(trimmed[idx+1:]))
		if p == "tcp" || p == "udp" {
			proto = p
		}
		trimmed = trimmed[:idx]
	}
	n, err := strconv.Atoi(strings.TrimSpace(trimmed))
	if err != nil || n <= 0 {
		return 0, proto
	}
	return n, proto
}
