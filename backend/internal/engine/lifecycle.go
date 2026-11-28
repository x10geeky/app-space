package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ugos-appstore/backend/internal/models"
)

type simState struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updatedAt"`
}

// DeployApp generates Compose configuration (if not already present), writes deployment
// artifacts under <dataDir>/deployments/<id>/docker-compose.yml, and starts the app in live
// Docker Engine mode or managed simulation mode.
func (e *Engine) DeployApp(ctx context.Context, cfg models.AppConfig) (models.InstalledApp, error) {
	if strings.TrimSpace(cfg.Image) == "" {
		return models.InstalledApp{}, errors.New("image is required to deploy an application")
	}

	composeYAML := strings.TrimSpace(cfg.ComposeYAML)
	if composeYAML == "" {
		generated, err := e.GenerateCompose(cfg)
		if err != nil {
			return models.InstalledApp{}, err
		}
		composeYAML = generated
	}

	baseName := nonEmpty(cfg.Name, cfg.ContainerName, imageBaseName(cfg.Image))
	appID := sanitizeDeploymentID(cfg.ID)
	if appID == "" {
		appID = sanitizeServiceName(baseName, cfg.ContainerName, cfg.Image) + "-" + randomHex(4)
	}

	cfg.ID = appID
	cfg.ComposeYAML = composeYAML

	if err := e.ensureDeploymentDir(appID, composeYAML); err != nil {
		return models.InstalledApp{}, err
	}
	if err := e.prepareSupportFiles(ctx, appID, cfg); err != nil {
		return models.InstalledApp{}, err
	}

	dataPaths := extractDataPaths([]models.AppConfig{cfg})
	perm := e.CheckPermissions(ctx)
	if err := requireLiveDocker(perm); err != nil {
		return models.InstalledApp{}, err
	}

	status := "simulated"
	if perm.Accessible && perm.Mode == "live" {
		if err := prepareVolumeOwnership(ctx, cfg.Volumes); err != nil {
			return models.InstalledApp{}, err
		}
		composePath := e.composeFilePath(appID)
		if _, err := e.runDockerCompose(ctx, composeProjectName(appID), composePath, "up", "-d"); err != nil {
			return models.InstalledApp{}, fmt.Errorf("docker compose up failed: %w", err)
		}
		status = "running"
	} else {
		e.writeSimState(appID, status, fmt.Sprintf("Deployed %s (%s) in simulation mode (%s)", baseName, formatImageRef(cfg.Image, cfg.Tag), perm.Message))
	}

	repo := ""
	if strings.TrimSpace(cfg.RepositoryID) == "" {
		repo = "custom"
	}

	return models.InstalledApp{
		ID:          appID,
		Name:        baseName,
		Title:       nonEmpty(cfg.Title, cfg.ContainerName, baseName),
		IconURL:     cfg.IconURL,
		Status:      status,
		Image:       formatImageRef(cfg.Image, cfg.Tag),
		Version:     nonEmpty(cfg.Tag, "latest"),
		WebUI:       cfg.WebUI,
		Repository:  repo,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		Config:      cfg,
		ComposeYAML: composeYAML,
		DataPaths:   dataPaths,
	}, nil
}

// DeployComposeProject deploys a single or multi-container Compose project using the provided
// raw Compose YAML while tracking host data paths across all services.
func (e *Engine) DeployComposeProject(ctx context.Context, projectName string, yamlStr string, services []models.AppConfig) (models.InstalledApp, error) {
	trimmedYAML := strings.TrimSpace(yamlStr)
	if trimmedYAML == "" {
		return models.InstalledApp{}, errors.New("compose YAML cannot be empty")
	}

	if len(services) == 0 {
		parsed, err := e.ParseComposeYAML(trimmedYAML)
		if err != nil {
			return models.InstalledApp{}, err
		}
		services = parsed.Services
		if strings.TrimSpace(projectName) == "" {
			projectName = parsed.ProjectName
		}
	}

	projTitle := nonEmpty(strings.TrimSpace(projectName), "compose-project")
	projSlug := sanitizeServiceName(projTitle, "", projTitle)
	appID := projSlug + "-" + randomHex(4)

	if err := e.ensureDeploymentDir(appID, trimmedYAML); err != nil {
		return models.InstalledApp{}, err
	}

	var primaryCfg models.AppConfig
	if len(services) > 0 {
		primaryCfg = services[0]
	}
	primaryCfg.ID = appID
	primaryCfg.Name = nonEmpty(primaryCfg.Name, projSlug)
	primaryCfg.Title = projTitle
	primaryCfg.ComposeYAML = trimmedYAML

	dataPaths := extractDataPaths(services)
	perm := e.CheckPermissions(ctx)
	if err := requireLiveDocker(perm); err != nil {
		return models.InstalledApp{}, err
	}

	status := "simulated"
	if perm.Accessible && perm.Mode == "live" {
		composePath := e.composeFilePath(appID)
		if _, err := e.runDockerCompose(ctx, composeProjectName(appID), composePath, "up", "-d"); err != nil {
			return models.InstalledApp{}, fmt.Errorf("docker compose up failed: %w", err)
		}
		status = "running"
	} else {
		e.writeSimState(appID, status, fmt.Sprintf("Deployed Compose project %q (%d service(s)) in simulation mode", projTitle, len(services)))
	}

	imageSummary := nonEmpty(formatImageRef(primaryCfg.Image, primaryCfg.Tag), "custom-build")
	if len(services) > 1 {
		imageSummary = fmt.Sprintf("%s (+%d services)", imageSummary, len(services)-1)
	}

	return models.InstalledApp{
		ID:          appID,
		Name:        projSlug,
		Title:       projTitle,
		IconURL:     primaryCfg.IconURL,
		Status:      status,
		Image:       imageSummary,
		Version:     nonEmpty(primaryCfg.Tag, "latest"),
		WebUI:       primaryCfg.WebUI,
		Repository:  nonEmpty(primaryCfg.RepositoryID, "compose-import"),
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		Config:      primaryCfg,
		ComposeYAML: trimmedYAML,
		DataPaths:   dataPaths,
	}, nil
}

// ContainerAction executes start, stop, restart, or update on an installed app and returns
// the resulting status ("running", "stopped", or "simulated").
func (e *Engine) ContainerAction(ctx context.Context, app models.InstalledApp, action string) (string, error) {
	act := strings.ToLower(strings.TrimSpace(action))
	switch act {
	case "start", "stop", "restart", "update":
	default:
		return "", fmt.Errorf("unsupported container action %q (expected start, stop, restart, or update)", action)
	}

	appID := sanitizeDeploymentID(app.ID)
	if appID == "" {
		appID = sanitizeServiceName(app.Name, app.Config.ContainerName, app.Image)
	}

	composeYAML := strings.TrimSpace(app.ComposeYAML)
	if composeYAML == "" && strings.TrimSpace(app.Config.Image) != "" {
		if gen, err := e.GenerateCompose(app.Config); err == nil {
			composeYAML = gen
		}
	}
	if composeYAML != "" {
		if err := e.ensureDeploymentDir(appID, composeYAML); err != nil {
			return "", err
		}
	}

	perm := e.CheckPermissions(ctx)
	if err := requireLiveDocker(perm); err != nil {
		return "", err
	}
	if perm.Accessible && perm.Mode == "live" {
		composePath := e.composeFilePath(appID)
		proj := composeProjectName(appID)
		switch act {
		case "start":
			if _, err := e.runDockerCompose(ctx, proj, composePath, "up", "-d"); err != nil {
				return "", fmt.Errorf("start failed: %w", err)
			}
			return "running", nil
		case "stop":
			if _, err := e.runDockerCompose(ctx, proj, composePath, "stop"); err != nil {
				return "", fmt.Errorf("stop failed: %w", err)
			}
			return "stopped", nil
		case "restart":
			if _, err := e.runDockerCompose(ctx, proj, composePath, "restart"); err != nil {
				return "", fmt.Errorf("restart failed: %w", err)
			}
			return "running", nil
		case "update":
			if _, err := e.runDockerCompose(ctx, proj, composePath, "pull"); err != nil {
				return "", fmt.Errorf("image pull failed: %w", err)
			}
			if _, err := e.runDockerCompose(ctx, proj, composePath, "up", "-d"); err != nil {
				return "", fmt.Errorf("update deploy failed: %w", err)
			}
			return "running", nil
		}
	}

	// Simulation mode state transition.
	newStatus := "simulated"
	if act == "stop" {
		newStatus = "stopped"
	}
	e.writeSimState(appID, newStatus, fmt.Sprintf("Action %q executed in simulation mode -> status %q", act, newStatus))
	return newStatus, nil
}

// GetLogs returns container logs from Docker Compose/Engine when live, or simulated lifecycle logs
// when operating without Docker socket access.
func (e *Engine) GetLogs(ctx context.Context, app models.InstalledApp) (string, error) {
	appID := sanitizeDeploymentID(app.ID)
	if appID == "" {
		appID = sanitizeServiceName(app.Name, app.Config.ContainerName, app.Image)
	}

	perm := e.CheckPermissions(ctx)
	if perm.Accessible && perm.Mode == "live" {
		composePath := e.composeFilePath(appID)
		if _, err := os.Stat(composePath); err == nil {
			out, err := e.runDockerCompose(ctx, composeProjectName(appID), composePath, "logs", "--tail=200", "--no-color")
			if err == nil {
				return out, nil
			}
		}
		if cn := strings.TrimSpace(app.Config.ContainerName); cn != "" {
			out, err := e.runDockerCmd(ctx, "logs", "--tail=200", cn)
			if err == nil {
				return out, nil
			}
		}
	}

	if e.dataDir != "" {
		logPath := filepath.Join(e.deploymentDir(appID), "container.log")
		if raw, err := os.ReadFile(logPath); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			return string(raw), nil
		}
	}

	return fmt.Sprintf("[%s] [simulation] %s (%s) status=%s\n[%s] [simulation] %s\n",
		time.Now().UTC().Format(time.RFC3339),
		nonEmpty(app.Title, app.Name, appID),
		app.Image,
		nonEmpty(app.Status, "simulated"),
		time.Now().UTC().Format(time.RFC3339),
		perm.Message,
	), nil
}

// UninstallApp stops and removes the container/compose stack and deployment metadata.
// Host data directories in app.DataPaths are ONLY deleted when deleteData is explicitly true
// and every path passes strict safety validation against system and volume root directories.
func (e *Engine) UninstallApp(ctx context.Context, app models.InstalledApp, deleteData bool) error {
	appID := sanitizeDeploymentID(app.ID)
	if appID == "" {
		appID = sanitizeServiceName(app.Name, app.Config.ContainerName, app.Image)
	}

	perm := e.CheckPermissions(ctx)
	if perm.Accessible && perm.Mode == "live" {
		composePath := e.composeFilePath(appID)
		if _, err := os.Stat(composePath); err == nil {
			args := []string{"down", "--remove-orphans"}
			if deleteData {
				args = append(args, "--volumes")
			}
			if _, err := e.runDockerCompose(ctx, composeProjectName(appID), composePath, args...); err != nil {
				return fmt.Errorf("docker compose down failed: %w", err)
			}
		} else if cn := strings.TrimSpace(app.Config.ContainerName); cn != "" {
			_, _ = e.runDockerCmd(ctx, "rm", "-f", cn)
		}
	}

	if e.dataDir != "" && appID != "" {
		depDir := e.deploymentDir(appID)
		if err := os.RemoveAll(depDir); err != nil {
			return fmt.Errorf("failed to remove deployment metadata %s: %w", depDir, err)
		}
	}

	if !deleteData {
		return nil
	}

	var deleteErrs []string
	for _, rawPath := range app.DataPaths {
		if err := isSafeDataPathForDeletion(rawPath, e.dataDir); err != nil {
			deleteErrs = append(deleteErrs, fmt.Sprintf("skipped unsafe data path %q: %v", rawPath, err))
			continue
		}
		clean := filepath.Clean(strings.TrimSpace(rawPath))
		if err := os.RemoveAll(clean); err != nil {
			deleteErrs = append(deleteErrs, fmt.Sprintf("failed to remove data path %q: %v", clean, err))
		}
	}
	if len(deleteErrs) > 0 {
		return errors.New(strings.Join(deleteErrs, "; "))
	}
	return nil
}

func (e *Engine) deploymentDir(appID string) string {
	return filepath.Join(e.dataDir, "deployments", appID)
}

func (e *Engine) composeFilePath(appID string) string {
	return filepath.Join(e.deploymentDir(appID), "docker-compose.yml")
}

func (e *Engine) ensureDeploymentDir(appID, composeYAML string) error {
	if e.dataDir == "" {
		return nil
	}
	dir := e.deploymentDir(appID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create deployment directory %s: %w", dir, err)
	}
	return os.WriteFile(e.composeFilePath(appID), []byte(composeYAML+"\n"), 0o644)
}

func (e *Engine) prepareSupportFiles(ctx context.Context, appID string, cfg models.AppConfig) error {
	if e.dataDir == "" {
		return nil
	}
	for _, opt := range cfg.SecurityOpt {
		trimmed := strings.TrimSpace(opt)
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, "seccomp=http://") && !strings.HasPrefix(lower, "seccomp=https://") {
			continue
		}
		seccompURL := trimmed[len("seccomp="):]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, seccompURL, nil)
		if err != nil {
			return fmt.Errorf("invalid seccomp URL %q: %w", seccompURL, err)
		}
		client := &http.Client{Timeout: 20 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("failed to download seccomp profile from %s: %w", seccompURL, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("failed to read seccomp profile: %w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("seccomp profile download returned HTTP %d", resp.StatusCode)
		}
		dest := filepath.Join(e.deploymentDir(appID), "seccomp.json")
		if err := os.WriteFile(dest, body, 0o644); err != nil {
			return fmt.Errorf("failed to write seccomp profile %s: %w", dest, err)
		}
	}
	return nil
}

func prepareVolumeOwnership(ctx context.Context, volumes []models.VolumeMapping) error {
	for _, v := range volumes {
		spec := strings.TrimSpace(v.Chown)
		hostPath := strings.TrimSpace(v.HostPath)
		if spec == "" || hostPath == "" || !filepath.IsAbs(hostPath) {
			continue
		}
		parts := strings.Split(spec, ":")
		if len(parts) != 2 {
			return fmt.Errorf("invalid volume chown %q for %s (expected uid:gid)", spec, hostPath)
		}
		uid, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		gid, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || uid < 0 || gid < 0 {
			return fmt.Errorf("invalid volume chown %q for %s (expected numeric uid:gid)", spec, hostPath)
		}

		// Try direct chown first (fast path for paths mounted into the store container like /volume1).
		if err := os.MkdirAll(hostPath, 0o755); err == nil {
			walkErr := filepath.WalkDir(hostPath, func(p string, _ fs.DirEntry, wErr error) error {
				if wErr != nil {
					return wErr
				}
				return os.Chown(p, uid, gid)
			})
			if walkErr == nil {
				continue
			}
		}

		// Fallback via host Docker daemon so paths on other volumes (e.g. /volume2) also work without SSH.
		cmd := exec.CommandContext(
			ctx,
			"docker", "run", "--rm",
			"-v", fmt.Sprintf("%s:/target", hostPath),
			"alpine:3.20",
			"chown", "-R", fmt.Sprintf("%d:%d", uid, gid), "/target",
		)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("failed to chown %s to %d:%d: %v (%s)", hostPath, uid, gid, err, strings.TrimSpace(out.String()))
		}
	}
	return nil
}

// FixPermissions applies uid:gid ownership to an installed app's host volume directories
// and restarts the container so permission errors (e.g. User 1000 cannot write to /data)
// can be resolved directly from the UI without SSH.
func (e *Engine) FixPermissions(ctx context.Context, app models.InstalledApp, chownSpec string) (string, error) {
	spec := strings.TrimSpace(chownSpec)
	if spec == "" {
		spec = "1000:1000"
	}

	vols := make([]models.VolumeMapping, 0, len(app.Config.Volumes)+len(app.DataPaths))
	for _, v := range app.Config.Volumes {
		if strings.TrimSpace(v.HostPath) == "" || v.ReadOnly {
			continue
		}
		if strings.TrimSpace(v.Chown) == "" {
			v.Chown = spec
		}
		vols = append(vols, v)
	}
	if len(vols) == 0 {
		for _, p := range app.DataPaths {
			if strings.TrimSpace(p) == "" {
				continue
			}
			vols = append(vols, models.VolumeMapping{
				HostPath: p,
				Chown:    spec,
			})
		}
	}

	perm := e.CheckPermissions(ctx)
	if err := requireLiveDocker(perm); err != nil {
		return "", err
	}
	if perm.Accessible && perm.Mode == "live" {
		if err := prepareVolumeOwnership(ctx, vols); err != nil {
			return "", err
		}
		return e.ContainerAction(ctx, app, "restart")
	}

	return "simulated", nil
}

func (e *Engine) writeSimState(appID, status, logLine string) {
	if e.dataDir == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	dir := e.deploymentDir(appID)
	_ = os.MkdirAll(dir, 0o755)

	st := simState{
		ID:        appID,
		Status:    status,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if data, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "state.json"), data, 0o644)
	}

	f, err := os.OpenFile(filepath.Join(dir, "container.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, _ = fmt.Fprintf(f, "[%s] [simulation] %s\n", time.Now().UTC().Format(time.RFC3339), logLine)
		_ = f.Close()
	}
}

func (e *Engine) runDockerCompose(ctx context.Context, project, composePath string, args ...string) (string, error) {
	fullArgs := append([]string{"compose", "-p", project, "-f", composePath}, args...)
	out, err := e.runDockerCmd(ctx, fullArgs...)
	if err == nil {
		return out, nil
	}
	// Fallback to legacy docker-compose binary if `docker compose` plugin is absent.
	if strings.Contains(out, "is not a docker command") || strings.Contains(out, "unknown command") {
		legacyArgs := append([]string{"-p", project, "-f", composePath}, args...)
		cmd := exec.CommandContext(ctx, "docker-compose", legacyArgs...)
		if dh := strings.TrimSpace(os.Getenv("DOCKER_HOST")); dh != "" {
			cmd.Env = append(os.Environ(), "DOCKER_HOST="+dh)
		}
		raw, lErr := cmd.CombinedOutput()
		if lErr != nil {
			return string(raw), fmt.Errorf("%w: %s", lErr, strings.TrimSpace(string(raw)))
		}
		return string(raw), nil
	}
	return out, err
}

func (e *Engine) runDockerCmd(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if dh := strings.TrimSpace(os.Getenv("DOCKER_HOST")); dh != "" {
		cmd.Env = append(os.Environ(), "DOCKER_HOST="+dh)
	}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return string(raw), fmt.Errorf("%w: %s", err, strings.TrimSpace(string(raw)))
	}
	return string(raw), nil
}

func extractDataPaths(services []models.AppConfig) []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, svc := range services {
		for _, v := range svc.Volumes {
			hp := strings.TrimSpace(v.HostPath)
			if hp == "" || !strings.HasPrefix(hp, "/") {
				continue
			}
			clean := filepath.Clean(hp)
			if isProtectedSystemOrSocketPath(clean) || isInsideUGOSStoreMetadata(clean) {
				continue
			}
			if !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
		}
	}
	return out
}

func isProtectedSystemOrSocketPath(clean string) bool {
	if clean == "/" || clean == "/var/run/docker.sock" || clean == "/run/docker.sock" {
		return true
	}
	for _, p := range []string{"/dev", "/proc", "/sys", "/etc", "/bin", "/sbin", "/usr", "/var/run", "/run", "/boot", "/lib", "/lib64", "/System"} {
		if clean == p || strings.HasPrefix(clean, p+"/") {
			return true
		}
	}
	return false
}

func isSafeDataPathForDeletion(rawPath, dataDir string) error {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return errors.New("empty path")
	}
	if containsTraversalSegment(trimmed) || strings.ContainsRune(trimmed, '\x00') {
		return errors.New("path contains '..' or null byte")
	}
	clean := filepath.Clean(trimmed)
	if !filepath.IsAbs(clean) {
		return errors.New("path must be absolute")
	}
	if isInsideUGOSStoreMetadata(clean) {
		return errors.New("cannot delete ugos-community-store metadata directory")
	}
	if dataDir != "" {
		cleanData := filepath.Clean(dataDir)
		if clean == cleanData || strings.HasPrefix(cleanData, clean+string(filepath.Separator)) {
			return errors.New("cannot delete engine data directory or its parent")
		}
	}

	exactProtected := map[string]bool{
		"/": true, "/bin": true, "/boot": true, "/dev": true, "/etc": true,
		"/home": true, "/lib": true, "/lib64": true, "/media": true, "/mnt": true,
		"/opt": true, "/proc": true, "/root": true, "/run": true, "/sbin": true,
		"/srv": true, "/sys": true, "/tmp": true, "/usr": true, "/var": true,
		"/var/run": true, "/var/log": true, "/var/lib": true,
		"/Users": true, "/System": true, "/Applications": true, "/Library": true, "/Volumes": true,
	}
	if exactProtected[clean] {
		return fmt.Errorf("%q is a protected system directory", clean)
	}
	if isProtectedSystemOrSocketPath(clean) {
		return fmt.Errorf("%q resides inside a protected system directory", clean)
	}

	segs := splitPathSegments(clean)
	if len(segs) < 2 {
		return fmt.Errorf("%q is a top-level root directory", clean)
	}
	if strings.HasPrefix(strings.ToLower(segs[0]), "volume") && len(segs) == 2 && strings.EqualFold(segs[1], "docker") {
		return fmt.Errorf("%q is a shared docker root directory", clean)
	}
	if (segs[0] == "Volumes" || segs[0] == "Users" || segs[0] == "home") && len(segs) == 2 {
		return fmt.Errorf("%q is a top-level mount or user home root", clean)
	}
	return nil
}

func splitPathSegments(clean string) []string {
	parts := strings.Split(strings.Trim(clean, "/"), "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sanitizeDeploymentID(id string) string {
	s := strings.TrimSpace(id)
	if s == "" || strings.ContainsAny(s, "/\\") || s == "." || s == ".." || strings.Contains(s, "..") {
		return ""
	}
	return s
}

func composeProjectName(appID string) string {
	s := strings.ToLower(appID)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-_")
	if res == "" {
		return "ugos-app"
	}
	if !((res[0] >= 'a' && res[0] <= 'z') || (res[0] >= '0' && res[0] <= '9')) {
		return "ugos-" + res
	}
	return res
}

func imageBaseName(img string) string {
	base, _ := splitImageAndTag(img)
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	return base
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b)
}

// requireLiveDocker returns an error instead of silently falling back to simulation mode
// when UGOS_REQUIRE_DOCKER is enabled (set in the packaged Docker app).
func requireLiveDocker(perm models.DockerPermissionStatus) error {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("UGOS_REQUIRE_DOCKER"))) {
	case "1", "true", "yes", "on":
	default:
		return nil
	}
	if perm.Accessible && perm.Mode == "live" {
		return nil
	}
	return fmt.Errorf("Docker Engine is not accessible (%s); refusing to run in simulation mode", perm.Message)
}
