package catalogs

import (
	"context"

	"ugos-appstore/backend/internal/models"
)

func (m *Manager) fetchOfficial(ctx context.Context, src models.CatalogSource) ([]models.CatalogApp, []models.CatalogApp, error) {
	curated := officialCuratedApps()
	if isBuiltinURL(src.URL) {
		return curated, curated, nil
	}

	// If a custom JSON feed URL is explicitly configured on an official source, fetch and parse it.
	apps, err := m.fetchCustom(ctx, src)
	if err != nil {
		return nil, curated, err
	}
	return apps, curated, nil
}

func officialCuratedApps() []models.CatalogApp {
	return []models.CatalogApp{
		{
			Name:          "postgres",
			Title:         "PostgreSQL",
			Description:   "Advanced open-source object-relational database system trusted for production self-hosted applications like Immich, Gitea, and Nextcloud.",
			Category:      CategoryDatabase,
			Publisher:     "Docker Official Images",
			Version:       "16-alpine",
			Image:         "postgres",
			Tag:           "16-alpine",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/postgres.png",
			WebUIPort:     0,
			WebUIPath:     "",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 5432, ContainerPort: 5432, Protocol: "tcp", Description: "PostgreSQL wire protocol"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/postgres/data", ContainerPath: "/var/lib/postgresql/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "POSTGRES_USER", Value: "postgres", Label: "Superuser Name"},
				{Key: "POSTGRES_PASSWORD", Value: "", Label: "Superuser Password", IsSecret: true, Description: "Required database password"},
				{Key: "POSTGRES_DB", Value: "appdb", Label: "Initial Database"},
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://hub.docker.com/_/postgres",
			Instructions:  "Set a strong POSTGRES_PASSWORD before starting. Keep port 5432 restricted to your LAN or internal Docker network.",
		},
		{
			Name:          "redis",
			Title:         "Redis",
			Description:   "Ultra-fast in-memory key-value data store used as a cache, session store, and message broker for modern NAS applications.",
			Category:      CategoryDatabase,
			Publisher:     "Docker Official Images",
			Version:       "7-alpine",
			Image:         "redis",
			Tag:           "7-alpine",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/redis.png",
			WebUIPort:     0,
			WebUIPath:     "",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 6379, ContainerPort: 6379, Protocol: "tcp", Description: "Redis TCP port"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/redis/data", ContainerPath: "/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://hub.docker.com/_/redis",
			Instructions:  "Append --requirepass in Advanced Command if exposing Redis across your LAN.",
		},
		{
			Name:          "mariadb",
			Title:         "MariaDB",
			Description:   "High-performance open-source relational database compatible with MySQL workloads and popular self-hosted web apps.",
			Category:      CategoryDatabase,
			Publisher:     "Docker Official Images",
			Version:       "11",
			Image:         "mariadb",
			Tag:           "11",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/mariadb.png",
			WebUIPort:     0,
			WebUIPath:     "",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3306, ContainerPort: 3306, Protocol: "tcp", Description: "MariaDB/MySQL TCP port"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/mariadb/data", ContainerPath: "/var/lib/mysql", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "MARIADB_ROOT_PASSWORD", Value: "", Label: "Root Password", IsSecret: true, Description: "Required MariaDB root password"},
				{Key: "MARIADB_DATABASE", Value: "appdb", Label: "Initial Database"},
				{Key: "MARIADB_USER", Value: "appuser", Label: "Application User"},
				{Key: "MARIADB_PASSWORD", Value: "", Label: "Application Password", IsSecret: true},
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://hub.docker.com/_/mariadb",
			Instructions:  "Provide MARIADB_ROOT_PASSWORD before launching so initial database bootstrap succeeds cleanly.",
		},
		{
			Name:          "gitea",
			Title:         "Gitea",
			Description:   "Painless self-hosted all-in-one Git service with repositories, pull requests, issue tracking, container registry, and CI Actions.",
			Category:      CategoryDevelopment,
			Publisher:     "Gitea Official",
			Version:       "1.23.4",
			Image:         "gitea/gitea",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/gitea.png",
			WebUIPort:     3000,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 3000, ContainerPort: 3000, Protocol: "tcp", Description: "Gitea Web UI & HTTP Git"},
				{HostPort: 2222, ContainerPort: 22, Protocol: "tcp", Description: "Git SSH port"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/gitea/data", ContainerPath: "/data", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "USER_UID", Value: "1000", Label: "User UID"},
				{Key: "USER_GID", Value: "1000", Label: "User GID"},
				{Key: "GITEA__server__SSH_PORT", Value: "2222", Label: "Advertised SSH Port"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.gitea.com/installation/install-with-docker",
			Instructions:  "Open port 3000 to complete the web installation wizard (SQLite works out of the box or connect PostgreSQL).",
		},
		{
			Name:          "ollama",
			Title:         "Ollama",
			Description:   "Run Llama, Qwen, Gemma, Mistral, and DeepSeek models locally on your NAS via a clean REST API.",
			Category:      CategoryAIML,
			Publisher:     "Ollama Official",
			Version:       "0.5.12",
			Image:         "ollama/ollama",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/ollama.png",
			WebUIPort:     11434,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 11434, ContainerPort: 11434, Protocol: "tcp", Description: "Ollama API endpoint"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/ollama/models", ContainerPath: "/root/.ollama", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "OLLAMA_HOST", Value: "0.0.0.0:11434", Label: "Listen Address"},
				{Key: "OLLAMA_KEEP_ALIVE", Value: "5m", Label: "Model Keep-Alive"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://hub.docker.com/r/ollama/ollama",
			Instructions:  "Ensure sufficient RAM/storage on your UGREEN NAS for LLM weights, and connect Open WebUI to port 11434.",
		},
		{
			Name:          "memos",
			Title:         "Memos",
			Description:   "Privacy-first, lightweight self-hosted note-taking and knowledge capture hub with Markdown support and timeline search.",
			Category:      CategoryProductivity,
			Publisher:     "UseMemos Official",
			Version:       "0.24.0",
			Image:         "neosmemo/memos",
			Tag:           "stable",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/memos.png",
			WebUIPort:     5230,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 5230, ContainerPort: 5230, Protocol: "tcp", Description: "Memos Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/memos/data", ContainerPath: "/var/opt/memos", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://www.usememos.com/docs/install/container-install",
			Instructions:  "Open port 5230 to create your personal owner account; all notes and attachments persist in /var/opt/memos.",
		},
		{
			Name:          "pihole",
			Title:         "Pi-hole",
			Description:   "Network-wide DNS sinkhole and DHCP dashboard protecting your entire LAN from unwanted ads and telemetry domains.",
			Category:      CategoryNetwork,
			Publisher:     "Pi-hole Official",
			Version:       "2025.02.0",
			Image:         "pihole/pihole",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/pi-hole.png",
			WebUIPort:     8053,
			WebUIPath:     "/admin",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 53, ContainerPort: 53, Protocol: "tcp", Description: "DNS over TCP"},
				{HostPort: 53, ContainerPort: 53, Protocol: "udp", Description: "DNS over UDP"},
				{HostPort: 8053, ContainerPort: 80, Protocol: "tcp", Description: "Pi-hole Admin Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/pihole/etc-pihole", ContainerPath: "/etc/pihole", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/pihole/etc-dnsmasq.d", ContainerPath: "/etc/dnsmasq.d", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
				{Key: "FTLCONF_webserver_api_password", Value: "", Label: "Admin Password", IsSecret: true, Description: "Password for the Pi-hole web console"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.pi-hole.net/docker/",
			Instructions:  "Avoid port 53 conflicts with other local DNS servers (such as AdGuard Home). Access the dashboard at /admin on port 8053.",
		},
		{
			Name:          "portainer",
			Title:         "Portainer CE",
			Description:   "Universal container management UI for inspecting Docker containers, volumes, networks, images, and stacks on your NAS.",
			Category:      CategoryUtilities,
			Publisher:     "Portainer Official",
			Version:       "2.27.1",
			Image:         "portainer/portainer-ce",
			Tag:           "latest",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/portainer.png",
			WebUIPort:     9443,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 9443, ContainerPort: 9443, Protocol: "tcp", Description: "Portainer HTTPS Web UI"},
				{HostPort: 8000, ContainerPort: 8000, Protocol: "tcp", Description: "Edge agent tunnel (optional)"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/portainer/data", ContainerPath: "/data", ReadOnly: false},
				{HostPath: "/var/run/docker.sock", ContainerPath: "/var/run/docker.sock", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://docs.portainer.io/start/install-ce/server/docker/linux",
			Instructions:  "Requires Docker socket access (/var/run/docker.sock). Complete initial admin account creation within 5 minutes of startup at https://<NAS-IP>:9443.",
		},
		{
			Name:          "traefik",
			Title:         "Traefik",
			Description:   "Modern cloud-native reverse proxy and load balancer with automatic Docker service discovery and Let's Encrypt HTTPS.",
			Category:      CategoryNetwork,
			Publisher:     "Docker Official Images",
			Version:       "v3.3",
			Image:         "traefik",
			Tag:           "v3.3",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/traefik.png",
			WebUIPort:     8082,
			WebUIPath:     "/dashboard/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 80, ContainerPort: 80, Protocol: "tcp", Description: "HTTP entrypoint"},
				{HostPort: 443, ContainerPort: 443, Protocol: "tcp", Description: "HTTPS entrypoint"},
				{HostPort: 8082, ContainerPort: 8080, Protocol: "tcp", Description: "Traefik Dashboard"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/traefik/config", ContainerPath: "/etc/traefik", ReadOnly: false},
				{HostPath: "/var/run/docker.sock", ContainerPath: "/var/run/docker.sock", ReadOnly: true},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://doc.traefik.io/traefik/getting-started/quick-start/",
			Instructions:  "Place traefik.yml inside your mapped /etc/traefik directory. Docker socket is mounted read-only for label discovery.",
		},
		{
			Name:          "nextcloud",
			Title:         "Nextcloud",
			Description:   "Self-hosted content collaboration platform offering private cloud files, calendar, contacts, photos, and document editing.",
			Category:      CategoryProductivity,
			Publisher:     "Docker Official Images",
			Version:       "30-apache",
			Image:         "nextcloud",
			Tag:           "stable",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/nextcloud.png",
			WebUIPort:     8088,
			WebUIPath:     "/",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 8088, ContainerPort: 80, Protocol: "tcp", Description: "Nextcloud Web UI"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/nextcloud/html", ContainerPath: "/var/www/html", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "NEXTCLOUD_ADMIN_USER", Value: "admin", Label: "Admin Username"},
				{Key: "NEXTCLOUD_ADMIN_PASSWORD", Value: "", Label: "Admin Password", IsSecret: true, Description: "Initial Nextcloud administrator password"},
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://hub.docker.com/_/nextcloud",
			Instructions:  "Works immediately with built-in SQLite for personal use, or point it to PostgreSQL/MariaDB during setup for multi-user households.",
		},
		{
			Name:          "mosquitto",
			Title:         "Eclipse Mosquitto",
			Description:   "Lightweight open-source MQTT message broker ideal for Home Assistant, Zigbee2MQTT, ESPHome, and local IoT sensors.",
			Category:      CategorySmartHome,
			Publisher:     "Docker Official Images",
			Version:       "2.0",
			Image:         "eclipse-mosquitto",
			Tag:           "2",
			IconURL:       "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/mosquitto.png",
			WebUIPort:     0,
			WebUIPath:     "",
			NetworkMode:   "bridge",
			Architectures: []string{"amd64", "arm64"},
			Ports: []models.PortMapping{
				{HostPort: 1883, ContainerPort: 1883, Protocol: "tcp", Description: "MQTT broker TCP port"},
				{HostPort: 9001, ContainerPort: 9001, Protocol: "tcp", Description: "MQTT over WebSockets"},
			},
			Volumes: []models.VolumeMapping{
				{SharedFolder: "docker", HostPath: "/docker/mosquitto/config", ContainerPath: "/mosquitto/config", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/mosquitto/data", ContainerPath: "/mosquitto/data", ReadOnly: false},
				{SharedFolder: "docker", HostPath: "/docker/mosquitto/log", ContainerPath: "/mosquitto/log", ReadOnly: false},
			},
			Environment: []models.EnvVar{
				{Key: "TZ", Value: "UTC", Label: "Timezone"},
			},
			RestartPolicy: "unless-stopped",
			Documentation: "https://hub.docker.com/_/eclipse-mosquitto",
			Instructions:  "Create mosquitto.conf inside your mapped /mosquitto/config folder (enable listener 1883 and password_file for LAN authentication).",
		},
	}
}
