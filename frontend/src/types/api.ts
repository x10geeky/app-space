export const APP_CATEGORIES = [
  'All Apps',
  'Media',
  'Download',
  'AI & Machine Learning',
  'Smart Home',
  'Network',
  'Productivity',
  'Development',
  'Database',
  'Utilities',
] as const;

export type AppCategory = (typeof APP_CATEGORIES)[number];

export type NavSection =
  | 'home'
  | 'store'
  | 'installed'
  | 'custom'
  | 'catalogs'
  | 'settings';

export interface PortMapping {
  hostPort: number;
  containerPort: number;
  protocol: string;
  description?: string;
}

export interface VolumeMapping {
  sharedFolder?: string;
  hostPath: string;
  containerPath: string;
  readOnly: boolean;
  chown?: string;
}

export interface EnvVar {
  key: string;
  value: string;
  label?: string;
  isSecret?: boolean;
  description?: string;
}

export interface CatalogSource {
  id: string;
  name: string;
  url: string;
  adapterType: string;
  enabled: boolean;
  status: 'ready' | 'error' | 'disabled' | string;
  lastError?: string;
  appCount: number;
  updatedAt: string;
}

export interface CatalogApp {
  id: string;
  name: string;
  title: string;
  description: string;
  category: string;
  publisher: string;
  repositoryId: string;
  repositoryName: string;
  version: string;
  image: string;
  tag: string;
  iconUrl: string;
  webUiPort: number;
  webUiPath: string;
  networkMode: string;
  architectures: string[];
  ports: PortMapping[];
  volumes: VolumeMapping[];
  environment: EnvVar[];
  restartPolicy: string;
  shmSize?: string;
  securityOpt?: string[];
  documentation: string;
  instructions: string;
  installed: boolean;
}

export interface AppConfig {
  id?: string;
  name: string;
  title: string;
  containerName: string;
  image: string;
  tag: string;
  iconUrl: string;
  webUi: string;
  networkMode: string;
  ports: PortMapping[];
  volumes: VolumeMapping[];
  environment: EnvVar[];
  devices: string[];
  command: string[];
  entrypoint?: string[];
  privileged: boolean;
  memoryLimit: string;
  cpuShares: number;
  cpus?: string;
  restartPolicy: string;
  capabilities: string[];
  shmSize?: string;
  securityOpt?: string[];
  repositoryId?: string;
  composeYaml?: string;
}

export interface ValidationIssue {
  level: 'error' | 'warning' | 'info' | string;
  field: string;
  message: string;
}

export interface ValidationResult {
  valid: boolean;
  issues: ValidationIssue[];
  composeYaml: string;
}

export interface CLIParseResult {
  config: AppConfig;
  composeYaml: string;
  unsupportedFlags: string[];
  warnings: string[];
}

export interface ComposeParseResult {
  projectName: string;
  services: AppConfig[];
  composeYaml: string;
  warnings: string[];
}

export interface InstalledApp {
  id: string;
  name: string;
  title: string;
  iconUrl: string;
  status: 'running' | 'stopped' | 'updating' | 'simulated' | 'error' | string;
  image: string;
  version: string;
  webUi: string;
  repository: string;
  installedAt: string;
  config: AppConfig;
  composeYaml: string;
  dataPaths: string[];
}

export interface DockerPermissionStatus {
  accessible: boolean;
  socketPath: string;
  serverVersion: string;
  architecture: string;
  mode: 'live' | 'simulation' | string;
  message: string;
}

export interface AuditLog {
  id: string;
  timestamp: string;
  action: string;
  target: string;
  user: string;
  status: string;
  details: string;
}

export interface StoreSettings {
  sharedFolderBase: string;
  defaultPuid: string;
  defaultPgid: string;
  defaultTz: string;
  availableShares: string[];
}

export interface HealthResponse {
  status: string;
  version: string;
  authUser: string;
  authRole?: string;
  docker: DockerPermissionStatus;
}

export interface DeployPayload {
  config?: AppConfig;
  projectName?: string;
  composeYaml?: string;
  services?: AppConfig[];
  repository?: string;
  version?: string;
}
