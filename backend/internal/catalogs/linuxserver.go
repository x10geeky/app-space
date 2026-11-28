package catalogs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"ugos-appstore/backend/internal/models"
)

type lsioAPIResponse struct {
	Status string `json:"status"`
	Data   struct {
		Repositories struct {
			LinuxServer json.RawMessage `json:"linuxserver"`
		} `json:"repositories"`
	} `json:"data"`
}

type lsioImage struct {
	Name          string `json:"name"`
	GithubURL     string `json:"github_url"`
	ProjectURL    string `json:"project_url"`
	ProjectLogo   string `json:"project_logo"`
	Description   string `json:"description"`
	Version       string `json:"version"`
	Category      string `json:"category"`
	Stable        bool   `json:"stable"`
	Deprecated    bool   `json:"deprecated"`
	Architectures []struct {
		Arch string `json:"arch"`
		Tag  string `json:"tag"`
	} `json:"architectures"`
	Config *lsioConfig `json:"config"`
}

type lsioConfig struct {
	ApplicationSetup string `json:"application_setup"`
	Networking       string `json:"networking"`
	EnvVars          []struct {
		Name     string `json:"name"`
		Value    string `json:"value"`
		Desc     string `json:"desc"`
		Optional bool   `json:"optional"`
	} `json:"env_vars"`
	Volumes []struct {
		Path     string `json:"path"`
		HostPath string `json:"host_path"`
		Desc     string `json:"desc"`
		Optional bool   `json:"optional"`
	} `json:"volumes"`
	Ports []struct {
		External string `json:"external"`
		Internal string `json:"internal"`
		Desc     string `json:"desc"`
		Optional bool   `json:"optional"`
	} `json:"ports"`
}

func (m *Manager) fetchLinuxServer(ctx context.Context, src models.CatalogSource) ([]models.CatalogApp, []models.CatalogApp, error) {
	fallback := linuxserverCuratedApps()
	if isBuiltinURL(src.URL) {
		return fallback, fallback, nil
	}

	raw, err := m.fetchURL(ctx, src.URL)
	if err != nil {
		return nil, fallback, err
	}

	parsed, err := parseLinuxServerJSON(raw)
	if err != nil {
		return nil, fallback, fmt.Errorf("parse linuxserver catalog: %w", err)
	}

	merged := enrichLinuxServerApps(parsed, fallback, strings.TrimSpace(src.URL) == DefaultLinuxServerURL)
	return merged, fallback, nil
}

func parseLinuxServerJSON(raw []byte) ([]models.CatalogApp, error) {
	var resp lsioAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	repoRaw := strings.TrimSpace(string(resp.Data.Repositories.LinuxServer))
	if repoRaw == "" || repoRaw == "null" {
		return nil, errors.New("missing data.repositories.linuxserver in LinuxServer.io payload")
	}

	var images []lsioImage
	if strings.HasPrefix(repoRaw, "[") {
		if err := json.Unmarshal([]byte(repoRaw), &images); err != nil {
			return nil, fmt.Errorf("decode linuxserver image array: %w", err)
		}
	} else if strings.HasPrefix(repoRaw, "{") {
		var imgMap map[string]lsioImage
		if err := json.Unmarshal([]byte(repoRaw), &imgMap); err != nil {
			return nil, fmt.Errorf("decode linuxserver image map: %w", err)
		}
		for k, img := range imgMap {
			if strings.TrimSpace(img.Name) == "" {
				img.Name = k
			}
			images = append(images, img)
		}
		sort.Slice(images, func(i, j int) bool {
			return images[i].Name < images[j].Name
		})
	} else {
		return nil, errors.New("unexpected linuxserver repositories format")
	}

	apps := make([]models.CatalogApp, 0, len(images))
	for _, img := range images {
		if img.Deprecated || !img.Stable {
			continue
		}
		name := strings.TrimSpace(img.Name)
		if name == "" {
			continue
		}

		archs := make([]string, 0, len(img.Architectures))
		for _, a := range img.Architectures {
			if strings.TrimSpace(a.Arch) != "" {
				archs = append(archs, a.Arch)
			}
		}

		app := models.CatalogApp{
			Name:          name,
			Title:         humanizeName(name),
			Description:   strings.TrimSpace(img.Description),
			Category:      pickLSIOFirstCategory(img.Category),
			Publisher:     "LinuxServer.io",
			Version:       strings.TrimSpace(img.Version),
			Image:         "lscr.io/linuxserver/" + name,
			Tag:           "latest",
			IconURL:       strings.TrimSpace(img.ProjectLogo),
			NetworkMode:   "bridge",
			Architectures: normalizeArchitectures(archs),
			RestartPolicy: "unless-stopped",
			Documentation: firstNonEmpty(img.GithubURL, img.ProjectURL),
		}

		if img.Config != nil {
			if strings.EqualFold(strings.TrimSpace(img.Config.Networking), "host") {
				app.NetworkMode = "host"
			}
			if doc := strings.TrimSpace(img.Config.ApplicationSetup); doc != "" {
				app.Documentation = doc
			}

			for _, p := range img.Config.Ports {
				hostPort, _ := parsePortAndProto(p.External)
				containerPort, proto := parsePortAndProto(p.Internal)
				if containerPort == 0 {
					continue
				}
				if hostPort == 0 {
					hostPort = containerPort
				}
				app.Ports = append(app.Ports, models.PortMapping{
					HostPort:      hostPort,
					ContainerPort: containerPort,
					Protocol:      proto,
					Description:   strings.TrimSpace(p.Desc),
				})
				if app.WebUIPort == 0 && proto == "tcp" && !p.Optional {
					app.WebUIPort = hostPort
					app.WebUIPath = "/"
				}
			}

			for _, v := range img.Config.Volumes {
				cp := strings.TrimSpace(v.Path)
				if cp == "" {
					continue
				}
				hp := "/docker/" + sanitizeSlug(name) + cp
				app.Volumes = append(app.Volumes, models.VolumeMapping{
					SharedFolder:  "docker",
					HostPath:      hp,
					ContainerPath: cp,
					ReadOnly:      false,
				})
			}

			for _, ev := range img.Config.EnvVars {
				key := strings.TrimSpace(ev.Name)
				if key == "" {
					continue
				}
				app.Environment = append(app.Environment, models.EnvVar{
					Key:         key,
					Value:       strings.TrimSpace(ev.Value),
					Label:       key,
					IsSecret:    isLikelySecretKey(key),
					Description: strings.TrimSpace(ev.Desc),
				})
			}
		}

		apps = append(apps, app)
	}
	return apps, nil
}

func enrichLinuxServerApps(live []models.CatalogApp, curated []models.CatalogApp, includeMissingCurated bool) []models.CatalogApp {
	curatedByName := make(map[string]models.CatalogApp, len(curated))
	for _, c := range curated {
		curatedByName[strings.ToLower(c.Name)] = c
	}

	var featured []models.CatalogApp
	var extras []models.CatalogApp
	seen := make(map[string]bool, len(live))

	for _, app := range live {
		key := strings.ToLower(app.Name)
		seen[key] = true
		if c, ok := curatedByName[key]; ok {
			merged := c
			if app.Version != "" {
				merged.Version = app.Version
			}
			if app.Description != "" && len(app.Description) > len(merged.Description) {
				merged.Description = app.Description
			}
			if app.IconURL != "" {
				merged.IconURL = app.IconURL
			}
			if len(app.Architectures) > 0 {
				merged.Architectures = app.Architectures
			}
			featured = append(featured, merged)
		} else {
			extras = append(extras, app)
		}
	}

	if includeMissingCurated {
		for _, c := range curated {
			if !seen[strings.ToLower(c.Name)] {
				featured = append(featured, c)
			}
		}
	}

	sort.Slice(extras, func(i, j int) bool {
		return strings.ToLower(extras[i].Name) < strings.ToLower(extras[j].Name)
	})
	return append(featured, extras...)
}

func pickLSIOFirstCategory(raw string) string {
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			return NormalizeCategory(p)
		}
	}
	return CategoryUtilities
}

func isLikelySecretKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, marker := range []string{"PASSWORD", "PASSWD", "SECRET", "TOKEN", "API_KEY", "APIKEY", "PRIVATE_KEY"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func linuxserverCuratedApps() []models.CatalogApp {
	stdEnv := []models.EnvVar{
		{Key: "PUID", Value: "1000", Label: "User ID (PUID)", Description: "NAS user UID for file ownership"},
		{Key: "PGID", Value: "1000", Label: "Group ID (PGID)", Description: "NAS group GID for file ownership"},
		{Key: "TZ", Value: "UTC", Label: "Timezone", Description: "Container timezone (e.g. Asia/Bangkok, America/New_York)"},
	}

	cloneEnv := func(extra ...models.EnvVar) []models.EnvVar {
		out := make([]models.EnvVar, 0, len(stdEnv)+len(extra))
		out = append(out, stdEnv...)
		out = append(out, extra...)
		return out
	}

	return []models.CatalogApp{
		{
			Name:          "jellyfin",
			Title:         "Jellyfin",
			Description:   "Free Software Media System that puts you in control of managing and streaming your movies, TV shows, and music without subscriptions.",
			Category:      CategoryMedia,
			Publisher:     "LinuxServer.io",
			Version:       "10.10.6",
			Image:         "lscr.io/linuxserver/jellyfin",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png",
			WebUIPort:     8096,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8096, ContainerPort: 8096, Protocol: "tcp", Description: "HTTP Web UI"},
				{HostPort: 8920, ContainerPort: 8920, Protocol: "tcp", Description: "HTTPS Web UI (optional)"},
				{HostPort: 7359, ContainerPort: 7359, Protocol: "udp", Description: "Local network service discovery"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/jellyfin/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "media", HostPath: "/media/tvshows", ContainerPath: "/data/tvshows", ReadOnly: false},
				{SharedFolder: "media", HostPath: "/media/movies", ContainerPath: "/data/movies", ReadOnly: false},
			},
			Environment:   cloneEnv(),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-jellyfin/",
			Instructions:  "Map your NAS media shared folders to /data/movies and /data/tvshows, then open port 8096 to complete the initial setup wizard.",
		},
		{
			Name:          "plex",
			Title:         "Plex Media Server",
			Description:   "Organizes your personal video, music, and photo collections and streams them to all your devices with rich metadata.",
			Category:      CategoryMedia,
			Publisher:     "LinuxServer.io",
			Version:       "1.41.4",
			Image:         "lscr.io/linuxserver/plex",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/plex.png",
			WebUIPort:     32400,
			WebUIPath:     "/web",
			NetworkMode:   "host",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 32400, ContainerPort: 32400, Protocol: "tcp", Description: "Plex Web UI & streaming"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/plex/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "media", HostPath: "/media/tvshows", ContainerPath: "/tv", ReadOnly: false},
				{SharedFolder: "media", HostPath: "/media/movies", ContainerPath: "/movies", ReadOnly: false},
			},
			Environment: cloneEnv(
				models.EnvVar{Key: "VERSION", Value: "docker", Label: "Plex Update Channel", Description: "Use 'docker' to manage updates via container image tags"},
				models.EnvVar{Key: "PLEX_CLAIM", Value: "", Label: "Plex Claim Token", IsSecret: true, Description: "Optional claim token from https://plex.tv/claim"},
			),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-plex/",
			Instructions:  "Host networking is recommended for local DLNA/GDM discovery. Open http://<NAS-IP>:32400/web to claim your server.",
		},
		{
			Name:          "qbittorrent",
			Title:         "qBittorrent",
			Description:   "Feature-rich, lightweight BitTorrent client with a modern web interface, RSS automation, and sequential downloading.",
			Category:      CategoryDownload,
			Publisher:     "LinuxServer.io",
			Version:       "5.0.4",
			Image:         "lscr.io/linuxserver/qbittorrent",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/qbittorrent.png",
			WebUIPort:     8080,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8080, ContainerPort: 8080, Protocol: "tcp", Description: "Web UI"},
				{HostPort: 6881, ContainerPort: 6881, Protocol: "tcp", Description: "BitTorrent incoming TCP"},
				{HostPort: 6881, ContainerPort: 6881, Protocol: "udp", Description: "BitTorrent incoming UDP"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/qbittorrent/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "downloads", HostPath: "/downloads", ContainerPath: "/downloads", ReadOnly: false},
			},
			Environment: cloneEnv(
				models.EnvVar{Key: "WEBUI_PORT", Value: "8080", Label: "Web UI Port", Description: "Must match the container Web UI port"},
			),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-qbittorrent/",
			Instructions:  "On first boot, check container logs for the generated temporary Web UI password and change it in Settings -> Web UI.",
		},
		{
			Name:          "sonarr",
			Title:         "Sonarr",
			Description:   "Smart PVR for newsgroup and BitTorrent users that monitors RSS feeds for new TV episodes and organizes your library.",
			Category:      CategoryDownload,
			Publisher:     "LinuxServer.io",
			Version:       "4.0.13",
			Image:         "lscr.io/linuxserver/sonarr",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/sonarr.png",
			WebUIPort:     8989,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8989, ContainerPort: 8989, Protocol: "tcp", Description: "Sonarr Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/sonarr/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "media", HostPath: "/media/tvshows", ContainerPath: "/tv", ReadOnly: false},
				{SharedFolder: "downloads", HostPath: "/downloads", ContainerPath: "/downloads", ReadOnly: false},
			},
			Environment:   cloneEnv(),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-sonarr/",
			Instructions:  "Ensure /downloads matches the download path used by your download client for instant hardlinks.",
		},
		{
			Name:          "radarr",
			Title:         "Radarr",
			Description:   "Automated movie collection manager that tracks upcoming releases, upgrades quality automatically, and renames files cleanly.",
			Category:      CategoryDownload,
			Publisher:     "LinuxServer.io",
			Version:       "5.20.2",
			Image:         "lscr.io/linuxserver/radarr",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/radarr.png",
			WebUIPort:     7878,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 7878, ContainerPort: 7878, Protocol: "tcp", Description: "Radarr Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/radarr/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "media", HostPath: "/media/movies", ContainerPath: "/movies", ReadOnly: false},
				{SharedFolder: "downloads", HostPath: "/downloads", ContainerPath: "/downloads", ReadOnly: false},
			},
			Environment:   cloneEnv(),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-radarr/",
			Instructions:  "Configure indexers and connect qBittorrent in Settings -> Download Clients at port 7878.",
		},
		{
			Name:          "syncthing",
			Title:         "Syncthing",
			Description:   "Continuous peer-to-peer file synchronization between your UGREEN NAS, laptops, and mobile devices with end-to-end encryption.",
			Category:      CategoryProductivity,
			Publisher:     "LinuxServer.io",
			Version:       "1.29.2",
			Image:         "lscr.io/linuxserver/syncthing",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/syncthing.png",
			WebUIPort:     8384,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8384, ContainerPort: 8384, Protocol: "tcp", Description: "Web GUI"},
				{HostPort: 22000, ContainerPort: 22000, Protocol: "tcp", Description: "Sync protocol TCP"},
				{HostPort: 22000, ContainerPort: 22000, Protocol: "udp", Description: "Sync protocol QUIC/UDP"},
				{HostPort: 21027, ContainerPort: 21027, Protocol: "udp", Description: "Local discovery broadcast"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/syncthing/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/syncthing/data", ContainerPath: "/data1", ReadOnly: false},
			},
			Environment:   cloneEnv(),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-syncthing/",
			Instructions:  "Open the Web UI at port 8384 and set a GUI username & password immediately under Actions -> Settings -> GUI.",
		},
		{
			Name:          "paperless-ngx",
			Title:         "Paperless-ngx",
			Description:   "Community-supported supercharged document management system with full-text OCR, tagging, workflows, and archive PDF generation.",
			Category:      CategoryProductivity,
			Publisher:     "Paperless-ngx / Community",
			Version:       "2.14.7",
			Image:         "ghcr.io/paperless-ngx/paperless-ngx",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/paperless-ngx.png",
			WebUIPort:     8000,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8000, ContainerPort: 8000, Protocol: "tcp", Description: "Paperless Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/paperless/data", ContainerPath: "/usr/src/paperless/data", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/paperless/media", ContainerPath: "/usr/src/paperless/media", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/paperless/consume", ContainerPath: "/usr/src/paperless/consume", ReadOnly: false},
			},
			Environment: cloneEnv(
				models.EnvVar{Key: "PAPERLESS_TIME_ZONE", Value: "UTC", Label: "Paperless Timezone"},
				models.EnvVar{Key: "PAPERLESS_OCR_LANGUAGE", Value: "eng", Label: "OCR Language", Description: "Tesseract OCR language pack (e.g. eng, deu, chi_sim)"},
				models.EnvVar{Key: "PAPERLESS_ADMIN_USER", Value: "admin", Label: "Initial Admin Username"},
				models.EnvVar{Key: "PAPERLESS_ADMIN_PASSWORD", Value: "", Label: "Initial Admin Password", IsSecret: true, Description: "Password for the initial admin user"},
			),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.paperless-ngx.com/",
			Instructions:  "Drop scanned PDFs or images into your mapped consume shared folder for automatic OCR indexing.",
		},
		{
			Name:          "wireguard",
			Title:         "WireGuard",
			Description:   "Extremely simple yet fast and modern VPN utilizing state-of-the-art cryptography to securely access your home NAS remotely.",
			Category:      CategoryNetwork,
			Publisher:     "LinuxServer.io",
			Version:       "1.0.20210914",
			Image:         "lscr.io/linuxserver/wireguard",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/wireguard.png",
			WebUIPort:     0,
			WebUIPath:     "",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 51820, ContainerPort: 51820, Protocol: "udp", Description: "WireGuard VPN UDP port"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/wireguard/config", ContainerPath: "/config", ReadOnly: false},
			},
			Environment: cloneEnv(
				models.EnvVar{Key: "SERVERURL", Value: "auto", Label: "Public Server URL/IP", Description: "External hostname or 'auto'"},
				models.EnvVar{Key: "SERVERPORT", Value: "51820", Label: "External UDP Port"},
				models.EnvVar{Key: "PEERS", Value: "2", Label: "Number of Client Peers"},
				models.EnvVar{Key: "PEERDNS", Value: "auto", Label: "Peer DNS Server"},
			),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-wireguard/",
			Instructions:  "Add NET_ADMIN capability in Advanced settings (Step 5) and forward UDP port 51820 on your router. Client QR codes are saved under /config/peer*.",
		},
		{
			Name:          "code-server",
			Title:         "Code Server",
			Description:   "Run VS Code directly on your UGREEN NAS and access your development workspace securely from any browser.",
			Category:      CategoryDevelopment,
			Publisher:     "LinuxServer.io",
			Version:       "4.98.0",
			Image:         "lscr.io/linuxserver/code-server",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/vscode.png",
			WebUIPort:     8443,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8443, ContainerPort: 8443, Protocol: "tcp", Description: "Code Server Web IDE"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/code-server/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/code-server/workspace", ContainerPath: "/config/workspace", ReadOnly: false},
			},
			Environment: cloneEnv(
				models.EnvVar{Key: "PASSWORD", Value: "", Label: "Web IDE Password", IsSecret: true, Description: "Password to protect browser access"},
				models.EnvVar{Key: "SUDO_PASSWORD", Value: "", Label: "Sudo Password", IsSecret: true, Description: "Optional sudo password inside container"},
			),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-code-server/",
			Instructions:  "Set a strong PASSWORD in Step 4 before exposing Code Server on your LAN or reverse proxy.",
		},
		{
			Name:          "duplicati",
			Title:         "Duplicati",
			Description:   "Encrypted incremental backup client storing compressed backups locally or to S3, Backblaze B2, WebDAV, and cloud targets.",
			Category:      CategoryUtilities,
			Publisher:     "LinuxServer.io",
			Version:       "2.1.0",
			Image:         "lscr.io/linuxserver/duplicati",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/duplicati.png",
			WebUIPort:     8200,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8200, ContainerPort: 8200, Protocol: "tcp", Description: "Duplicati Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/duplicati/config", ContainerPath: "/config", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/duplicati/backups", ContainerPath: "/backups", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker", ContainerPath: "/source", ReadOnly: true},
			},
			Environment:   cloneEnv(),
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.linuxserver.io/images/docker-duplicati/",
			Instructions:  "Mount shared folders you want to back up under /source (read-only recommended) and store local archives under /backups.",
		},
	}
}
