package engine

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ugos-appstore/backend/internal/models"
)

func TestCheckPermissions_LiveAndSimulation(t *testing.T) {
	ctx := context.Background()
	eng := NewEngine(t.TempDir())

	// 1. Missing socket -> simulation mode with clear diagnostic message.
	t.Setenv("DOCKER_HOST", "unix:///tmp/nonexistent-ugos-docker-sock-test.sock")
	sim := eng.CheckPermissions(ctx)
	if sim.Accessible {
		t.Fatalf("expected Accessible=false for missing socket, got true")
	}
	if sim.Mode != "simulation" {
		t.Fatalf("expected Mode=simulation, got %q", sim.Mode)
	}
	if sim.Message == "" {
		t.Fatalf("expected non-empty diagnostic message in simulation mode")
	}

	// 2. Live HTTP-over-unix-socket mock -> live mode with server version & arch.
	// Use short /tmp dir to stay well under macOS 104-byte unix sun_path limit.
	sockDir, err := os.MkdirTemp("/tmp", "ugos-dk-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "d.sock")

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("net.Listen unix failed: %v", err)
	}
	defer ln.Close()

	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/version" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{
					"Version": "27.3.1",
					"Arch":    "amd64",
				})
				return
			}
			http.NotFound(w, r)
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	t.Setenv("DOCKER_HOST", "unix://"+sockPath)
	live := eng.CheckPermissions(ctx)
	if !live.Accessible {
		t.Fatalf("expected Accessible=true for live socket, got false (message=%q)", live.Message)
	}
	if live.Mode != "live" {
		t.Fatalf("expected Mode=live, got %q", live.Mode)
	}
	if live.ServerVersion != "27.3.1" || live.Architecture != "amd64" {
		t.Fatalf("unexpected version/arch: %+v", live)
	}
}

func TestGenerateCompose_CanonicalAndRoundTrip(t *testing.T) {
	eng := NewEngine(t.TempDir())

	if _, err := eng.GenerateCompose(models.AppConfig{}); err == nil {
		t.Fatalf("expected error when generating compose without image")
	}

	cfg := models.AppConfig{
		Name:          "jellyfin",
		ContainerName: "ugos-jellyfin",
		Image:         "lscr.io/linuxserver/jellyfin",
		Tag:           "10.9.11",
		NetworkMode:   "bridge",
		RestartPolicy: "unless-stopped",
		Privileged:    true,
		Capabilities:  []string{"NET_ADMIN"},
		Ports: []models.PortMapping{
			{HostPort: 8096, ContainerPort: 8096, Protocol: "tcp"},
			{HostPort: 7359, ContainerPort: 7359, Protocol: "udp"},
		},
		Volumes: []models.VolumeMapping{
			{HostPath: "/volume2/docker/jellyfin/config", ContainerPath: "/config", ReadOnly: false},
			{HostPath: "/volume2/media/movies", ContainerPath: "/movies", ReadOnly: true},
		},
		Environment: []models.EnvVar{
			{Key: "PUID", Value: "1000"},
			{Key: "PGID", Value: "1000"},
			{Key: "TZ", Value: "UTC"},
			{Key: "API_SECRET", Value: "my:pass#1"},
		},
		Devices:     []string{"/dev/dri:/dev/dri"},
		Entrypoint:  []string{"/init"},
		Command:     []string{"--nowebclient", "--datadir=/config"},
		MemoryLimit: "2g",
		CPUShares:   512,
		CPUs:        "1.5",
	}

	yamlOut, err := eng.GenerateCompose(cfg)
	if err != nil {
		t.Fatalf("GenerateCompose failed: %v", err)
	}

	for _, mustContain := range []string{
		"services:",
		"  jellyfin:",
		"image: lscr.io/linuxserver/jellyfin:10.9.11",
		"container_name: ugos-jellyfin",
		"network_mode: bridge",
		"restart: unless-stopped",
		"privileged: true",
		"- NET_ADMIN",
		`"8096:8096/tcp"`,
		`"7359:7359/udp"`,
		`"/volume2/docker/jellyfin/config:/config"`,
		`"/volume2/media/movies:/movies:ro"`,
		`"API_SECRET=my:pass#1"`,
		`"/dev/dri:/dev/dri"`,
		"mem_limit: 2g",
		"cpu_shares: 512",
		"cpus: 1.5",
	} {
		if !strings.Contains(yamlOut, mustContain) {
			t.Fatalf("generated YAML missing %q:\n%s", mustContain, yamlOut)
		}
	}

	parsed, err := eng.ParseComposeYAML(yamlOut)
	if err != nil {
		t.Fatalf("ParseComposeYAML failed on generated compose: %v\n%s", err, yamlOut)
	}
	if len(parsed.Services) != 1 {
		t.Fatalf("expected 1 parsed service, got %d", len(parsed.Services))
	}
	svc := parsed.Services[0]
	if svc.Image != cfg.Image || svc.Tag != cfg.Tag || svc.ContainerName != cfg.ContainerName {
		t.Fatalf("round-trip identity mismatch: %+v", svc)
	}
	if len(svc.Ports) != 2 || svc.Ports[1].Protocol != "udp" {
		t.Fatalf("round-trip ports mismatch: %+v", svc.Ports)
	}
	if len(svc.Volumes) != 2 || !svc.Volumes[1].ReadOnly {
		t.Fatalf("round-trip volumes mismatch: %+v", svc.Volumes)
	}
	if svc.CPUShares != 512 || svc.MemoryLimit != "2g" || svc.CPUs != "1.5" {
		t.Fatalf("round-trip resource limits mismatch: %+v", svc)
	}
}

func TestValidateConfig_ErrorsAndWarnings(t *testing.T) {
	eng := NewEngine(t.TempDir())

	// 1. Multiple errors: missing image, bad containerName, port conflict, duplicate port, ugos-community-store path.
	badCfg := models.AppConfig{
		ContainerName: "bad container!",
		Ports: []models.PortMapping{
			{HostPort: 8096, ContainerPort: 8096, Protocol: "tcp"},
			{HostPort: 8096, ContainerPort: 8097, Protocol: "tcp"},
		},
		Volumes: []models.VolumeMapping{
			{HostPath: "/volume2/docker/ugos-community-store/media", ContainerPath: "/media"},
			{HostPath: "/", ContainerPath: "relative"},
		},
	}
	res := eng.ValidateConfig(badCfg, []int{8096})
	if res.Valid {
		t.Fatalf("expected Valid=false, got true; issues=%+v", res.Issues)
	}

	hasIssue := func(issues []models.ValidationIssue, level, field, substr string) bool {
		for _, iss := range issues {
			if iss.Level == level && iss.Field == field && strings.Contains(strings.ToLower(iss.Message), strings.ToLower(substr)) {
				return true
			}
		}
		return false
	}

	if !hasIssue(res.Issues, "error", "image", "required") {
		t.Fatalf("missing image error not reported: %+v", res.Issues)
	}
	if !hasIssue(res.Issues, "error", "containerName", "invalid") {
		t.Fatalf("invalid containerName error not reported: %+v", res.Issues)
	}
	if !hasIssue(res.Issues, "error", "ports", "conflicts") {
		t.Fatalf("port conflict error not reported: %+v", res.Issues)
	}
	if !hasIssue(res.Issues, "error", "ports", "duplicate") {
		t.Fatalf("duplicate port error not reported: %+v", res.Issues)
	}
	if !hasIssue(res.Issues, "error", "volumes", "ugos-community-store") {
		t.Fatalf("ugos-community-store path error not reported: %+v", res.Issues)
	}

	// 2. Warnings only -> Valid must still be true.
	warnCfg := models.AppConfig{
		Name:          "jellyfin",
		ContainerName: "jellyfin",
		Image:         "lscr.io/linuxserver/jellyfin",
		Tag:           "latest",
		NetworkMode:   "host",
		Privileged:    true,
		Environment: []models.EnvVar{
			{Key: "ADMIN_PASSWORD", Value: "changeme", IsSecret: true},
		},
	}
	warnRes := eng.ValidateConfig(warnCfg, nil)
	if !warnRes.Valid {
		t.Fatalf("expected Valid=true when only warnings are present, issues=%+v", warnRes.Issues)
	}
	if !hasIssue(warnRes.Issues, "warning", "privileged", "privileged") {
		t.Fatalf("missing privileged warning: %+v", warnRes.Issues)
	}
	if !hasIssue(warnRes.Issues, "warning", "networkMode", "host") {
		t.Fatalf("missing host network warning: %+v", warnRes.Issues)
	}
	if !hasIssue(warnRes.Issues, "warning", "environment", "puid/pgid") {
		t.Fatalf("missing PUID/PGID warning: %+v", warnRes.Issues)
	}
	if !hasIssue(warnRes.Issues, "warning", "environment", "tz") {
		t.Fatalf("missing TZ warning: %+v", warnRes.Issues)
	}
	if !hasIssue(warnRes.Issues, "warning", "environment", "weak") {
		t.Fatalf("missing weak secret warning: %+v", warnRes.Issues)
	}
}

func TestParseComposeYAML_MultiContainerAndWarnings(t *testing.T) {
	eng := NewEngine(t.TempDir())

	composeYAML := `
name: immich-stack
services:
  server:
    image: ghcr.io/immich-app/immich-server:release
    container_name: immich_server
    ports:
      - "2283:2283"
      - target: 8081
        published: 8081
        protocol: tcp
    volumes:
      - /volume2/photos:/usr/src/app/upload
      - type: bind
        source: /volume2/docker/immich/cache
        target: /cache
        read_only: true
    environment:
      - DB_HOSTNAME=database
      - DB_PASSWORD=super_secure_value
    networks:
      - immich_net
    depends_on:
      database:
        condition: service_healthy
    restart: always
    devices:
      - /dev/dri:/dev/dri
    privileged: false
    cap_add:
      - SYS_PTRACE
    entrypoint: ["/bin/sh", "-c"]
    command: "start.sh --prod"
    labels:
      com.ugos.custom: "true"
  database:
    image: postgres:16-alpine
    container_name: immich_postgres
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: strong_pg_password
    volumes:
      - pgdata:/var/lib/postgresql/data
    networks: [immich_net]
    restart: unless-stopped
networks:
  immich_net:
volumes:
  pgdata:
x-meta: custom
`

	res, err := eng.ParseComposeYAML(composeYAML)
	if err != nil {
		t.Fatalf("ParseComposeYAML failed: %v", err)
	}
	if res.ProjectName != "immich-stack" {
		t.Fatalf("expected ProjectName=immich-stack, got %q", res.ProjectName)
	}
	if len(res.Services) != 2 {
		t.Fatalf("expected 2 services, got %d", len(res.Services))
	}

	srv := res.Services[0]
	if srv.Name != "server" || srv.Image != "ghcr.io/immich-app/immich-server" || srv.Tag != "release" {
		t.Fatalf("unexpected server service identity: %+v", srv)
	}
	if len(srv.Ports) != 2 || srv.Ports[1].HostPort != 8081 || srv.Ports[1].ContainerPort != 8081 {
		t.Fatalf("unexpected server ports: %+v", srv.Ports)
	}
	if len(srv.Volumes) != 2 || !srv.Volumes[1].ReadOnly || srv.Volumes[1].HostPath != "/volume2/docker/immich/cache" {
		t.Fatalf("unexpected server volumes: %+v", srv.Volumes)
	}
	if len(srv.Capabilities) != 1 || srv.Capabilities[0] != "SYS_PTRACE" {
		t.Fatalf("unexpected cap_add: %+v", srv.Capabilities)
	}
	if len(srv.Entrypoint) != 2 || len(srv.Command) != 2 || srv.Command[1] != "--prod" {
		t.Fatalf("unexpected entrypoint/command: entrypoint=%v command=%v", srv.Entrypoint, srv.Command)
	}

	db := res.Services[1]
	if db.Name != "database" || db.Image != "postgres" || db.Tag != "16-alpine" {
		t.Fatalf("unexpected db service: %+v", db)
	}
	if db.NetworkMode != "immich_net" {
		t.Fatalf("expected db NetworkMode=immich_net, got %q", db.NetworkMode)
	}

	// Verify warnings for unsupported top-level key x-meta and service key labels.
	joinedWarnings := strings.Join(res.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "x-meta") || !strings.Contains(joinedWarnings, "labels") {
		t.Fatalf("expected warnings for x-meta and labels, got: %v", res.Warnings)
	}

	// Malformed YAML tests.
	for _, bad := range []string{
		"",
		"services:\n\tbad_tab: true",
		"services:\n  web:\n    ports: [8080:80",
		"version: '3'",
		"services:\n  web:\n    restart: always", // missing image & build
	} {
		if _, err := eng.ParseComposeYAML(bad); err == nil {
			t.Fatalf("expected error for malformed compose YAML:\n%s", bad)
		}
	}
}

func TestParseDockerCLI_SupportedUnsupportedAndSecurity(t *testing.T) {
	eng := NewEngine(t.TempDir())

	cmd := `docker run -d \
  --name test-app \
  -p 8080:80/tcp \
  -v "/volume2/docker/test:/config:ro" \
  --mount type=bind,source=/volume2/media,target=/media,readonly \
  -e TZ=UTC \
  -e "APP_MSG=hello world" \
  --network bridge \
  --restart unless-stopped \
  -m 1g \
  --cpus 2 \
  --device /dev/dri:/dev/dri \
  --privileged \
  --entrypoint "/bin/sh" \
  --gpus all \
  --ulimit nofile=65536:65536 \
  --pid=host \
  --label org.ugos=demo \
  nginx:1.27 -c /etc/nginx/custom.conf`

	res, err := eng.ParseDockerCLI(cmd)
	if err != nil {
		t.Fatalf("ParseDockerCLI failed: %v", err)
	}

	if res.Config.ContainerName != "test-app" || res.Config.Image != "nginx" || res.Config.Tag != "1.27" {
		t.Fatalf("unexpected parsed identity: %+v", res.Config)
	}
	if len(res.Config.Ports) != 1 || res.Config.Ports[0].HostPort != 8080 || res.Config.Ports[0].ContainerPort != 80 {
		t.Fatalf("unexpected ports: %+v", res.Config.Ports)
	}
	if len(res.Config.Volumes) != 2 || !res.Config.Volumes[0].ReadOnly || !res.Config.Volumes[1].ReadOnly || res.Config.Volumes[1].HostPath != "/volume2/media" {
		t.Fatalf("unexpected volumes: %+v", res.Config.Volumes)
	}
	if !res.Config.Privileged || res.Config.MemoryLimit != "1g" || res.Config.CPUs != "2" || res.Config.NetworkMode != "bridge" {
		t.Fatalf("unexpected flags: %+v", res.Config)
	}
	if len(res.Config.Command) != 2 || res.Config.Command[0] != "-c" {
		t.Fatalf("unexpected command args: %+v", res.Config.Command)
	}

	for _, expectedFlag := range []string{"--gpus", "--ulimit", "--pid", "--label"} {
		if !slices.Contains(res.UnsupportedFlags, expectedFlag) {
			t.Fatalf("expected %q in UnsupportedFlags (%v)", expectedFlag, res.UnsupportedFlags)
		}
	}
	if len(res.Warnings) < 4 {
		t.Fatalf("expected informative warnings for unsupported flags, got: %v", res.Warnings)
	}
	if !strings.Contains(res.ComposeYAML, "image: nginx:1.27") {
		t.Fatalf("expected ComposeYAML generated, got:\n%s", res.ComposeYAML)
	}

	// Shell injection / chaining rejection checks.
	malicious := []string{
		"docker run nginx; rm -rf /",
		"docker run nginx && id",
		"docker run nginx || cat /etc/passwd",
		"docker run nginx | grep foo",
		"docker run `whoami`",
		"docker run $(id)",
		`docker run -e A="$(whoami)" nginx`,
		"docker run nginx\nrm -rf /",
		"bash -c 'echo hi'",
	}
	for _, bad := range malicious {
		if _, err := eng.ParseDockerCLI(bad); err == nil {
			t.Fatalf("expected shell safety rejection for %q", bad)
		}
	}
}

func TestLifecycle_DeployActionLogsAndUninstallDataSafety(t *testing.T) {
	ctx := context.Background()
	t.Setenv("DOCKER_HOST", "unix:///tmp/nonexistent-ugos-lifecycle-test.sock")

	dataDir := t.TempDir()
	hostDataDir := filepath.Join(t.TempDir(), "appdata")
	if err := os.MkdirAll(hostDataDir, 0o755); err != nil {
		t.Fatalf("mkdir hostDataDir: %v", err)
	}
	sentinelFile := filepath.Join(hostDataDir, "config.db")
	if err := os.WriteFile(sentinelFile, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("write sentinel file: %v", err)
	}

	eng := NewEngine(dataDir)
	cfg := models.AppConfig{
		Name:          "vaultwarden",
		Title:         "Vaultwarden",
		ContainerName: "vaultwarden",
		Image:         "vaultwarden/server",
		Tag:           "latest",
		Volumes: []models.VolumeMapping{
			{HostPath: hostDataDir, ContainerPath: "/data"},
			{HostPath: "/var/run/docker.sock", ContainerPath: "/var/run/docker.sock"},
		},
	}

	installed, err := eng.DeployApp(ctx, cfg)
	if err != nil {
		t.Fatalf("DeployApp failed: %v", err)
	}
	if installed.Status != "simulated" {
		t.Fatalf("expected status=simulated, got %q", installed.Status)
	}
	if !slices.Contains(installed.DataPaths, hostDataDir) {
		t.Fatalf("expected DataPaths to contain %q, got %v", hostDataDir, installed.DataPaths)
	}
	if slices.Contains(installed.DataPaths, "/var/run/docker.sock") {
		t.Fatalf("docker.sock must never be added to DataPaths")
	}

	composePath := filepath.Join(dataDir, "deployments", installed.ID, "docker-compose.yml")
	if _, err := os.Stat(composePath); err != nil {
		t.Fatalf("expected compose file at %s: %v", composePath, err)
	}

	st, err := eng.ContainerAction(ctx, installed, "stop")
	if err != nil || st != "stopped" {
		t.Fatalf("stop action failed: status=%q err=%v", st, err)
	}
	st, err = eng.ContainerAction(ctx, installed, "start")
	if err != nil || st != "simulated" {
		t.Fatalf("start action failed: status=%q err=%v", st, err)
	}
	logs, err := eng.GetLogs(ctx, installed)
	if err != nil || !strings.Contains(logs, "simulation") {
		t.Fatalf("GetLogs unexpected: logs=%q err=%v", logs, err)
	}

	// Uninstall with deleteData=false MUST preserve hostDataDir and sentinelFile.
	if err := eng.UninstallApp(ctx, installed, false); err != nil {
		t.Fatalf("UninstallApp(deleteData=false) failed: %v", err)
	}
	if _, err := os.Stat(sentinelFile); err != nil {
		t.Fatalf("host data file was deleted when deleteData=false: %v", err)
	}
	if _, err := os.Stat(composePath); !os.IsNotExist(err) {
		t.Fatalf("expected deployment compose dir to be removed on uninstall")
	}

	// Uninstall with deleteData=true removes safe hostDataDir.
	if err := eng.UninstallApp(ctx, installed, true); err != nil {
		t.Fatalf("UninstallApp(deleteData=true) failed: %v", err)
	}
	if _, err := os.Stat(hostDataDir); !os.IsNotExist(err) {
		t.Fatalf("expected hostDataDir %s to be deleted when deleteData=true", hostDataDir)
	}

	// Safety guard: refuse unsafe system/root paths even if deleteData=true.
	unsafeApp := models.InstalledApp{
		ID: "unsafe-test",
		DataPaths: []string{
			"/",
			"/etc",
			"/var/run/docker.sock",
			"/volume1/docker",
			"/volume1/docker/ugos-community-store/database",
		},
	}
	if err := eng.UninstallApp(ctx, unsafeApp, true); err == nil {
		t.Fatalf("expected safety error when DataPaths contains protected/system paths")
	}

	// DeployComposeProject test with multi-service stack and restart/update actions.
	stackHostDir := filepath.Join(t.TempDir(), "stackdata")
	if err := os.MkdirAll(stackHostDir, 0o755); err != nil {
		t.Fatalf("mkdir stackHostDir: %v", err)
	}
	stackYAML := "services:\n  web:\n    image: nginx:alpine\n    ports:\n    - \"8088:80\"\n    volumes:\n    - " + stackHostDir + ":/usr/share/nginx/html\n    restart: always\n  redis:\n    image: redis:7\n"
	parsed, err := eng.ParseComposeYAML(stackYAML)
	if err != nil {
		t.Fatalf("ParseComposeYAML zero-indent seq failed: %v", err)
	}
	stackApp, err := eng.DeployComposeProject(ctx, "my-stack", stackYAML, parsed.Services)
	if err != nil {
		t.Fatalf("DeployComposeProject failed: %v", err)
	}
	if stackApp.Status != "simulated" || !strings.Contains(stackApp.Image, "(+1 services)") {
		t.Fatalf("unexpected stackApp: %+v", stackApp)
	}
	if !slices.Contains(stackApp.DataPaths, stackHostDir) {
		t.Fatalf("expected stack DataPaths to contain %q, got %v", stackHostDir, stackApp.DataPaths)
	}
	if st, err := eng.ContainerAction(ctx, stackApp, "restart"); err != nil || st != "simulated" {
		t.Fatalf("restart action failed: status=%q err=%v", st, err)
	}
	if st, err := eng.ContainerAction(ctx, stackApp, "update"); err != nil || st != "simulated" {
		t.Fatalf("update action failed: status=%q err=%v", st, err)
	}
	if _, err := eng.ContainerAction(ctx, stackApp, "invalid-op"); err == nil {
		t.Fatalf("expected error for invalid container action")
	}
}
