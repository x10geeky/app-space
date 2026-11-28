package db

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ugos-appstore/backend/internal/models"
)

// Store provides persistent SQLite storage backed by the system sqlite3 CLI.
type Store struct {
	mu        sync.Mutex
	dbPath    string
	sqliteBin string
}

// NewStore opens or creates a SQLite database at dbPath and initializes all tables.
func NewStore(dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, fmt.Errorf("database path must not be empty")
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}
	sqliteBin, err := findSQLiteBinary()
	if err != nil {
		return nil, err
	}

	s := &Store{
		dbPath:    dbPath,
		sqliteBin: sqliteBin,
	}
	if err := s.initSchema(); err != nil {
		return nil, err
	}
	return s, nil
}

// Close releases resources associated with Store.
func (s *Store) Close() error {
	return nil
}

// DBPath returns the path to the SQLite database file.
func (s *Store) DBPath() string {
	return s.dbPath
}

func findSQLiteBinary() (string, error) {
	if env := strings.TrimSpace(os.Getenv("UGOS_SQLITE_BIN")); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env, nil
		}
	}
	if p, err := exec.LookPath("sqlite3"); err == nil {
		return p, nil
	}
	for _, candidate := range []string{"/usr/bin/sqlite3", "/usr/local/bin/sqlite3", "/opt/homebrew/bin/sqlite3"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("sqlite3 binary not found in PATH or standard system paths")
}

func (s *Store) initSchema() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Best-effort WAL mode; tolerate filesystems that prefer DELETE journal mode.
	_, _ = s.execSQLUnsafe("PRAGMA journal_mode = WAL;\n")

	schema := `
CREATE TABLE IF NOT EXISTS catalog_sources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	url TEXT NOT NULL,
	adapter_type TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT '',
	app_count INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	payload_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS catalog_apps (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	title TEXT NOT NULL,
	category TEXT NOT NULL,
	repository_id TEXT NOT NULL,
	sort_order INTEGER NOT NULL DEFAULT 0,
	payload_json TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_catalog_apps_repo ON catalog_apps(repository_id);

CREATE TABLE IF NOT EXISTS templates (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	title TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	payload_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS installed_apps (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	status TEXT NOT NULL,
	installed_at TEXT NOT NULL,
	payload_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id TEXT PRIMARY KEY,
	timestamp TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	user TEXT NOT NULL,
	status TEXT NOT NULL,
	details TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_ts ON audit_logs(timestamp DESC);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	_, err := s.execSQLUnsafe(schema)
	return err
}

func (s *Store) execSQLUnsafe(sql string) (string, error) {
	if strings.TrimSpace(sql) == "" {
		return "", nil
	}
	cmd := exec.Command(
		s.sqliteBin,
		"-batch",
		"-noheader",
		"-list",
		"-init", "/dev/null",
		"-cmd", ".timeout 5000",
		s.dbPath,
	)
	cmd.Stdin = strings.NewReader(sql)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return "", fmt.Errorf("sqlite3 error: %s", errMsg)
	}
	return stdout.String(), nil
}

func (s *Store) execSQL(sql string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.execSQLUnsafe(sql)
}

func sqlText(v string) string {
	clean := strings.ReplaceAll(v, "\x00", "")
	if clean == "" {
		return "CAST(X'' AS TEXT)"
	}
	return fmt.Sprintf("CAST(X'%s' AS TEXT)", hex.EncodeToString([]byte(clean)))
}

func sqlBool(b bool) int {
	if b {
		return 1
	}
	return 0
}

func decodeHex(h string) (string, error) {
	trimmed := strings.TrimSpace(h)
	if trimmed == "" {
		return "", nil
	}
	raw, err := hex.DecodeString(trimmed)
	if err != nil {
		return "", fmt.Errorf("decode sqlite hex column: %w", err)
	}
	return string(raw), nil
}

func parseHexLines(out string, cols int) ([][]string, error) {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return nil, nil
	}
	lines := strings.Split(trimmed, "\n")
	rows := make([][]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", cols)
		if len(parts) != cols {
			return nil, fmt.Errorf("unexpected sqlite column count: got %d want %d", len(parts), cols)
		}
		decoded := make([]string, cols)
		for i, p := range parts {
			val, err := decodeHex(p)
			if err != nil {
				return nil, err
			}
			decoded[i] = val
		}
		rows = append(rows, decoded)
	}
	return rows, nil
}

// ListCatalogSources returns all persisted catalog sources in display order.
func (s *Store) ListCatalogSources() ([]models.CatalogSource, error) {
	out, err := s.execSQL("SELECT COALESCE(hex(payload_json), '') FROM catalog_sources ORDER BY sort_order ASC, rowid ASC;\n")
	if err != nil {
		return nil, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return nil, err
	}
	sources := make([]models.CatalogSource, 0, len(rows))
	for _, row := range rows {
		var src models.CatalogSource
		if err := json.Unmarshal([]byte(row[0]), &src); err != nil {
			return nil, fmt.Errorf("unmarshal catalog source: %w", err)
		}
		sources = append(sources, src)
	}
	return sources, nil
}

// SaveCatalogSources replaces the persisted set of catalog sources atomically.
func (s *Store) SaveCatalogSources(sources []models.CatalogSource) error {
	var b strings.Builder
	b.WriteString("BEGIN IMMEDIATE;\n")
	b.WriteString("DELETE FROM catalog_sources;\n")
	for i, src := range sources {
		payload, err := json.Marshal(src)
		if err != nil {
			return err
		}
		fmt.Fprintf(
			&b,
			"INSERT INTO catalog_sources(id, name, url, adapter_type, enabled, status, last_error, app_count, updated_at, sort_order, payload_json) VALUES(%s, %s, %s, %s, %d, %s, %s, %d, %s, %d, %s);\n",
			sqlText(src.ID),
			sqlText(src.Name),
			sqlText(src.URL),
			sqlText(src.AdapterType),
			sqlBool(src.Enabled),
			sqlText(src.Status),
			sqlText(src.LastError),
			src.AppCount,
			sqlText(src.UpdatedAt),
			i,
			sqlText(string(payload)),
		)
	}
	b.WriteString("COMMIT;\n")
	_, err := s.execSQL(b.String())
	return err
}

// UpsertCatalogSource inserts or updates a single catalog source while preserving existing sort_order.
func (s *Store) UpsertCatalogSource(src models.CatalogSource) error {
	payload, err := json.Marshal(src)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf(`
INSERT INTO catalog_sources(id, name, url, adapter_type, enabled, status, last_error, app_count, updated_at, sort_order, payload_json)
VALUES(
	%s, %s, %s, %s, %d, %s, %s, %d, %s,
	COALESCE((SELECT sort_order FROM catalog_sources WHERE id = %s), (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM catalog_sources)),
	%s
)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name,
	url = excluded.url,
	adapter_type = excluded.adapter_type,
	enabled = excluded.enabled,
	status = excluded.status,
	last_error = excluded.last_error,
	app_count = excluded.app_count,
	updated_at = excluded.updated_at,
	payload_json = excluded.payload_json;
`,
		sqlText(src.ID),
		sqlText(src.Name),
		sqlText(src.URL),
		sqlText(src.AdapterType),
		sqlBool(src.Enabled),
		sqlText(src.Status),
		sqlText(src.LastError),
		src.AppCount,
		sqlText(src.UpdatedAt),
		sqlText(src.ID),
		sqlText(string(payload)),
	)
	_, err = s.execSQL(sql)
	return err
}

// DeleteCatalogSource removes a catalog source and all cached catalog apps belonging to it.
func (s *Store) DeleteCatalogSource(id string) error {
	sql := fmt.Sprintf(
		"BEGIN IMMEDIATE;\nDELETE FROM catalog_apps WHERE repository_id = %s;\nDELETE FROM catalog_sources WHERE id = %s;\nCOMMIT;\n",
		sqlText(id),
		sqlText(id),
	)
	_, err := s.execSQL(sql)
	return err
}

// ReplaceCatalogAppsForSource replaces cached catalog apps for a single repository.
func (s *Store) ReplaceCatalogAppsForSource(repoID string, apps []models.CatalogApp) error {
	var b strings.Builder
	b.WriteString("BEGIN IMMEDIATE;\n")
	fmt.Fprintf(&b, "DELETE FROM catalog_apps WHERE repository_id = %s;\n", sqlText(repoID))
	if err := appendInsertCatalogApps(&b, apps); err != nil {
		return err
	}
	b.WriteString("COMMIT;\n")
	_, err := s.execSQL(b.String())
	return err
}

// ReplaceAllCatalogApps replaces all cached catalog apps in SQLite atomically.
func (s *Store) ReplaceAllCatalogApps(apps []models.CatalogApp) error {
	var b strings.Builder
	b.WriteString("BEGIN IMMEDIATE;\n")
	b.WriteString("DELETE FROM catalog_apps;\n")
	if err := appendInsertCatalogApps(&b, apps); err != nil {
		return err
	}
	b.WriteString("COMMIT;\n")
	_, err := s.execSQL(b.String())
	return err
}

func appendInsertCatalogApps(b *strings.Builder, apps []models.CatalogApp) error {
	for i, app := range apps {
		payload, err := json.Marshal(app)
		if err != nil {
			return err
		}
		fmt.Fprintf(
			b,
			`INSERT INTO catalog_apps(id, name, title, category, repository_id, sort_order, payload_json)
VALUES(%s, %s, %s, %s, %s, %d, %s)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name,
	title = excluded.title,
	category = excluded.category,
	repository_id = excluded.repository_id,
	sort_order = excluded.sort_order,
	payload_json = excluded.payload_json;
`,
			sqlText(app.ID),
			sqlText(app.Name),
			sqlText(app.Title),
			sqlText(app.Category),
			sqlText(app.RepositoryID),
			i,
			sqlText(string(payload)),
		)
	}
	return nil
}

// ListCatalogApps returns all cached catalog apps from SQLite.
func (s *Store) ListCatalogApps() ([]models.CatalogApp, error) {
	out, err := s.execSQL("SELECT COALESCE(hex(payload_json), '') FROM catalog_apps ORDER BY sort_order ASC, rowid ASC;\n")
	if err != nil {
		return nil, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return nil, err
	}
	apps := make([]models.CatalogApp, 0, len(rows))
	for _, row := range rows {
		var app models.CatalogApp
		if err := json.Unmarshal([]byte(row[0]), &app); err != nil {
			return nil, fmt.Errorf("unmarshal catalog app: %w", err)
		}
		apps = append(apps, app)
	}
	return apps, nil
}

// GetCatalogApp returns a single catalog app by ID.
func (s *Store) GetCatalogApp(id string) (models.CatalogApp, bool, error) {
	sql := fmt.Sprintf("SELECT COALESCE(hex(payload_json), '') FROM catalog_apps WHERE id = %s LIMIT 1;\n", sqlText(id))
	out, err := s.execSQL(sql)
	if err != nil {
		return models.CatalogApp{}, false, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return models.CatalogApp{}, false, err
	}
	if len(rows) == 0 {
		return models.CatalogApp{}, false, nil
	}
	var app models.CatalogApp
	if err := json.Unmarshal([]byte(rows[0][0]), &app); err != nil {
		return models.CatalogApp{}, false, err
	}
	return app, true, nil
}

// ListTemplates returns all saved custom app templates ordered most recently updated first.
func (s *Store) ListTemplates() ([]models.AppConfig, error) {
	out, err := s.execSQL("SELECT COALESCE(hex(payload_json), '') FROM templates ORDER BY updated_at DESC, rowid DESC;\n")
	if err != nil {
		return nil, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return nil, err
	}
	templates := make([]models.AppConfig, 0, len(rows))
	for _, row := range rows {
		var cfg models.AppConfig
		if err := json.Unmarshal([]byte(row[0]), &cfg); err != nil {
			return nil, fmt.Errorf("unmarshal template: %w", err)
		}
		templates = append(templates, cfg)
	}
	return templates, nil
}

// GetTemplate fetches a saved custom app template by ID.
func (s *Store) GetTemplate(id string) (models.AppConfig, bool, error) {
	sql := fmt.Sprintf("SELECT COALESCE(hex(payload_json), '') FROM templates WHERE id = %s LIMIT 1;\n", sqlText(id))
	out, err := s.execSQL(sql)
	if err != nil {
		return models.AppConfig{}, false, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return models.AppConfig{}, false, err
	}
	if len(rows) == 0 {
		return models.AppConfig{}, false, nil
	}
	var cfg models.AppConfig
	if err := json.Unmarshal([]byte(rows[0][0]), &cfg); err != nil {
		return models.AppConfig{}, false, err
	}
	return cfg, true, nil
}

// UpsertTemplate creates or updates a custom app template.
func (s *Store) UpsertTemplate(cfg models.AppConfig) error {
	payload, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	sql := fmt.Sprintf(`
INSERT INTO templates(id, name, title, updated_at, payload_json)
VALUES(%s, %s, %s, %s, %s)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name,
	title = excluded.title,
	updated_at = excluded.updated_at,
	payload_json = excluded.payload_json;
`,
		sqlText(cfg.ID),
		sqlText(cfg.Name),
		sqlText(cfg.Title),
		sqlText(now),
		sqlText(string(payload)),
	)
	_, err = s.execSQL(sql)
	return err
}

// DeleteTemplate deletes a custom app template by ID.
func (s *Store) DeleteTemplate(id string) error {
	sql := fmt.Sprintf("DELETE FROM templates WHERE id = %s;\n", sqlText(id))
	_, err := s.execSQL(sql)
	return err
}

// ListInstalledApps returns all persisted installed apps ordered newest first.
func (s *Store) ListInstalledApps() ([]models.InstalledApp, error) {
	out, err := s.execSQL("SELECT COALESCE(hex(payload_json), '') FROM installed_apps ORDER BY installed_at DESC, rowid DESC;\n")
	if err != nil {
		return nil, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return nil, err
	}
	apps := make([]models.InstalledApp, 0, len(rows))
	for _, row := range rows {
		var app models.InstalledApp
		if err := json.Unmarshal([]byte(row[0]), &app); err != nil {
			return nil, fmt.Errorf("unmarshal installed app: %w", err)
		}
		apps = append(apps, app)
	}
	return apps, nil
}

// GetInstalledApp returns a single installed app by ID.
func (s *Store) GetInstalledApp(id string) (models.InstalledApp, bool, error) {
	sql := fmt.Sprintf("SELECT COALESCE(hex(payload_json), '') FROM installed_apps WHERE id = %s LIMIT 1;\n", sqlText(id))
	out, err := s.execSQL(sql)
	if err != nil {
		return models.InstalledApp{}, false, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return models.InstalledApp{}, false, err
	}
	if len(rows) == 0 {
		return models.InstalledApp{}, false, nil
	}
	var app models.InstalledApp
	if err := json.Unmarshal([]byte(rows[0][0]), &app); err != nil {
		return models.InstalledApp{}, false, err
	}
	return app, true, nil
}

// UpsertInstalledApp persists or updates an installed app record.
func (s *Store) UpsertInstalledApp(app models.InstalledApp) error {
	payload, err := json.Marshal(app)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf(`
INSERT INTO installed_apps(id, name, status, installed_at, payload_json)
VALUES(%s, %s, %s, %s, %s)
ON CONFLICT(id) DO UPDATE SET
	name = excluded.name,
	status = excluded.status,
	installed_at = excluded.installed_at,
	payload_json = excluded.payload_json;
`,
		sqlText(app.ID),
		sqlText(app.Name),
		sqlText(app.Status),
		sqlText(app.InstalledAt),
		sqlText(string(payload)),
	)
	_, err = s.execSQL(sql)
	return err
}

// DeleteInstalledApp removes an installed app record by ID.
func (s *Store) DeleteInstalledApp(id string) error {
	sql := fmt.Sprintf("DELETE FROM installed_apps WHERE id = %s;\n", sqlText(id))
	_, err := s.execSQL(sql)
	return err
}

// AddAuditLog appends an operation audit entry.
func (s *Store) AddAuditLog(entry models.AuditLog) error {
	sql := fmt.Sprintf(`
INSERT INTO audit_logs(id, timestamp, action, target, user, status, details)
VALUES(%s, %s, %s, %s, %s, %s, %s);
`,
		sqlText(entry.ID),
		sqlText(entry.Timestamp),
		sqlText(entry.Action),
		sqlText(entry.Target),
		sqlText(entry.User),
		sqlText(entry.Status),
		sqlText(entry.Details),
	)
	_, err := s.execSQL(sql)
	return err
}

// ListAuditLogs returns the most recent audit log entries up to limit.
func (s *Store) ListAuditLogs(limit int) ([]models.AuditLog, error) {
	if limit <= 0 {
		limit = 200
	}
	sql := fmt.Sprintf(
		"SELECT COALESCE(hex(id), ''), COALESCE(hex(timestamp), ''), COALESCE(hex(action), ''), COALESCE(hex(target), ''), COALESCE(hex(user), ''), COALESCE(hex(status), ''), COALESCE(hex(details), '') FROM audit_logs ORDER BY timestamp DESC, rowid DESC LIMIT %d;\n",
		limit,
	)
	out, err := s.execSQL(sql)
	if err != nil {
		return nil, err
	}
	rows, err := parseHexLines(out, 7)
	if err != nil {
		return nil, err
	}
	logs := make([]models.AuditLog, 0, len(rows))
	for _, r := range rows {
		logs = append(logs, models.AuditLog{
			ID:        r[0],
			Timestamp: r[1],
			Action:    r[2],
			Target:    r[3],
			User:      r[4],
			Status:    r[5],
			Details:   r[6],
		})
	}
	return logs, nil
}

const settingsKeyStore = "store_settings"

// GetSettings retrieves persisted StoreSettings from SQLite.
func (s *Store) GetSettings() (models.StoreSettings, bool, error) {
	sql := fmt.Sprintf("SELECT COALESCE(hex(value), '') FROM settings WHERE key = %s LIMIT 1;\n", sqlText(settingsKeyStore))
	out, err := s.execSQL(sql)
	if err != nil {
		return models.StoreSettings{}, false, err
	}
	rows, err := parseHexLines(out, 1)
	if err != nil {
		return models.StoreSettings{}, false, err
	}
	if len(rows) == 0 || strings.TrimSpace(rows[0][0]) == "" {
		return models.StoreSettings{}, false, nil
	}
	var settings models.StoreSettings
	if err := json.Unmarshal([]byte(rows[0][0]), &settings); err != nil {
		return models.StoreSettings{}, false, fmt.Errorf("unmarshal settings: %w", err)
	}
	return settings, true, nil
}

// SaveSettings persists StoreSettings into SQLite.
func (s *Store) SaveSettings(settings models.StoreSettings) error {
	payload, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf(`
INSERT INTO settings(key, value)
VALUES(%s, %s)
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
`,
		sqlText(settingsKeyStore),
		sqlText(string(payload)),
	)
	_, err = s.execSQL(sql)
	return err
}
