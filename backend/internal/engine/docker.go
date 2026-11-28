package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"ugos-appstore/backend/internal/models"
)

const (
	defaultDockerSocket = "/var/run/docker.sock"
	dockerProbeTimeout  = 2 * time.Second
)

// Engine manages Docker permission probes, Compose generation/parsing,
// Docker CLI import, and container/stack lifecycle operations.
type Engine struct {
	dataDir string
	mu      sync.Mutex
}

// NewEngine creates an Engine rooted at dataDir for deployment artifacts and simulated state.
func NewEngine(dataDir string) *Engine {
	return &Engine{
		dataDir: strings.TrimSpace(dataDir),
	}
}

// CheckPermissions probes the Docker Engine socket (/var/run/docker.sock or DOCKER_HOST)
// via HTTP-over-unix-socket GET /version. When inaccessible, it cleanly returns
// Accessible=false with Mode="simulation" and a clear diagnostic message.
func (e *Engine) CheckPermissions(ctx context.Context) models.DockerPermissionStatus {
	network, addr, displayPath, err := resolveDockerEndpoint()
	if err != nil {
		return models.DockerPermissionStatus{
			Accessible: false,
			SocketPath: displayPath,
			Mode:       "simulation",
			Message:    err.Error(),
		}
	}

	if network == "unix" {
		if _, statErr := os.Stat(addr); statErr != nil {
			return models.DockerPermissionStatus{
				Accessible: false,
				SocketPath: displayPath,
				Mode:       "simulation",
				Message:    formatSocketError(displayPath, statErr),
			}
		}
	}

	version, arch, probeErr := probeDockerVersion(ctx, network, addr)
	if probeErr != nil {
		return models.DockerPermissionStatus{
			Accessible: false,
			SocketPath: displayPath,
			Mode:       "simulation",
			Message:    formatSocketError(displayPath, probeErr),
		}
	}

	return models.DockerPermissionStatus{
		Accessible:    true,
		SocketPath:    displayPath,
		ServerVersion: version,
		Architecture:  arch,
		Mode:          "live",
		Message:       fmt.Sprintf("Connected to Docker Engine %s (%s) via %s", version, arch, displayPath),
	}
}

func resolveDockerEndpoint() (network, addr, displayPath string, err error) {
	raw := strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	if raw == "" {
		return "unix", defaultDockerSocket, defaultDockerSocket, nil
	}
	if strings.HasPrefix(raw, "unix://") {
		sock := strings.TrimPrefix(raw, "unix://")
		if sock == "" {
			return "", "", raw, fmt.Errorf("DOCKER_HOST unix:// socket path is empty; running in simulation mode")
		}
		return "unix", sock, sock, nil
	}
	if strings.HasPrefix(raw, "/") {
		return "unix", raw, raw, nil
	}
	if strings.HasPrefix(raw, "tcp://") {
		host := strings.TrimPrefix(raw, "tcp://")
		if host == "" {
			return "", "", raw, fmt.Errorf("DOCKER_HOST tcp:// endpoint is empty; running in simulation mode")
		}
		return "tcp", host, raw, nil
	}
	if strings.HasPrefix(raw, "http://") {
		host := strings.TrimSuffix(strings.TrimPrefix(raw, "http://"), "/")
		if host == "" {
			return "", "", raw, fmt.Errorf("DOCKER_HOST http:// endpoint is empty; running in simulation mode")
		}
		return "tcp", host, raw, nil
	}
	return "", "", raw, fmt.Errorf("unsupported DOCKER_HOST scheme %q; running in simulation mode", raw)
}

func probeDockerVersion(ctx context.Context, network, addr string) (string, string, error) {
	dialer := &net.Dialer{Timeout: dockerProbeTimeout}
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
			if network == "unix" {
				// Use DialTimeout semantics with context awareness for unix socket connections.
				if deadline, ok := dialCtx.Deadline(); ok {
					timeout := time.Until(deadline)
					if timeout <= 0 {
						timeout = dockerProbeTimeout
					}
					return net.DialTimeout("unix", addr, timeout)
				}
				return net.DialTimeout("unix", addr, dockerProbeTimeout)
			}
			return dialer.DialContext(dialCtx, network, addr)
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   dockerProbeTimeout,
	}

	reqCtx, cancel := context.WithTimeout(ctx, dockerProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://docker/version", nil)
	if err != nil {
		return "", "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("docker /version returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		Version      string `json:"Version"`
		Arch         string `json:"Arch"`
		Architecture string `json:"Architecture"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", "", fmt.Errorf("invalid docker /version response: %w", err)
	}
	if strings.TrimSpace(payload.Version) == "" {
		return "", "", errors.New("docker /version response did not include server Version")
	}

	arch := payload.Arch
	if arch == "" {
		arch = payload.Architecture
	}
	return payload.Version, arch, nil
}

func formatSocketError(socketPath string, err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Sprintf("Docker socket not found at %s. Running in simulation mode (dry-run).", socketPath)
	case errors.Is(err, os.ErrPermission):
		return fmt.Sprintf("Permission denied accessing Docker socket %s (%v). Running in simulation mode; grant Docker socket access in UGOS App Center.", socketPath, err)
	default:
		return fmt.Sprintf("Docker Engine unavailable at %s (%v). Running in simulation mode (dry-run).", socketPath, err)
	}
}
