import type {
  AppConfig,
  CatalogApp,
  CLIParseResult,
  ComposeParseResult,
  EnvVar,
  PortMapping,
  StoreSettings,
  ValidationIssue,
  ValidationResult,
  VolumeMapping,
} from '../types/api';

export function resolveShareRoot(settings: StoreSettings): string {
  if (settings.sharedFolderBase?.trim()) {
    return settings.sharedFolderBase.replace(/\/+$/, '');
  }
  if (settings.availableShares.length > 0 && settings.availableShares[0].trim()) {
    return settings.availableShares[0].replace(/\/+$/, '');
  }
  return '/mnt/nas/docker';
}

export function sanitizeSlug(raw: string): string {
  const slug = raw
    .toLowerCase()
    .replace(/[^a-z0-9-_]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'custom-app';
}

export function normalizeHostPath(
  rawHostPath: string,
  appName: string,
  containerPath: string,
  shareBase: string,
): string {
  const cleanBase = shareBase.replace(/\/+$/, '');
  const slug = sanitizeSlug(appName);
  const leaf = containerPath.split('/').filter(Boolean).pop() || 'data';

  if (!rawHostPath || rawHostPath.startsWith('./') || rawHostPath.startsWith('{SHARE}')) {
    return `${cleanBase}/${slug}/${leaf}`;
  }
  if (/\{SHARE_BASE\}|\{SHARED_FOLDER\}/.test(rawHostPath)) {
    const replaced = rawHostPath.replace(/\{SHARE_BASE\}|\{SHARED_FOLDER\}/g, cleanBase);
    return replaced.replace(/\/docker\/docker\//g, '/docker/');
  }

  // Catalog adapters return relative-to-share host paths like /docker/app/config, /media/movies, /downloads
  const alreadyMountedRoot =
    rawHostPath.startsWith(cleanBase + '/') ||
    rawHostPath === cleanBase ||
    /^\/(volume\d+|mnt\/|tmp\/|Users\/|home\/|var\/|opt\/|srv\/)/.test(rawHostPath);

  if (alreadyMountedRoot) {
    return rawHostPath;
  }

  const normalizedRel = rawHostPath.startsWith('/') ? rawHostPath : `/${rawHostPath}`;
  if (cleanBase.endsWith('/docker') && normalizedRel.startsWith('/docker/')) {
    return `${cleanBase}${normalizedRel.slice('/docker'.length)}`;
  }
  return `${cleanBase}${normalizedRel}`;
}

export function catalogAppToConfig(app: CatalogApp, settings: StoreSettings): AppConfig {
  const shareRoot = resolveShareRoot(settings);
  const appSlug = sanitizeSlug(app.name || app.title);
  const webPort = app.webUiPort || app.ports?.[0]?.hostPort || 0;
  const webUi = webPort
    ? `http://${window.location.hostname || 'nas.local'}:${webPort}${app.webUiPath || ''}`
    : '';

  const volumes: VolumeMapping[] = (app.volumes || []).map((vol) => ({
    sharedFolder: shareRoot,
    hostPath: normalizeHostPath(vol.hostPath, appSlug, vol.containerPath, shareRoot),
    containerPath: vol.containerPath,
    readOnly: Boolean(vol.readOnly),
    chown: vol.chown,
  }));

  const envList: EnvVar[] = (app.environment || []).map((item) => {
    let val = item.value;
    if (item.key === 'PUID' && !val) val = settings.defaultPuid || '1000';
    if (item.key === 'PGID' && !val) val = settings.defaultPgid || '1000';
    if (item.key === 'TZ' && !val) val = settings.defaultTz || 'UTC';
    return {
      key: item.key,
      value: val,
      label: item.label || item.key,
      isSecret:
        item.isSecret ||
        /pass|secret|token|key|pwd/i.test(item.key),
      description: item.description,
    };
  });

  if (!envList.some((e) => e.key === 'TZ')) {
    envList.push({
      key: 'TZ',
      value: settings.defaultTz || 'UTC',
      label: 'Time Zone',
      description: 'Container timezone identifier',
    });
  }

  return {
    name: appSlug,
    title: app.title || app.name,
    containerName: appSlug,
    image: app.image,
    tag: app.tag || 'latest',
    iconUrl: app.iconUrl || '',
    webUi,
    networkMode: app.networkMode || 'bridge',
    ports: (app.ports || []).map((p) => ({
      hostPort: p.hostPort,
      containerPort: p.containerPort,
      protocol: (p.protocol || 'tcp').toLowerCase(),
      description: p.description,
    })),
    volumes,
    environment: envList,
    devices: [],
    command: [],
    privileged: false,
    memoryLimit: '',
    cpuShares: 0,
    cpus: '',
    restartPolicy: app.restartPolicy || 'unless-stopped',
    capabilities: [],
    shmSize: app.shmSize,
    securityOpt: app.securityOpt,
    repositoryId: app.repositoryId,
  };
}

export function createEmptyAppConfig(settings: StoreSettings): AppConfig {
  const shareRoot = resolveShareRoot(settings);
  return {
    name: 'my-custom-app',
    title: 'My Custom App',
    containerName: 'my-custom-app',
    image: '',
    tag: 'latest',
    iconUrl: '',
    webUi: '',
    networkMode: 'bridge',
    ports: [{ hostPort: 8080, containerPort: 80, protocol: 'tcp', description: 'Web UI' }],
    volumes: [
      {
        sharedFolder: shareRoot,
        hostPath: `${shareRoot}/my-custom-app/config`,
        containerPath: '/config',
        readOnly: false,
      },
    ],
    environment: [
      { key: 'PUID', value: settings.defaultPuid || '1000', label: 'User ID (PUID)' },
      { key: 'PGID', value: settings.defaultPgid || '1000', label: 'Group ID (PGID)' },
      { key: 'TZ', value: settings.defaultTz || 'UTC', label: 'Time Zone (TZ)' },
    ],
    devices: [],
    command: [],
    privileged: false,
    memoryLimit: '',
    cpuShares: 0,
    cpus: '',
    restartPolicy: 'unless-stopped',
    capabilities: [],
  };
}

export function buildComposeYAMLClient(cfg: AppConfig): string {
  const svcName = sanitizeSlug(cfg.name || cfg.containerName || 'app');
  const lines: string[] = ['services:', `  ${svcName}:`];
  const fullImage = cfg.tag && !cfg.image.includes(':') ? `${cfg.image}:${cfg.tag}` : cfg.image || 'nginx:latest';
  lines.push(`    image: ${fullImage}`);
  if (cfg.containerName) {
    lines.push(`    container_name: ${cfg.containerName}`);
  }
  if (cfg.networkMode && cfg.networkMode !== 'bridge') {
    lines.push(`    network_mode: ${cfg.networkMode}`);
  }
  if (cfg.ports?.length && cfg.networkMode !== 'host') {
    lines.push('    ports:');
    for (const p of cfg.ports) {
      const proto = p.protocol && p.protocol !== 'tcp' ? `/${p.protocol}` : '';
      lines.push(`      - "${p.hostPort}:${p.containerPort}${proto}"`);
    }
  }
  if (cfg.volumes?.length) {
    lines.push('    volumes:');
    for (const v of cfg.volumes) {
      if (!v.hostPath || !v.containerPath) continue;
      lines.push(`      - "${v.hostPath}:${v.containerPath}${v.readOnly ? ':ro' : ''}"`);
    }
  }
  if (cfg.environment?.length) {
    lines.push('    environment:');
    for (const env of cfg.environment) {
      if (!env.key) continue;
      const escaped = String(env.value ?? '').replace(/"/g, '\\"');
      lines.push(`      - "${env.key}=${escaped}"`);
    }
  }
  if (cfg.devices?.length) {
    lines.push('    devices:');
    for (const d of cfg.devices.filter(Boolean)) {
      lines.push(`      - "${d}"`);
    }
  }
  if (cfg.capabilities?.length) {
    lines.push('    cap_add:');
    for (const cap of cfg.capabilities.filter(Boolean)) {
      lines.push(`      - ${cap}`);
    }
  }
  if (cfg.securityOpt?.length) {
    lines.push('    security_opt:');
    for (const opt of cfg.securityOpt.filter(Boolean)) {
      const normalized = /^seccomp=https?:\/\//i.test(opt) ? 'seccomp=./seccomp.json' : opt;
      lines.push(`      - ${normalized}`);
    }
  }
  if (cfg.privileged) {
    lines.push('    privileged: true');
  }
  if (cfg.memoryLimit) {
    lines.push(`    mem_limit: ${cfg.memoryLimit}`);
  }
  if (cfg.shmSize) {
    lines.push(`    shm_size: ${cfg.shmSize}`);
  }
  if (cfg.cpuShares && cfg.cpuShares > 0) {
    lines.push(`    cpu_shares: ${cfg.cpuShares}`);
  }
  if (cfg.cpus) {
    lines.push(`    cpus: ${cfg.cpus}`);
  }
  if (cfg.command?.length) {
    lines.push(`    command: ${JSON.stringify(cfg.command)}`);
  }
  if (cfg.restartPolicy) {
    lines.push(`    restart: ${cfg.restartPolicy}`);
  }
  return lines.join('\n') + '\n';
}

export function validateConfigClient(
  cfg: AppConfig,
  usedPorts: number[],
): ValidationResult {
  const issues: ValidationIssue[] = [];

  if (!cfg.image.trim()) {
    issues.push({ level: 'error', field: 'image', message: 'Docker image is required.' });
  }
  if (!cfg.containerName.trim() || !/^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(cfg.containerName.trim())) {
    issues.push({
      level: 'error',
      field: 'containerName',
      message: 'Container name must start with alphanumeric and contain only letters, digits, _, ., -.',
    });
  }

  const seenPorts = new Set<string>();
  if (cfg.networkMode !== 'host') {
    for (const port of cfg.ports || []) {
      if (port.hostPort < 1 || port.hostPort > 65535 || port.containerPort < 1 || port.containerPort > 65535) {
        issues.push({
          level: 'error',
          field: 'ports',
          message: `Port mapping ${port.hostPort}:${port.containerPort} is outside 1-65535.`,
        });
      }
      const key = `${port.hostPort}/${port.protocol || 'tcp'}`;
      if (seenPorts.has(key)) {
        issues.push({
          level: 'error',
          field: 'ports',
          message: `Duplicate host port mapping ${key} inside this app configuration.`,
        });
      }
      seenPorts.add(key);
      if (usedPorts.includes(port.hostPort)) {
        issues.push({
          level: 'error',
          field: 'ports',
          message: `Host port ${port.hostPort} conflicts with an already installed container.`,
        });
      }
    }
  }

  for (const vol of cfg.volumes || []) {
    if (!vol.hostPath.trim() || !vol.containerPath.trim()) {
      issues.push({
        level: 'error',
        field: 'volumes',
        message: 'Every volume mapping requires both a host path and a container path.',
      });
    }
    if (vol.hostPath.includes('ugos-community-store')) {
      issues.push({
        level: 'error',
        field: 'volumes',
        message: 'Do not store app media or user data inside ugos-community-store internal metadata folder.',
      });
    }
  }

  if (cfg.privileged) {
    issues.push({
      level: 'warning',
      field: 'privileged',
      message: 'Privileged mode grants near-root host hardware access. Enable only for trusted containers.',
    });
  }
  if (cfg.networkMode === 'host') {
    issues.push({
      level: 'warning',
      field: 'networkMode',
      message: 'Host network mode bypasses container network isolation and binds directly to NAS ports.',
    });
  }

  const hasError = issues.some((i) => i.level === 'error');
  return {
    valid: !hasError,
    issues,
    composeYaml: buildComposeYAMLClient(cfg),
  };
}

export function parseDockerCLIClient(rawCmd: string, settings: StoreSettings): CLIParseResult {
  const cleaned = rawCmd.replace(/\\\r?\n/g, ' ').trim();
  if (!cleaned) {
    throw new Error('Please paste a docker run command.');
  }
  if (/[;&|`$]|\$\(/.test(cleaned)) {
    throw new Error('Shell chaining or command substitution (;, &&, ||, |, backticks, $()) is not permitted.');
  }

  const tokens: string[] = [];
  let cur = '';
  let quote: '"' | "'" | null = null;
  for (let i = 0; i < cleaned.length; i++) {
    const ch = cleaned[i];
    if (quote) {
      if (ch === quote) quote = null;
      else cur += ch;
    } else if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (/\s/.test(ch)) {
      if (cur) {
        tokens.push(cur);
        cur = '';
      }
    } else {
      cur += ch;
    }
  }
  if (quote) throw new Error('Unclosed quote in docker run command.');
  if (cur) tokens.push(cur);

  let idx = 0;
  if (tokens[idx] === 'docker') idx++;
  if (tokens[idx] === 'run') idx++;

  const cfg = createEmptyAppConfig(settings);
  cfg.ports = [];
  cfg.volumes = [];
  cfg.environment = [];
  cfg.name = '';
  cfg.containerName = '';

  const unsupportedFlags: string[] = [];
  const warnings: string[] = [];
  const command: string[] = [];

  const takeVal = (flag: string): string => {
    if (flag.includes('=')) return flag.slice(flag.indexOf('=') + 1);
    idx++;
    return tokens[idx] ?? '';
  };

  for (; idx < tokens.length; idx++) {
    const tok = tokens[idx];
    if (!cfg.image && !tok.startsWith('-')) {
      const [img, tag] = tok.split(':');
      cfg.image = img;
      cfg.tag = tag || 'latest';
      continue;
    }
    if (cfg.image) {
      command.push(tok);
      continue;
    }

    const flagName = tok.includes('=') ? tok.slice(0, tok.indexOf('=')) : tok;
    switch (flagName) {
      case '-d':
      case '--detach':
      case '-i':
      case '-t':
      case '-it':
      case '--rm':
        break;
      case '--name': {
        const val = takeVal(tok);
        cfg.name = sanitizeSlug(val);
        cfg.containerName = val;
        cfg.title = val;
        break;
      }
      case '-p':
      case '--publish': {
        const val = takeVal(tok);
        const [mapping, protoRaw] = val.split('/');
        const parts = mapping.split(':');
        if (parts.length >= 2) {
          const hostPort = Number(parts[parts.length - 2]);
          const containerPort = Number(parts[parts.length - 1]);
          if (hostPort && containerPort) {
            cfg.ports.push({
              hostPort,
              containerPort,
              protocol: (protoRaw || 'tcp').toLowerCase(),
            });
          }
        }
        break;
      }
      case '-v':
      case '--volume': {
        const val = takeVal(tok);
        const parts = val.split(':');
        if (parts.length >= 2) {
          cfg.volumes.push({
            hostPath: parts[0],
            containerPath: parts[1],
            readOnly: parts[2] === 'ro',
          });
        }
        break;
      }
      case '-e':
      case '--env': {
        const val = takeVal(tok);
        const eq = val.indexOf('=');
        if (eq > 0) {
          const key = val.slice(0, eq);
          cfg.environment.push({
            key,
            value: val.slice(eq + 1),
            isSecret: /pass|secret|token|key/i.test(key),
          });
        }
        break;
      }
      case '--network':
      case '--net':
        cfg.networkMode = takeVal(tok) || 'bridge';
        break;
      case '--restart':
        cfg.restartPolicy = takeVal(tok) || 'unless-stopped';
        break;
      case '-m':
      case '--memory':
        cfg.memoryLimit = takeVal(tok);
        break;
      case '--cpus':
        cfg.cpus = takeVal(tok);
        break;
      case '--device':
        cfg.devices.push(takeVal(tok));
        break;
      case '--privileged':
        cfg.privileged = true;
        warnings.push('Privileged flag detected (--privileged): grants elevated host access.');
        break;
      case '--cap-add':
        cfg.capabilities.push(takeVal(tok));
        break;
      default: {
        unsupportedFlags.push(flagName);
        if (!tok.includes('=') && tokens[idx + 1] && !tokens[idx + 1].startsWith('-')) {
          idx++;
        }
        warnings.push(`Unsupported CLI flag ${flagName} was captured for review and not silently applied.`);
      }
    }
  }

  if (!cfg.image) {
    throw new Error('Could not find a Docker image in the provided docker run command.');
  }
  if (!cfg.name) {
    const base = cfg.image.split('/').pop() || 'imported-app';
    cfg.name = sanitizeSlug(base);
    cfg.containerName = cfg.name;
    cfg.title = base;
  }
  cfg.command = command;

  return {
    config: cfg,
    composeYaml: buildComposeYAMLClient(cfg),
    unsupportedFlags,
    warnings,
  };
}

export function parseComposeYAMLClient(yamlText: string, settings: StoreSettings): ComposeParseResult {
  const lines = yamlText.split(/\r?\n/);
  if (!yamlText.trim() || !lines.some((l) => /^services\s*:/.test(l.trim()))) {
    throw new Error('Compose file must define a top-level "services:" block.');
  }

  const services: AppConfig[] = [];
  const warnings: string[] = [];
  let inServices = false;
  let currentService: AppConfig | null = null;
  let currentListKey = '';

  const flushService = () => {
    if (currentService) {
      if (!currentService.containerName) currentService.containerName = currentService.name;
      if (!currentService.title) currentService.title = currentService.name;
      services.push(currentService);
      currentService = null;
    }
  };

  for (const rawLine of lines) {
    const line = rawLine.replace(/\t/g, '  ');
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const indent = line.length - line.trimStart().length;

    if (indent === 0) {
      inServices = /^services\s*:/.test(trimmed);
      if (!inServices && !/^version\s*:/.test(trimmed) && !/^name\s*:/.test(trimmed)) {
        warnings.push(`Top-level directive "${trimmed.split(':')[0]}" noted during preview.`);
      }
      if (!inServices) flushService();
      continue;
    }
    if (!inServices) continue;

    if (indent === 2 && trimmed.endsWith(':')) {
      flushService();
      const svcName = trimmed.slice(0, -1).trim();
      currentService = createEmptyAppConfig(settings);
      currentService.name = sanitizeSlug(svcName);
      currentService.containerName = svcName;
      currentService.title = svcName;
      currentService.ports = [];
      currentService.volumes = [];
      currentService.environment = [];
      currentListKey = '';
      continue;
    }

    if (!currentService) continue;

    if (indent === 4 && trimmed.includes(':')) {
      const colon = trimmed.indexOf(':');
      const key = trimmed.slice(0, colon).trim();
      const val = trimmed.slice(colon + 1).trim().replace(/^['"]|['"]$/g, '');
      currentListKey = val === '' ? key : '';
      if (key === 'image' && val) {
        const lastColon = val.lastIndexOf(':');
        if (lastColon > val.lastIndexOf('/')) {
          currentService.image = val.slice(0, lastColon);
          currentService.tag = val.slice(lastColon + 1);
        } else {
          currentService.image = val;
          currentService.tag = 'latest';
        }
      } else if (key === 'container_name' && val) {
        currentService.containerName = val;
      } else if (key === 'restart' && val) {
        currentService.restartPolicy = val;
      } else if (key === 'network_mode' && val) {
        currentService.networkMode = val;
      } else if (key === 'privileged') {
        currentService.privileged = val === 'true';
      } else if (key === 'mem_limit' && val) {
        currentService.memoryLimit = val;
      }
      continue;
    }

    if (indent >= 6 && trimmed.startsWith('- ')) {
      const item = trimmed.slice(2).trim().replace(/^['"]|['"]$/g, '');
      if (currentListKey === 'ports') {
        const [mapping, proto] = item.split('/');
        const parts = mapping.split(':');
        if (parts.length >= 2) {
          currentService.ports.push({
            hostPort: Number(parts[parts.length - 2]) || 0,
            containerPort: Number(parts[parts.length - 1]) || 0,
            protocol: (proto || 'tcp').toLowerCase(),
          });
        }
      } else if (currentListKey === 'volumes') {
        const parts = item.split(':');
        if (parts.length >= 2) {
          currentService.volumes.push({
            hostPath: parts[0],
            containerPath: parts[1],
            readOnly: parts[2] === 'ro',
          });
        }
      } else if (currentListKey === 'environment') {
        const eq = item.indexOf('=');
        if (eq > 0) {
          currentService.environment.push({
            key: item.slice(0, eq),
            value: item.slice(eq + 1),
          });
        }
      } else if (currentListKey === 'devices') {
        currentService.devices.push(item);
      } else if (currentListKey === 'cap_add') {
        currentService.capabilities.push(item);
      }
    } else if (indent >= 6 && currentListKey === 'environment' && trimmed.includes(':')) {
      const colon = trimmed.indexOf(':');
      currentService.environment.push({
        key: trimmed.slice(0, colon).trim(),
        value: trimmed.slice(colon + 1).trim().replace(/^['"]|['"]$/g, ''),
      });
    }
  }
  flushService();

  if (services.length === 0) {
    throw new Error('No services were found under the services: block.');
  }

  return {
    projectName: services[0]?.name || 'imported-stack',
    services,
    composeYaml: yamlText,
    warnings,
  };
}

export function extractPortsFromConfig(cfg: AppConfig): PortMapping[] {
  return cfg.ports || [];
}
