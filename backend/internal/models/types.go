package models

// PortMapping defines a host-to-container port forwarding rule.
type PortMapping struct {
	HostPort      int    `json:"hostPort"`
	ContainerPort int    `json:"containerPort"`
	Protocol      string `json:"protocol"`
	Description   string `json:"description,omitempty"`
}

// VolumeMapping defines a bind mount between a UGOS shared folder host path and a container path.
type VolumeMapping struct {
	SharedFolder  string `json:"sharedFolder,omitempty"`
	HostPath      string `json:"hostPath"`
	ContainerPath string `json:"containerPath"`
	ReadOnly      bool   `json:"readOnly"`
	Chown         string `json:"chown,omitempty"`
}

// EnvVar defines a container environment variable with optional UI metadata.
type EnvVar struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Label       string `json:"label,omitempty"`
	IsSecret    bool   `json:"isSecret,omitempty"`
	Description string `json:"description,omitempty"`
}

// CatalogSource represents an app repository source configured in the store.
type CatalogSource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	AdapterType string `json:"adapterType"`
	Enabled     bool   `json:"enabled"`
	Status      string `json:"status"`
	LastError   string `json:"lastError,omitempty"`
	AppCount    int    `json:"appCount"`
	UpdatedAt   string `json:"updatedAt"`
}

// CatalogApp represents a normalized application entry from a catalog repository.
type CatalogApp struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Title          string          `json:"title"`
	Description    string          `json:"description"`
	Category       string          `json:"category"`
	Publisher      string          `json:"publisher"`
	RepositoryID   string          `json:"repositoryId"`
	RepositoryName string          `json:"repositoryName"`
	Version        string          `json:"version"`
	Image          string          `json:"image"`
	Tag            string          `json:"tag"`
	IconURL        string          `json:"iconUrl"`
	WebUIPort      int             `json:"webUiPort"`
	WebUIPath      string          `json:"webUiPath"`
	NetworkMode    string          `json:"networkMode"`
	Architectures  []string        `json:"architectures"`
	Ports          []PortMapping   `json:"ports"`
	Volumes        []VolumeMapping `json:"volumes"`
	Environment    []EnvVar        `json:"environment"`
	RestartPolicy  string          `json:"restartPolicy"`
	ShmSize        string          `json:"shmSize,omitempty"`
	SecurityOpt    []string        `json:"securityOpt,omitempty"`
	Documentation  string          `json:"documentation"`
	Instructions   string          `json:"instructions"`
	Installed      bool            `json:"installed"`
}

// AppConfig represents the full deployment or template configuration of a container app.
type AppConfig struct {
	ID            string          `json:"id,omitempty"`
	Name          string          `json:"name"`
	Title         string          `json:"title"`
	ContainerName string          `json:"containerName"`
	Image         string          `json:"image"`
	Tag           string          `json:"tag"`
	IconURL       string          `json:"iconUrl"`
	WebUI         string          `json:"webUi"`
	NetworkMode   string          `json:"networkMode"`
	Ports         []PortMapping   `json:"ports"`
	Volumes       []VolumeMapping `json:"volumes"`
	Environment   []EnvVar        `json:"environment"`
	Devices       []string        `json:"devices"`
	Command       []string        `json:"command"`
	Entrypoint    []string        `json:"entrypoint,omitempty"`
	Privileged    bool            `json:"privileged"`
	MemoryLimit   string          `json:"memoryLimit"`
	CPUShares     int             `json:"cpuShares"`
	CPUs          string          `json:"cpus,omitempty"`
	RestartPolicy string          `json:"restartPolicy"`
	Capabilities  []string        `json:"capabilities"`
	ShmSize       string          `json:"shmSize,omitempty"`
	SecurityOpt   []string        `json:"securityOpt,omitempty"`
	RepositoryID  string          `json:"repositoryId,omitempty"`
	ComposeYAML   string          `json:"composeYaml,omitempty"`
}

// ValidationIssue describes an error or warning found during AppConfig validation.
type ValidationIssue struct {
	Level   string `json:"level"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationResult contains validation findings and the generated Compose YAML.
type ValidationResult struct {
	Valid       bool              `json:"valid"`
	Issues      []ValidationIssue `json:"issues"`
	ComposeYAML string            `json:"composeYaml"`
}

// CLIParseResult represents the parsed result of a docker run command.
type CLIParseResult struct {
	Config           AppConfig `json:"config"`
	ComposeYAML      string    `json:"composeYaml"`
	UnsupportedFlags []string  `json:"unsupportedFlags"`
	Warnings         []string  `json:"warnings"`
}

// ComposeParseResult represents the parsed result of a Compose YAML file.
type ComposeParseResult struct {
	ProjectName string      `json:"projectName"`
	Services    []AppConfig `json:"services"`
	ComposeYAML string      `json:"composeYaml"`
	Warnings    []string    `json:"warnings"`
}

// InstalledApp represents a deployed application tracked by the store.
type InstalledApp struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Title       string    `json:"title"`
	IconURL     string    `json:"iconUrl"`
	Status      string    `json:"status"`
	Image       string    `json:"image"`
	Version     string    `json:"version"`
	WebUI       string    `json:"webUi"`
	Repository  string    `json:"repository"`
	InstalledAt string    `json:"installedAt"`
	Config      AppConfig `json:"config"`
	ComposeYAML string    `json:"composeYaml"`
	DataPaths   []string  `json:"dataPaths"`
}

// DockerPermissionStatus reports the P0.1 Docker Engine socket probe result.
type DockerPermissionStatus struct {
	Accessible    bool   `json:"accessible"`
	SocketPath    string `json:"socketPath"`
	ServerVersion string `json:"serverVersion"`
	Architecture  string `json:"architecture"`
	Mode          string `json:"mode"`
	Message       string `json:"message"`
}

// AuditLog records user and system actions performed in the store.
type AuditLog struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	User      string `json:"user"`
	Status    string `json:"status"`
	Details   string `json:"details"`
}

// StoreSettings holds configurable UGOS shared folder and container defaults.
type StoreSettings struct {
	SharedFolderBase string   `json:"sharedFolderBase"`
	DefaultPUID      string   `json:"defaultPuid"`
	DefaultPGID      string   `json:"defaultPgid"`
	DefaultTZ        string   `json:"defaultTz"`
	AvailableShares  []string `json:"availableShares"`
}
