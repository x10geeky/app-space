package catalogs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"ugos-appstore/backend/internal/models"
)

type casaOSStorePayload struct {
	Apps      []casaOSAppItem `json:"apps"`
	List      []casaOSAppItem `json:"list"`
	Recommend []casaOSAppItem `json:"recommend"`
	Data      *struct {
		List      []casaOSAppItem `json:"list"`
		Recommend []casaOSAppItem `json:"recommend"`
	} `json:"data"`
}

type casaOSAppItem struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Title         json.RawMessage `json:"title"`
	Tagline       json.RawMessage `json:"tagline"`
	Description   json.RawMessage `json:"description"`
	Category      string          `json:"category"`
	Developer     string          `json:"developer"`
	Author        string          `json:"author"`
	Publisher     string          `json:"publisher"`
	Version       string          `json:"version"`
	Image         string          `json:"image"`
	Tag           string          `json:"tag"`
	Icon          string          `json:"icon"`
	IconURL       string          `json:"iconUrl"`
	PortMap       string          `json:"port_map"`
	WebUIPort     int             `json:"webUiPort"`
	Index         string          `json:"index"`
	WebUIPath     string          `json:"webUiPath"`
	NetworkMode   string          `json:"network_mode"`
	NetworkAlt    string          `json:"networkMode"`
	Architectures []string        `json:"architectures"`
	RestartPolicy string          `json:"restart_policy"`
	RestartAlt    string          `json:"restartPolicy"`
	Documentation string          `json:"documentation"`
	Tips          json.RawMessage `json:"tips"`
	Instructions  string          `json:"instructions"`
	Ports         []struct {
		HostPort      int    `json:"hostPort"`
		ContainerPort int    `json:"containerPort"`
		Host          string `json:"host"`
		Container     string `json:"container"`
		Protocol      string `json:"protocol"`
		Description   string `json:"description"`
		Desc          string `json:"desc"`
	} `json:"ports"`
	Volumes []struct {
		SharedFolder  string `json:"sharedFolder"`
		HostPath      string `json:"hostPath"`
		ContainerPath string `json:"containerPath"`
		Host          string `json:"host"`
		Container     string `json:"container"`
		ReadOnly      bool   `json:"readOnly"`
	} `json:"volumes"`
	Envs []struct {
		Key         string `json:"key"`
		Name        string `json:"name"`
		Value       string `json:"value"`
		Label       string `json:"label"`
		IsSecret    bool   `json:"isSecret"`
		Description string `json:"description"`
		Desc        string `json:"desc"`
	} `json:"envs"`
	Environment []models.EnvVar `json:"environment"`
}

func (m *Manager) fetchBigBear(ctx context.Context, src models.CatalogSource) ([]models.CatalogApp, []models.CatalogApp, error) {
	fallback := bigbearCuratedApps()
	if isBuiltinURL(src.URL) {
		return fallback, fallback, nil
	}

	raw, err := m.fetchURL(ctx, src.URL)
	if err != nil {
		return nil, fallback, err
	}

	apps, err := parseBigBearJSON(raw)
	if err != nil {
		return nil, fallback, fmt.Errorf("parse bigbear/casaos catalog: %w", err)
	}
	return apps, fallback, nil
}

func parseBigBearJSON(raw []byte) ([]models.CatalogApp, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("empty response body")
	}

	var items []casaOSAppItem
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return nil, fmt.Errorf("invalid CasaOS app array: %w", err)
		}
	} else {
		var payload casaOSStorePayload
		if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
			return nil, fmt.Errorf("invalid CasaOS catalog object: %w", err)
		}
		items = append(items, payload.Apps...)
		items = append(items, payload.List...)
		items = append(items, payload.Recommend...)
		if payload.Data != nil {
			items = append(items, payload.Data.List...)
			items = append(items, payload.Data.Recommend...)
		}
		if len(items) == 0 {
			return nil, errors.New("no apps found in BigBear/CasaOS catalog payload")
		}
	}

	apps := make([]models.CatalogApp, 0, len(items))
	seenNames := make(map[string]bool, len(items))
	for _, it := range items {
		title := extractLocalizedText(it.Title)
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = sanitizeSlug(title)
		}
		if name == "" {
			name = sanitizeSlug(it.ID)
		}
		if name == "" || strings.TrimSpace(it.Image) == "" {
			continue
		}
		if seenNames[strings.ToLower(name)] {
			continue
		}
		seenNames[strings.ToLower(name)] = true

		desc := firstNonEmpty(extractLocalizedText(it.Description), extractLocalizedText(it.Tagline))
		instructions := firstNonEmpty(it.Instructions, extractCasaOSTips(it.Tips))
		webPort := it.WebUIPort
		if webPort == 0 && it.PortMap != "" {
			if p, err := strconv.Atoi(strings.TrimSpace(it.PortMap)); err == nil && p > 0 {
				webPort = p
			}
		}

		ports := make([]models.PortMapping, 0, len(it.Ports))
		for _, p := range it.Ports {
			hp := p.HostPort
			if hp == 0 {
				hp = parsePortNumber(p.Host)
			}
			cp := p.ContainerPort
			proto := strings.ToLower(strings.TrimSpace(p.Protocol))
			if cp == 0 {
				cp, proto = parsePortAndProto(p.Container)
			}
			if cp == 0 {
				continue
			}
			if hp == 0 {
				hp = cp
			}
			if proto == "" {
				proto = "tcp"
			}
			ports = append(ports, models.PortMapping{
				HostPort:      hp,
				ContainerPort: cp,
				Protocol:      proto,
				Description:   firstNonEmpty(p.Description, p.Desc),
			})
		}

		vols := make([]models.VolumeMapping, 0, len(it.Volumes))
		for _, v := range it.Volumes {
			cp := firstNonEmpty(v.ContainerPath, v.Container)
			if cp == "" {
				continue
			}
			hp := firstNonEmpty(v.HostPath, v.Host)
			if hp == "" {
				hp = "/docker/" + sanitizeSlug(name) + cp
			}
			vols = append(vols, models.VolumeMapping{
				SharedFolder:  firstNonEmpty(v.SharedFolder, "docker"),
				HostPath:      hp,
				ContainerPath: cp,
				ReadOnly:      v.ReadOnly,
			})
		}

		envs := make([]models.EnvVar, 0, len(it.Envs)+len(it.Environment))
		if len(it.Environment) > 0 {
			envs = append(envs, it.Environment...)
		} else {
			for _, ev := range it.Envs {
				key := firstNonEmpty(ev.Key, ev.Name)
				if key == "" {
					continue
				}
				envs = append(envs, models.EnvVar{
					Key:         key,
					Value:       strings.TrimSpace(ev.Value),
					Label:       firstNonEmpty(ev.Label, key),
					IsSecret:    ev.IsSecret || isLikelySecretKey(key),
					Description: firstNonEmpty(ev.Description, ev.Desc),
				})
			}
		}

		apps = append(apps, models.CatalogApp{
			ID:            strings.TrimSpace(it.ID),
			Name:          name,
			Title:         title,
			Description:   desc,
			Category:      it.Category,
			Publisher:     firstNonEmpty(it.Publisher, it.Developer, it.Author, "BigBearCasaOS"),
			Version:       strings.TrimSpace(it.Version),
			Image:         strings.TrimSpace(it.Image),
			Tag:           strings.TrimSpace(it.Tag),
			IconURL:       firstNonEmpty(it.IconURL, it.Icon),
			WebUIPort:     webPort,
			WebUIPath:     firstNonEmpty(it.WebUIPath, it.Index),
			NetworkMode:   firstNonEmpty(it.NetworkAlt, it.NetworkMode, "bridge"),
			Architectures: it.Architectures,
			Ports:         ports,
			Volumes:       vols,
			Environment:   envs,
			RestartPolicy: firstNonEmpty(it.RestartAlt, it.RestartPolicy, "unless-stopped"),
			Documentation: strings.TrimSpace(it.Documentation),
			Instructions:  instructions,
		})
	}
	return apps, nil
}

func extractLocalizedText(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var str string
	if err := json.Unmarshal([]byte(trimmed), &str); err == nil {
		return strings.TrimSpace(str)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(trimmed), &m); err == nil {
		for _, k := range []string{"en_us", "en_US", "en", "default"} {
			if val := strings.TrimSpace(m[k]); val != "" {
				return val
			}
		}
		for _, val := range m {
			if strings.TrimSpace(val) != "" {
				return strings.TrimSpace(val)
			}
		}
	}
	return ""
}

func extractCasaOSTips(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var m struct {
		BeforeInstall json.RawMessage `json:"before_install"`
	}
	if err := json.Unmarshal([]byte(trimmed), &m); err == nil && len(m.BeforeInstall) > 0 {
		if txt := extractLocalizedText(m.BeforeInstall); txt != "" {
			return txt
		}
	}
	return extractLocalizedText(raw)
}

func bigbearCuratedApps() []models.CatalogApp {
	return []models.CatalogApp{
		{
			Name:          "immich",
			Title:         "Immich",
			Description:   "High-performance self-hosted photo and video management solution with mobile auto-backup, facial recognition, and smart search.",
			Category:      CategoryMedia,
			Publisher:     "BigBearCasaOS / Immich",
			Version:       "v1.126.1",
			Image:         "ghcr.io/immich-app/immich-server",
			Tag:           "release",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/immich.png",
			WebUIPort:     2283,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 2283, ContainerPort: 2283, Protocol: "tcp", Description: "Immich Web UI & mobile API"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "media", HostPath: "/media/immich/upload", ContainerPath: "/usr/src/app/upload", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
				{Key: "DB_HOSTNAME", Value: "immich-postgres", Label: "PostgreSQL Host"},
				{Key: "DB_USERNAME", Value: "postgres", Label: "Database User"},
				{Key: "DB_PASSWORD", Value: "", Label: "Database Password", IsSecret: true, Description: "PostgreSQL password for Immich storage"},
				{Key: "REDIS_HOSTNAME", Value: "immich-redis", Label: "Redis Host"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://immich.app/docs/overview/quick-start/",
			Instructions:  "Pair Immich Server with PostgreSQL (pgvecto-rs) and Redis, or import the official multi-container Immich Compose stack via Import Center.",
		},
		{
			Name:          "home-assistant",
			Title:         "Home Assistant",
			Description:   "Open-source home automation platform putting local control, privacy, Zigbee/Matter integrations, and smart routines first.",
			Category:      CategorySmartHome,
			Publisher:     "BigBearCasaOS / Home Assistant",
			Version:       "2025.2",
			Image:         "ghcr.io/home-assistant/home-assistant",
			Tag:           "stable",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/home-assistant.png",
			WebUIPort:     8123,
			WebUIPath:     "/",
			NetworkMode:   "host",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8123, ContainerPort: 8123, Protocol: "tcp", Description: "Home Assistant Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/home-assistant/config", ContainerPath: "/config", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://www.home-assistant.io/installation/linux#install-home-assistant-container",
			Instructions:  "Uses host network mode by default for mDNS/UPnP/Matter smart home device autodiscovery on your LAN.",
		},
		{
			Name:          "vaultwarden",
			Title:         "Vaultwarden",
			Description:   "Lightweight unofficial Bitwarden-compatible password manager server written in Rust for self-hosting encrypted vaults.",
			Category:      CategoryUtilities,
			Publisher:     "BigBearCasaOS / Vaultwarden",
			Version:       "1.33.2",
			Image:         "vaultwarden/server",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/vaultwarden.png",
			WebUIPort:     8222,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8222, ContainerPort: 80, Protocol: "tcp", Description: "Vaultwarden Web Vault"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/vaultwarden/data", ContainerPath: "/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "SIGNUPS_ALLOWED", Value: "true", Label: "Allow New Signups", Description: "Disable after creating your household accounts"},
				{Key: "ADMIN_TOKEN", Value: "", Label: "Admin Panel Token", IsSecret: true, Description: "Secret token protecting /admin"},
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://github.com/dani-garcia/vaultwarden/wiki",
			Instructions:  "Bitwarden browser extensions require HTTPS. Front Vaultwarden with Nginx Proxy Manager or Traefik using TLS.",
		},
		{
			Name:          "adguard-home",
			Title:         "AdGuard Home",
			Description:   "Network-wide DNS sinkhole blocking ads, trackers, and malicious domains across every device on your home network.",
			Category:      CategoryNetwork,
			Publisher:     "BigBearCasaOS / AdGuard",
			Version:       "v0.107.57",
			Image:         "adguard/adguardhome",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/adguard-home.png",
			WebUIPort:     3000,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 53, ContainerPort: 53, Protocol: "tcp", Description: "DNS over TCP"},
				{HostPort: 53, ContainerPort: 53, Protocol: "udp", Description: "DNS over UDP"},
				{HostPort: 3000, ContainerPort: 3000, Protocol: "tcp", Description: "Initial setup wizard"},
				{HostPort: 8083, ContainerPort: 80, Protocol: "tcp", Description: "Admin Dashboard after setup"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/adguardhome/work", ContainerPath: "/opt/adguardhome/work", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/adguardhome/conf", ContainerPath: "/opt/adguardhome/conf", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://github.com/AdguardTeam/AdGuardHome/wiki/Docker",
			Instructions:  "Visit port 3000 for first-time setup; afterwards access the dashboard on port 8083 and point your router DNS to this NAS.",
		},
		{
			Name:          "nginx-proxy-manager",
			Title:         "Nginx Proxy Manager",
			Description:   "Manage Nginx reverse proxy hosts and free Let's Encrypt SSL certificates through a clean, easy-to-use web interface.",
			Category:      CategoryNetwork,
			Publisher:     "BigBearCasaOS / JC21",
			Version:       "2.12.3",
			Image:         "jc21/nginx-proxy-manager",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/nginx-proxy-manager.png",
			WebUIPort:     81,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 80, ContainerPort: 80, Protocol: "tcp", Description: "Public HTTP traffic"},
				{HostPort: 81, ContainerPort: 81, Protocol: "tcp", Description: "Admin Web UI"},
				{HostPort: 443, ContainerPort: 443, Protocol: "tcp", Description: "Public HTTPS traffic"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/npm/data", ContainerPath: "/data", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/npm/letsencrypt", ContainerPath: "/etc/letsencrypt", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://nginxproxymanager.com/guide/",
			Instructions:  "Sign in at port 81 using default credentials (admin@example.com / changeme) and immediately update email and password.",
		},
		{
			Name:          "stirling-pdf",
			Title:         "Stirling PDF",
			Description:   "Locally hosted all-in-one PDF toolbox for merging, splitting, OCR, signing, rotating, and converting PDFs privately on your NAS.",
			Category:      CategoryProductivity,
			Publisher:     "BigBearCasaOS / Stirling",
			Version:       "0.41.0",
			Image:         "frooodle/s-pdf",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/stirling-pdf.png",
			WebUIPort:     8085,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8085, ContainerPort: 8080, Protocol: "tcp", Description: "Stirling PDF Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/stirling-pdf/tessdata", ContainerPath: "/usr/share/tessdata", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/stirling-pdf/configs", ContainerPath: "/configs", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "DOCKER_ENABLE_SECURITY", Value: "false", Label: "Enable Login Security"},
				{Key: "LANGS", Value: "en_GB", Label: "UI Locale"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.stirlingpdf.com/",
			Instructions:  "All PDF processing stays 100% local on your UGREEN NAS. Drop extra Tesseract language files into tessdata for multilingual OCR.",
		},
		{
			Name:          "open-webui",
			Title:         "Open WebUI",
			Description:   "Feature-rich, extensible self-hosted ChatGPT-style interface for Ollama and OpenAI-compatible local AI models with RAG support.",
			Category:      CategoryAIML,
			Publisher:     "BigBearCasaOS / Open WebUI",
			Version:       "v0.5.20",
			Image:         "ghcr.io/open-webui/open-webui",
			Tag:           "main",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/open-webui.png",
			WebUIPort:     3080,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3080, ContainerPort: 8080, Protocol: "tcp", Description: "Open WebUI HTTP interface"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/open-webui/data", ContainerPath: "/app/backend/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "OLLAMA_BASE_URL", Value: "http://host.docker.internal:11434", Label: "Ollama Endpoint", Description: "URL of your Ollama container or local LLM server"},
				{Key: "WEBUI_SECRET_KEY", Value: "", Label: "Session Secret Key", IsSecret: true, Description: "Optional random secret for session signing"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.openwebui.com/",
			Instructions:  "Install Ollama from Official Docker Images first, or configure OLLAMA_BASE_URL to point at an existing Ollama instance.",
		},
		{
			Name:          "uptime-kuma",
			Title:         "Uptime Kuma",
			Description:   "Self-hosted monitoring tool with status pages, HTTP/TCP/Docker container health checks, and instant webhook notifications.",
			Category:      CategoryUtilities,
			Publisher:     "BigBearCasaOS / Louis Lam",
			Version:       "1.23.16",
			Image:         "louislam/uptime-kuma",
			Tag:           "1",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/uptime-kuma.png",
			WebUIPort:     3001,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3001, ContainerPort: 3001, Protocol: "tcp", Description: "Uptime Kuma Dashboard"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/uptime-kuma/data", ContainerPath: "/app/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://github.com/louislam/uptime-kuma/wiki",
			Instructions:  "Open port 3001 to create your administrator account and add monitors for your NAS services.",
		},
		{
			Name:          "n8n",
			Title:         "n8n",
			Description:   "Fair-code workflow automation platform connecting APIs, webhooks, databases, and AI agents with a visual node editor.",
			Category:      CategoryDevelopment,
			Publisher:     "BigBearCasaOS / n8n",
			Version:       "1.80.3",
			Image:         "docker.n8n.io/n8nio/n8n",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/n8n.png",
			WebUIPort:     5678,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 5678, ContainerPort: 5678, Protocol: "tcp", Description: "n8n Workflow Editor"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/n8n/data", ContainerPath: "/home/node/.n8n", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "GENERIC_TIMEZONE", Value: "UTC", Label: "Workflow Timezone"},
				{Key: "N8N_ENCRYPTION_KEY", Value: "", Label: "Credential Encryption Key", IsSecret: true, Description: "Fixed secret key so saved credentials survive container recreation"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.n8n.io/hosting/installation/docker/",
			Instructions:  "Set N8N_ENCRYPTION_KEY before deploying so encrypted workflow credentials remain portable across updates.",
		},
		{
			Name:          "dify",
			Title:         "Dify",
			Description:   "Open-source LLM app development platform. Combines AI workflow, RAG pipeline, agent capabilities, and model management into visual canvases.",
			Category:      CategoryAIML,
			Publisher:     "LangGenius / Dify Community",
			Version:       "0.15.3",
			Image:         "langgenius/dify-api",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/dify.png",
			WebUIPort:     3000,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3000, ContainerPort: 80, Protocol: "tcp", Description: "Dify Web Portal"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/dify/storage", ContainerPath: "/app/api/storage", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "MODE", Value: "api", Label: "Service Mode"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.dify.ai/",
			Instructions:  "Visual orchestrator for creating AI chatbots, multi-agent workflows, and enterprise knowledge bases with full RAG support.",
		},
		{
			Name:          "anything-llm",
			Title:         "AnythingLLM",
			Description:   "All-in-one AI application that turns your documents, PDFs, links, or notes into a private chat context with zero configuration.",
			Category:      CategoryAIML,
			Publisher:     "Mintplex Labs / AnythingLLM",
			Version:       "1.7.4",
			Image:         "mintplexlabs/anything-llm",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/anything-llm.png",
			WebUIPort:     3002,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3002, ContainerPort: 3001, Protocol: "tcp", Description: "AnythingLLM Web Interface"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/anything-llm/storage", ContainerPath: "/app/server/storage", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "STORAGE_DIR", Value: "/app/server/storage", Label: "Storage Directory"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.anythingllm.com/",
			Instructions:  "Upload PDFs, docs, or web URLs to chat locally without sending data to external APIs. Connects to Ollama on port 11434.",
		},
		{
			Name:          "flowise",
			Title:         "Flowise",
			Description:   "Drag & drop visual UI to build customized LLM applications, autonomous agents, prompt chaining, and LangChain pipelines.",
			Category:      CategoryAIML,
			Publisher:     "FlowiseAI / Flowise",
			Version:       "2.2.6",
			Image:         "flowiseai/flowise",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/flowise.png",
			WebUIPort:     3003,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3003, ContainerPort: 3000, Protocol: "tcp", Description: "Flowise Canvas UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/flowise/data", ContainerPath: "/root/.flowise", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "PORT", Value: "3000", Label: "Internal Port"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.flowiseai.com/",
			Instructions:  "Create agentic workflows and custom chatbot endpoints visually with zero code. Can integrate local Ollama or OpenAI.",
		},
		{
			Name:          "librechat",
			Title:         "LibreChat",
			Description:   "Enhanced ChatGPT web clone supporting multiple AI providers (OpenAI, Anthropic, Gemini, Ollama), artifacts, plugins, and multi-user auth.",
			Category:      CategoryAIML,
			Publisher:     "danny-avila / LibreChat",
			Version:       "v0.7.7",
			Image:         "ghcr.io/danny-avila/librechat",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/librechat.png",
			WebUIPort:     3081,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3081, ContainerPort: 3080, Protocol: "tcp", Description: "LibreChat Portal"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/librechat/images", ContainerPath: "/app/client/public/images", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/librechat/data", ContainerPath: "/app/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "HOST", Value: "0.0.0.0", Label: "Host"},
				{Key: "PORT", Value: "3080", Label: "Port"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://www.librechat.ai/docs",
			Instructions:  "Feature-packed multi-model chat interface with Code Interpreter, DALL-E image generation, speech-to-text, and preset sharing.",
		},
		{
			Name:          "localai",
			Title:         "LocalAI",
			Description:   "Drop-in OpenAI-compatible API replacement for local CPU/GPU inferencing. Supports text generation, audio transcription, image generation, and embeddings.",
			Category:      CategoryAIML,
			Publisher:     "mudler / LocalAI",
			Version:       "v2.26.0",
			Image:         "localai/localai",
			Tag:           "latest-cpu",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/localai.png",
			WebUIPort:     8081,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64"},
			Ports: []models.PortMapping{
				{HostPort: 8081, ContainerPort: 8080, Protocol: "tcp", Description: "LocalAI API & Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/localai/models", ContainerPath: "/build/models", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "MODELS_PATH", Value: "/build/models", Label: "Models Path"},
				{Key: "DEBUG", Value: "false", Label: "Debug Logging"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://localai.io/basics/getting_started/",
			Instructions:  "Acts as an OpenAI replacement on port 8081. Drop GGUF models into /docker/localai/models to serve them locally.",
		},
		{
			Name:          "rakazo",
			Title:         "Rakazo",
			Description:   "Autonomous AI agent teammates platform. Gives AI agents persistent Docker desktop sandboxes to browse the web, write code, and execute workflows.",
			Category:      CategoryAIML,
			Publisher:     "elie222 / Rakazo",
			Version:       "latest",
			Image:         "ghcr.io/elie222/rakazo/web",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/botpress.png",
			WebUIPort:     5173,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64"},
			Ports: []models.PortMapping{
				{HostPort: 5173, ContainerPort: 5173, Protocol: "tcp", Description: "Rakazo Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/rakazo/data", ContainerPath: "/data", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/var/run/docker.sock", ContainerPath: "/var/run/docker.sock", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "SANDBOX_PROVIDER", Value: "docker", Label: "Sandbox Provider"},
				{Key: "DATA_DIR", Value: "/data", Label: "Data Directory"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://rakazo.com/docs",
			Instructions:  "Self-hosted persistent AI agents with computer-use sandboxes. Mounts docker.sock so the supervisor can spin up isolated bot desktop environments.",
		},
	}
}
