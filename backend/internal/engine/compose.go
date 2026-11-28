package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"ugos-appstore/backend/internal/models"
)

var (
	containerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	namedVolumeRe   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
)

// GenerateCompose produces canonical docker-compose.yml YAML for a single AppConfig.
func (e *Engine) GenerateCompose(cfg models.AppConfig) (string, error) {
	imageBase := strings.TrimSpace(cfg.Image)
	if imageBase == "" {
		return "", errors.New("image is required to generate docker-compose.yml")
	}
	imageRef := formatImageRef(imageBase, strings.TrimSpace(cfg.Tag))
	svcName := sanitizeServiceName(cfg.Name, cfg.ContainerName, imageBase)

	var b strings.Builder
	b.WriteString("services:\n")
	b.WriteString(fmt.Sprintf("  %s:\n", svcName))
	b.WriteString(fmt.Sprintf("    image: %s\n", formatYAMLScalar(imageRef)))

	if cn := strings.TrimSpace(cfg.ContainerName); cn != "" {
		b.WriteString(fmt.Sprintf("    container_name: %s\n", formatYAMLScalar(cn)))
	}
	if nm := strings.TrimSpace(cfg.NetworkMode); nm != "" {
		b.WriteString(fmt.Sprintf("    network_mode: %s\n", formatYAMLScalar(nm)))
	}
	if rp := strings.TrimSpace(cfg.RestartPolicy); rp != "" {
		b.WriteString(fmt.Sprintf("    restart: %s\n", formatYAMLScalar(rp)))
	}
	if cfg.Privileged {
		b.WriteString("    privileged: true\n")
	}
	if len(cfg.Capabilities) > 0 {
		b.WriteString("    cap_add:\n")
		for _, capName := range cfg.Capabilities {
			if c := strings.TrimSpace(capName); c != "" {
				b.WriteString(fmt.Sprintf("      - %s\n", formatYAMLScalar(c)))
			}
		}
	}
	if len(cfg.SecurityOpt) > 0 {
		b.WriteString("    security_opt:\n")
		for _, opt := range cfg.SecurityOpt {
			if o := normalizeSecurityOptForCompose(opt); o != "" {
				b.WriteString(fmt.Sprintf("      - %s\n", formatYAMLScalar(o)))
			}
		}
	}
	if len(cfg.Ports) > 0 {
		b.WriteString("    ports:\n")
		for _, p := range cfg.Ports {
			spec := formatPortSpec(p)
			if spec != "" {
				b.WriteString(fmt.Sprintf("      - %s\n", yamlDoubleQuoted(spec)))
			}
		}
	}
	if len(cfg.Volumes) > 0 {
		b.WriteString("    volumes:\n")
		for _, v := range cfg.Volumes {
			spec := formatVolumeSpec(v)
			if spec != "" {
				b.WriteString(fmt.Sprintf("      - %s\n", yamlDoubleQuoted(spec)))
			}
		}
	}
	if len(cfg.Environment) > 0 {
		b.WriteString("    environment:\n")
		for _, env := range cfg.Environment {
			if strings.TrimSpace(env.Key) == "" {
				continue
			}
			b.WriteString(fmt.Sprintf("      - %s\n", formatYAMLScalar(env.Key+"="+env.Value)))
		}
	}
	if len(cfg.Devices) > 0 {
		b.WriteString("    devices:\n")
		for _, dev := range cfg.Devices {
			if d := strings.TrimSpace(dev); d != "" {
				b.WriteString(fmt.Sprintf("      - %s\n", yamlDoubleQuoted(d)))
			}
		}
	}
	if len(cfg.Entrypoint) > 0 {
		b.WriteString("    entrypoint:\n")
		for _, arg := range cfg.Entrypoint {
			b.WriteString(fmt.Sprintf("      - %s\n", formatYAMLScalar(arg)))
		}
	}
	if len(cfg.Command) > 0 {
		b.WriteString("    command:\n")
		for _, arg := range cfg.Command {
			b.WriteString(fmt.Sprintf("      - %s\n", formatYAMLScalar(arg)))
		}
	}
	if mem := strings.TrimSpace(cfg.MemoryLimit); mem != "" {
		b.WriteString(fmt.Sprintf("    mem_limit: %s\n", formatYAMLScalar(mem)))
	}
	if shm := strings.TrimSpace(cfg.ShmSize); shm != "" {
		b.WriteString(fmt.Sprintf("    shm_size: %s\n", formatYAMLScalar(shm)))
	}
	if cfg.CPUShares > 0 {
		b.WriteString(fmt.Sprintf("    cpu_shares: %d\n", cfg.CPUShares))
	}
	if cpus := strings.TrimSpace(cfg.CPUs); cpus != "" {
		b.WriteString(fmt.Sprintf("    cpus: %s\n", formatYAMLScalar(cpus)))
	}

	return b.String(), nil
}

// normalizeSecurityOptForCompose converts remote seccomp profile URLs (seccomp=https://...)
// to the local deployment-relative path (seccomp=./seccomp.json) used by Docker Compose.
func normalizeSecurityOptForCompose(opt string) string {
	trimmed := strings.TrimSpace(opt)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "seccomp=http://") || strings.HasPrefix(lower, "seccomp=https://") {
		return "seccomp=./seccomp.json"
	}
	return trimmed
}

// ValidateConfig checks an AppConfig against deployment constraints, UGOS NAS safety rules,
// port conflicts against usedPorts, and security/operational best practices.
func (e *Engine) ValidateConfig(cfg models.AppConfig, usedPorts []int) models.ValidationResult {
	issues := make([]models.ValidationIssue, 0)

	image := strings.TrimSpace(cfg.Image)
	if image == "" {
		issues = append(issues, models.ValidationIssue{
			Level:   "error",
			Field:   "image",
			Message: "Docker image is required.",
		})
	} else if strings.ContainsAny(image, " \t\r\n") {
		issues = append(issues, models.ValidationIssue{
			Level:   "error",
			Field:   "image",
			Message: "Docker image name must not contain whitespace.",
		})
	}

	tag := strings.TrimSpace(cfg.Tag)
	if strings.ContainsAny(tag, " \t\r\n:") {
		issues = append(issues, models.ValidationIssue{
			Level:   "error",
			Field:   "tag",
			Message: "Image tag must not contain whitespace or ':'.",
		})
	}

	cn := strings.TrimSpace(cfg.ContainerName)
	if cn != "" {
		if len(cn) > 128 || !containerNameRe.MatchString(cn) {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "containerName",
				Message: fmt.Sprintf("Invalid container name %q: must start with alphanumeric and contain only [a-zA-Z0-9_.-].", cn),
			})
		}
	}

	// Port conflict & range checks.
	usedSet := make(map[int]bool, len(usedPorts))
	for _, p := range usedPorts {
		if p > 0 {
			usedSet[p] = true
		}
	}
	type portProto struct {
		port  int
		proto string
	}
	seenPorts := make(map[portProto]bool)
	for _, p := range cfg.Ports {
		proto := strings.ToLower(strings.TrimSpace(p.Protocol))
		if proto == "" {
			proto = "tcp"
		}
		if proto != "tcp" && proto != "udp" && proto != "sctp" {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "ports",
				Message: fmt.Sprintf("Unsupported port protocol %q; expected tcp, udp, or sctp.", p.Protocol),
			})
		}
		if p.ContainerPort < 1 || p.ContainerPort > 65535 {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "ports",
				Message: fmt.Sprintf("Container port %d is out of valid range (1-65535).", p.ContainerPort),
			})
		}
		if p.HostPort < 0 || p.HostPort > 65535 {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "ports",
				Message: fmt.Sprintf("Host port %d is out of valid range (0-65535).", p.HostPort),
			})
		}
		if p.HostPort > 0 {
			if usedSet[p.HostPort] {
				issues = append(issues, models.ValidationIssue{
					Level:   "error",
					Field:   "ports",
					Message: fmt.Sprintf("Host port %d conflicts with an already assigned port.", p.HostPort),
				})
			}
			key := portProto{port: p.HostPort, proto: proto}
			if seenPorts[key] {
				issues = append(issues, models.ValidationIssue{
					Level:   "error",
					Field:   "ports",
					Message: fmt.Sprintf("Duplicate host port mapping %d/%s in configuration.", p.HostPort, proto),
				})
			}
			seenPorts[key] = true
		}
	}

	// Volume path checks.
	seenTargets := make(map[string]bool)
	for _, v := range cfg.Volumes {
		hp := strings.TrimSpace(v.HostPath)
		cp := strings.TrimSpace(v.ContainerPath)

		if isInsideUGOSStoreMetadata(hp) {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "volumes",
				Message: fmt.Sprintf("Host path %q cannot be placed inside the 'ugos-community-store' internal metadata directory.", hp),
			})
		}

		if cp == "" || !strings.HasPrefix(cp, "/") || containsTraversalSegment(cp) || strings.ContainsRune(cp, '\x00') {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "volumes",
				Message: fmt.Sprintf("Invalid container volume path %q: must be an absolute path without '..' segments.", v.ContainerPath),
			})
		} else {
			cleanCP := filepath.Clean(cp)
			if seenTargets[cleanCP] {
				issues = append(issues, models.ValidationIssue{
					Level:   "error",
					Field:   "volumes",
					Message: fmt.Sprintf("Duplicate container mount target %q.", cleanCP),
				})
			}
			seenTargets[cleanCP] = true
		}

		if !isValidHostVolumeRef(hp) {
			issues = append(issues, models.ValidationIssue{
				Level:   "error",
				Field:   "volumes",
				Message: fmt.Sprintf("Invalid host volume path %q: must be an absolute host path (not '/') or a valid named volume without '..' or ':'.", v.HostPath),
			})
		}
	}

	// Security & operational warnings.
	if cfg.Privileged {
		issues = append(issues, models.ValidationIssue{
			Level:   "warning",
			Field:   "privileged",
			Message: "Privileged mode grants the container near-full root access to the NAS host kernel and devices.",
		})
	}
	if strings.EqualFold(strings.TrimSpace(cfg.NetworkMode), "host") {
		issues = append(issues, models.ValidationIssue{
			Level:   "warning",
			Field:   "networkMode",
			Message: "Host network mode bypasses Docker port isolation and exposes container services directly on NAS interfaces.",
		})
	}

	// Environment variable checks.
	envKeys := make(map[string]bool, len(cfg.Environment))
	for _, env := range cfg.Environment {
		key := strings.TrimSpace(env.Key)
		if key == "" {
			continue
		}
		envKeys[strings.ToUpper(key)] = true
		if (env.IsSecret || isSecretEnvKey(key)) && isWeakDefaultSecret(env.Value) {
			issues = append(issues, models.ValidationIssue{
				Level:   "warning",
				Field:   "environment",
				Message: fmt.Sprintf("Secret environment variable %q uses a weak or default placeholder value.", key),
			})
		}
	}

	if expectsPUIDPGID(image) {
		if !envKeys["PUID"] || !envKeys["PGID"] {
			issues = append(issues, models.ValidationIssue{
				Level:   "warning",
				Field:   "environment",
				Message: "Recommended PUID/PGID environment variables are missing; container file ownership on UGOS shared folders may mismatch.",
			})
		}
	}
	if expectsTZ(image) && !envKeys["TZ"] {
		issues = append(issues, models.ValidationIssue{
			Level:   "warning",
			Field:   "environment",
			Message: "Recommended TZ (timezone) environment variable is not set.",
		})
	}

	valid := true
	for _, issue := range issues {
		if issue.Level == "error" {
			valid = false
			break
		}
	}

	composeYAML, err := e.GenerateCompose(cfg)
	if err != nil {
		composeYAML = ""
	}

	return models.ValidationResult{
		Valid:       valid,
		Issues:      issues,
		ComposeYAML: composeYAML,
	}
}

// ParseComposeYAML parses a Docker Compose YAML document (single or multi-service)
// in pure Go without external dependencies, preserving warnings for unsupported directives.
func (e *Engine) ParseComposeYAML(yamlStr string) (models.ComposeParseResult, error) {
	trimmed := strings.TrimSpace(yamlStr)
	if trimmed == "" {
		return models.ComposeParseResult{}, errors.New("compose YAML cannot be empty")
	}

	root, err := parseYAML(trimmed)
	if err != nil {
		return models.ComposeParseResult{}, fmt.Errorf("malformed Compose YAML: %w", err)
	}
	if root.Kind != yamlMap {
		return models.ComposeParseResult{}, errors.New("compose YAML root must be a mapping")
	}

	warnings := make([]string, 0)
	projectName := ""

	var servicesNode *yamlNode
	for _, entry := range root.Map {
		switch entry.Key {
		case "name":
			if s, ok := entry.Value.asString(); ok {
				projectName = strings.TrimSpace(s)
			} else {
				warnings = append(warnings, "top-level 'name' is not a scalar string")
			}
		case "version":
			// Standard Compose v2/v3 header; safely ignored.
		case "services":
			servicesNode = entry.Value
		case "networks", "volumes":
			if entry.Value.Kind != yamlMap && entry.Value.Kind != yamlNull {
				return models.ComposeParseResult{}, fmt.Errorf("top-level %q must be a mapping", entry.Key)
			}
		default:
			warnings = append(warnings, fmt.Sprintf("Top-level Compose key %q is not directly editable in wizard fields (preserved in Compose YAML).", entry.Key))
		}
	}

	if servicesNode == nil || servicesNode.Kind != yamlMap || len(servicesNode.Map) == 0 {
		return models.ComposeParseResult{}, errors.New("compose YAML must define at least one service under 'services'")
	}

	services := make([]models.AppConfig, 0, len(servicesNode.Map))
	for _, svcEntry := range servicesNode.Map {
		svcName := svcEntry.Key
		svcNode := svcEntry.Value
		if svcNode.Kind != yamlMap {
			return models.ComposeParseResult{}, fmt.Errorf("service %q must be a mapping", svcName)
		}

		cfg, svcWarnings, err := parseComposeService(svcName, svcNode)
		if err != nil {
			return models.ComposeParseResult{}, err
		}
		warnings = append(warnings, svcWarnings...)
		services = append(services, cfg)
	}

	if projectName == "" {
		if len(services) == 1 {
			projectName = services[0].Name
		} else {
			projectName = "compose-project"
		}
	}

	return models.ComposeParseResult{
		ProjectName: projectName,
		Services:    services,
		ComposeYAML: trimmed,
		Warnings:    warnings,
	}, nil
}

func parseComposeService(svcName string, node *yamlNode) (models.AppConfig, []string, error) {
	cfg := models.AppConfig{
		ID:           sanitizeServiceName(svcName, "", svcName),
		Name:         svcName,
		Title:        svcName,
		Ports:        make([]models.PortMapping, 0),
		Volumes:      make([]models.VolumeMapping, 0),
		Environment:  make([]models.EnvVar, 0),
		Devices:      make([]string, 0),
		Command:      make([]string, 0),
		Entrypoint:   make([]string, 0),
		Capabilities: make([]string, 0),
	}
	warnings := make([]string, 0)
	hasBuild := false
	hasNetworkMode := false
	var serviceNetworks []string

	for _, entry := range node.Map {
		k := entry.Key
		v := entry.Value

		switch k {
		case "image":
			imgStr, ok := v.asString()
			if !ok || strings.TrimSpace(imgStr) == "" {
				return cfg, nil, fmt.Errorf("service %q: 'image' must be a non-empty string", svcName)
			}
			img, tag := splitImageAndTag(strings.TrimSpace(imgStr))
			cfg.Image = img
			if tag == "" && !strings.Contains(img, "@") {
				cfg.Tag = "latest"
			} else {
				cfg.Tag = tag
			}
		case "container_name":
			s, ok := v.asString()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'container_name' must be a string", svcName)
			}
			cfg.ContainerName = strings.TrimSpace(s)
		case "ports":
			ports, w, err := parseComposePorts(svcName, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Ports = append(cfg.Ports, ports...)
			warnings = append(warnings, w...)
		case "volumes":
			vols, w, err := parseComposeVolumes(svcName, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Volumes = append(cfg.Volumes, vols...)
			warnings = append(warnings, w...)
		case "environment":
			envs, w, err := parseComposeEnv(svcName, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Environment = append(cfg.Environment, envs...)
			warnings = append(warnings, w...)
		case "network_mode":
			s, ok := v.asString()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'network_mode' must be a string", svcName)
			}
			cfg.NetworkMode = strings.TrimSpace(s)
			hasNetworkMode = true
		case "networks":
			nets, w, err := parseComposeNetworks(svcName, v)
			if err != nil {
				return cfg, nil, err
			}
			serviceNetworks = append(serviceNetworks, nets...)
			warnings = append(warnings, w...)
		case "depends_on":
			if err := validateDependsOn(svcName, v); err != nil {
				return cfg, nil, err
			}
		case "restart":
			s, ok := v.asString()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'restart' must be a string", svcName)
			}
			cfg.RestartPolicy = strings.TrimSpace(s)
		case "devices":
			devs, err := parseStringList(svcName, k, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Devices = append(cfg.Devices, devs...)
		case "privileged":
			b, ok := v.asBool()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'privileged' must be a boolean", svcName)
			}
			cfg.Privileged = b
		case "cap_add":
			caps, err := parseStringList(svcName, k, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Capabilities = append(cfg.Capabilities, caps...)
		case "command":
			args, err := parseCommandOrEntrypoint(svcName, k, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Command = args
		case "entrypoint":
			args, err := parseCommandOrEntrypoint(svcName, k, v)
			if err != nil {
				return cfg, nil, err
			}
			cfg.Entrypoint = args
		case "mem_limit":
			s, ok := v.asString()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'mem_limit' must be a scalar", svcName)
			}
			cfg.MemoryLimit = strings.TrimSpace(s)
		case "cpu_shares":
			n, ok := v.asInt()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'cpu_shares' must be an integer", svcName)
			}
			cfg.CPUShares = n
		case "cpus":
			s, ok := v.asString()
			if !ok {
				return cfg, nil, fmt.Errorf("service %q: 'cpus' must be a scalar", svcName)
			}
			cfg.CPUs = strings.TrimSpace(s)
		case "deploy":
			w := parseComposeDeploy(&cfg, svcName, v)
			warnings = append(warnings, w...)
		case "build":
			hasBuild = true
			warnings = append(warnings, fmt.Sprintf("Service %q uses 'build' directive; pre-built image or local build context is required at deploy time.", svcName))
		default:
			warnings = append(warnings, fmt.Sprintf("Service %q uses directive %q which is preserved in Compose YAML but not mapped to single-app wizard fields.", svcName, k))
		}
	}

	if cfg.Image == "" && !hasBuild {
		return cfg, nil, fmt.Errorf("service %q is missing required 'image' field", svcName)
	}

	if !hasNetworkMode && len(serviceNetworks) > 0 {
		cfg.NetworkMode = serviceNetworks[0]
		if len(serviceNetworks) > 1 {
			warnings = append(warnings, fmt.Sprintf("Service %q attaches to multiple networks (%s); preserved in Compose YAML.", svcName, strings.Join(serviceNetworks, ", ")))
		}
	} else if hasNetworkMode && len(serviceNetworks) > 0 {
		warnings = append(warnings, fmt.Sprintf("Service %q defines both 'network_mode' and 'networks'.", svcName))
	}

	return cfg, warnings, nil
}

func parseComposePorts(svcName string, node *yamlNode) ([]models.PortMapping, []string, error) {
	if node.Kind == yamlNull {
		return nil, nil, nil
	}
	if node.Kind != yamlSeq {
		return nil, nil, fmt.Errorf("service %q: 'ports' must be a list", svcName)
	}
	var out []models.PortMapping
	var warnings []string
	for _, item := range node.Seq {
		switch item.Kind {
		case yamlScalar:
			parsed, err := parsePortSpec(item.Scalar)
			if err != nil {
				return nil, nil, fmt.Errorf("service %q: invalid port %q: %w", svcName, item.Scalar, err)
			}
			out = append(out, parsed...)
		case yamlMap:
			var pm models.PortMapping
			pm.Protocol = "tcp"
			for _, e := range item.Map {
				switch e.Key {
				case "target":
					val, ok := e.Value.asInt()
					if !ok {
						return nil, nil, fmt.Errorf("service %q: long-form port 'target' must be an integer", svcName)
					}
					pm.ContainerPort = val
				case "published":
					val, ok := e.Value.asInt()
					if !ok {
						return nil, nil, fmt.Errorf("service %q: long-form port 'published' must be an integer", svcName)
					}
					pm.HostPort = val
				case "protocol":
					s, ok := e.Value.asString()
					if !ok {
						return nil, nil, fmt.Errorf("service %q: long-form port 'protocol' must be a string", svcName)
					}
					pm.Protocol = strings.ToLower(strings.TrimSpace(s))
				case "mode":
					if s, ok := e.Value.asString(); ok && s != "" && s != "host" {
						warnings = append(warnings, fmt.Sprintf("Service %q: port publish mode %q is swarm-specific; preserved in Compose YAML.", svcName, s))
					}
				case "host_ip":
					// Accepted silently or noted
				default:
					warnings = append(warnings, fmt.Sprintf("Service %q: unsupported port field %q.", svcName, e.Key))
				}
			}
			if pm.ContainerPort <= 0 || pm.ContainerPort > 65535 {
				return nil, nil, fmt.Errorf("service %q: long-form port requires valid 'target' port", svcName)
			}
			out = append(out, pm)
		default:
			return nil, nil, fmt.Errorf("service %q: invalid entry in 'ports'", svcName)
		}
	}
	return out, warnings, nil
}

func parseComposeVolumes(svcName string, node *yamlNode) ([]models.VolumeMapping, []string, error) {
	if node.Kind == yamlNull {
		return nil, nil, nil
	}
	if node.Kind != yamlSeq {
		return nil, nil, fmt.Errorf("service %q: 'volumes' must be a list", svcName)
	}
	var out []models.VolumeMapping
	var warnings []string
	for _, item := range node.Seq {
		switch item.Kind {
		case yamlScalar:
			vm, err := parseVolumeSpec(item.Scalar)
			if err != nil {
				return nil, nil, fmt.Errorf("service %q: invalid volume %q: %w", svcName, item.Scalar, err)
			}
			out = append(out, vm)
		case yamlMap:
			var vm models.VolumeMapping
			volType := ""
			for _, e := range item.Map {
				switch e.Key {
				case "type":
					s, _ := e.Value.asString()
					volType = strings.TrimSpace(s)
				case "source":
					s, _ := e.Value.asString()
					vm.HostPath = strings.TrimSpace(s)
				case "target":
					s, _ := e.Value.asString()
					vm.ContainerPath = strings.TrimSpace(s)
				case "read_only":
					if b, ok := e.Value.asBool(); ok {
						vm.ReadOnly = b
					}
				case "bind", "volume", "tmpfs", "consistency":
					// Recognized long-form sub-blocks
				default:
					warnings = append(warnings, fmt.Sprintf("Service %q: unsupported volume field %q.", svcName, e.Key))
				}
			}
			if vm.ContainerPath == "" {
				return nil, nil, fmt.Errorf("service %q: long-form volume entry missing 'target'", svcName)
			}
			if volType == "tmpfs" {
				warnings = append(warnings, fmt.Sprintf("Service %q: tmpfs mount for %q is preserved in Compose YAML.", svcName, vm.ContainerPath))
				continue
			}
			out = append(out, vm)
		default:
			return nil, nil, fmt.Errorf("service %q: invalid entry in 'volumes'", svcName)
		}
	}
	return out, warnings, nil
}

func parseComposeEnv(svcName string, node *yamlNode) ([]models.EnvVar, []string, error) {
	if node.Kind == yamlNull {
		return nil, nil, nil
	}
	var out []models.EnvVar
	var warnings []string
	switch node.Kind {
	case yamlSeq:
		for _, item := range node.Seq {
			s, ok := item.asString()
			if !ok {
				return nil, nil, fmt.Errorf("service %q: 'environment' list items must be strings", svcName)
			}
			ev, hasVal := parseEnvAssignment(s)
			if !hasVal {
				warnings = append(warnings, fmt.Sprintf("Service %q: environment variable %q has no '=' value and relies on host environment.", svcName, ev.Key))
			}
			out = append(out, ev)
		}
	case yamlMap:
		for _, e := range node.Map {
			val := ""
			if e.Value.Kind != yamlNull {
				s, ok := e.Value.asString()
				if !ok {
					return nil, nil, fmt.Errorf("service %q: environment key %q must have a scalar value", svcName, e.Key)
				}
				val = s
			}
			out = append(out, models.EnvVar{
				Key:      e.Key,
				Value:    val,
				IsSecret: isSecretEnvKey(e.Key),
			})
		}
	default:
		return nil, nil, fmt.Errorf("service %q: 'environment' must be a list or mapping", svcName)
	}
	return out, warnings, nil
}

func parseComposeNetworks(svcName string, node *yamlNode) ([]string, []string, error) {
	if node.Kind == yamlNull {
		return nil, nil, nil
	}
	var names []string
	var warnings []string
	switch node.Kind {
	case yamlSeq:
		for _, item := range node.Seq {
			s, ok := item.asString()
			if !ok || strings.TrimSpace(s) == "" {
				return nil, nil, fmt.Errorf("service %q: 'networks' items must be network names", svcName)
			}
			names = append(names, strings.TrimSpace(s))
		}
	case yamlMap:
		for _, e := range node.Map {
			names = append(names, e.Key)
			if e.Value.Kind == yamlMap && len(e.Value.Map) > 0 {
				warnings = append(warnings, fmt.Sprintf("Service %q: custom options on network %q are preserved in Compose YAML.", svcName, e.Key))
			}
		}
	default:
		return nil, nil, fmt.Errorf("service %q: 'networks' must be a list or mapping", svcName)
	}
	return names, warnings, nil
}

func validateDependsOn(svcName string, node *yamlNode) error {
	switch node.Kind {
	case yamlNull:
		return nil
	case yamlSeq:
		for _, item := range node.Seq {
			if s, ok := item.asString(); !ok || strings.TrimSpace(s) == "" {
				return fmt.Errorf("service %q: 'depends_on' items must be service names", svcName)
			}
		}
		return nil
	case yamlMap:
		for _, e := range node.Map {
			if e.Value.Kind != yamlMap && e.Value.Kind != yamlNull {
				return fmt.Errorf("service %q: 'depends_on.%s' must be a mapping", svcName, e.Key)
			}
		}
		return nil
	default:
		return fmt.Errorf("service %q: 'depends_on' must be a list or mapping", svcName)
	}
}

func parseStringList(svcName, field string, node *yamlNode) ([]string, error) {
	if node.Kind == yamlNull {
		return nil, nil
	}
	if node.Kind != yamlSeq {
		return nil, fmt.Errorf("service %q: %q must be a list of strings", svcName, field)
	}
	out := make([]string, 0, len(node.Seq))
	for _, item := range node.Seq {
		s, ok := item.asString()
		if !ok {
			return nil, fmt.Errorf("service %q: %q items must be strings", svcName, field)
		}
		out = append(out, s)
	}
	return out, nil
}

func parseCommandOrEntrypoint(svcName, field string, node *yamlNode) ([]string, error) {
	switch node.Kind {
	case yamlNull:
		return nil, nil
	case yamlScalar:
		args, err := splitShellArgs(node.Scalar)
		if err != nil {
			return nil, fmt.Errorf("service %q: invalid %s string: %w", svcName, field, err)
		}
		return args, nil
	case yamlSeq:
		return parseStringList(svcName, field, node)
	default:
		return nil, fmt.Errorf("service %q: %q must be a string or list of strings", svcName, field)
	}
}

func parseComposeDeploy(cfg *models.AppConfig, svcName string, node *yamlNode) []string {
	var warnings []string
	if node.Kind != yamlMap {
		return []string{fmt.Sprintf("Service %q: 'deploy' is not a mapping.", svcName)}
	}
	for _, entry := range node.Map {
		if entry.Key == "resources" && entry.Value.Kind == yamlMap {
			if limits, ok := entry.Value.get("limits"); ok && limits.Kind == yamlMap {
				if mem, ok := limits.get("memory"); ok {
					if s, ok := mem.asString(); ok && cfg.MemoryLimit == "" {
						cfg.MemoryLimit = strings.TrimSpace(s)
					}
				}
				if cpus, ok := limits.get("cpus"); ok {
					if s, ok := cpus.asString(); ok && cfg.CPUs == "" {
						cfg.CPUs = strings.TrimSpace(s)
					}
				}
			}
		} else {
			warnings = append(warnings, fmt.Sprintf("Service %q: 'deploy.%s' directive is preserved in Compose YAML.", svcName, entry.Key))
		}
	}
	return warnings
}

// --- Shared parsing & formatting helpers ---

func splitImageAndTag(imageRef string) (string, string) {
	ref := strings.TrimSpace(imageRef)
	if ref == "" {
		return "", ""
	}
	if strings.Contains(ref, "@") {
		return ref, ""
	}
	lastSlash := strings.LastIndex(ref, "/")
	lastColon := strings.LastIndex(ref, ":")
	if lastColon > lastSlash {
		return ref[:lastColon], ref[lastColon+1:]
	}
	return ref, ""
}

func formatImageRef(image, tag string) string {
	if tag == "" || strings.Contains(image, "@") {
		return image
	}
	lastSlash := strings.LastIndex(image, "/")
	lastColon := strings.LastIndex(image, ":")
	if lastColon > lastSlash {
		return image
	}
	return image + ":" + tag
}

func sanitizeServiceName(name, containerName, image string) string {
	candidate := strings.TrimSpace(name)
	if candidate == "" {
		candidate = strings.TrimSpace(containerName)
	}
	if candidate == "" {
		base, _ := splitImageAndTag(image)
		if idx := strings.LastIndex(base, "/"); idx >= 0 {
			base = base[idx+1:]
		}
		candidate = base
	}
	candidate = strings.ToLower(candidate)
	var b strings.Builder
	for _, r := range candidate {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-_")
	if res == "" {
		return "app"
	}
	return res
}

func formatPortSpec(p models.PortMapping) string {
	if p.ContainerPort <= 0 {
		return ""
	}
	var spec string
	if p.HostPort > 0 {
		spec = fmt.Sprintf("%d:%d", p.HostPort, p.ContainerPort)
	} else {
		spec = fmt.Sprintf("%d", p.ContainerPort)
	}
	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	if proto != "" {
		spec += "/" + proto
	}
	return spec
}

func formatVolumeSpec(v models.VolumeMapping) string {
	hp := strings.TrimSpace(v.HostPath)
	cp := strings.TrimSpace(v.ContainerPath)
	if cp == "" {
		return ""
	}
	var spec string
	if hp != "" {
		spec = hp + ":" + cp
	} else {
		spec = cp
	}
	if v.ReadOnly {
		spec += ":ro"
	}
	return spec
}

func parsePortSpec(raw string) ([]models.PortMapping, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("empty port specification")
	}

	proto := "tcp"
	if slash := strings.LastIndex(s, "/"); slash >= 0 {
		p := strings.ToLower(strings.TrimSpace(s[slash+1:]))
		if p == "" {
			return nil, fmt.Errorf("missing protocol after '/' in %q", raw)
		}
		if p != "tcp" && p != "udp" && p != "sctp" {
			return nil, fmt.Errorf("unsupported port protocol %q", p)
		}
		proto = p
		s = s[:slash]
	}

	// Strip optional IPv6 bracketed bind IP ([::1]:8080:80) or IPv4 bind IP (127.0.0.1:8080:80).
	if strings.HasPrefix(s, "[") {
		endBracket := strings.Index(s, "]")
		if endBracket < 0 || endBracket+1 >= len(s) || s[endBracket+1] != ':' {
			return nil, fmt.Errorf("invalid IPv6 port binding %q", raw)
		}
		s = s[endBracket+2:]
	}

	parts := strings.Split(s, ":")
	var hostPart, containerPart string
	switch len(parts) {
	case 1:
		containerPart = parts[0]
	case 2:
		hostPart = parts[0]
		containerPart = parts[1]
	case 3:
		// ip:host:container
		hostPart = parts[1]
		containerPart = parts[2]
	default:
		return nil, fmt.Errorf("invalid port format %q", raw)
	}

	cStart, cEnd, err := parsePortRange(containerPart)
	if err != nil {
		return nil, err
	}
	if hostPart == "" {
		var out []models.PortMapping
		for c := cStart; c <= cEnd; c++ {
			out = append(out, models.PortMapping{
				HostPort:      0,
				ContainerPort: c,
				Protocol:      proto,
			})
		}
		return out, nil
	}

	hStart, hEnd, err := parsePortRange(hostPart)
	if err != nil {
		return nil, err
	}
	if hEnd-hStart != cEnd-cStart {
		return nil, fmt.Errorf("host port range %q does not match container port range %q", hostPart, containerPart)
	}

	count := cEnd - cStart + 1
	if count > 50 {
		return nil, fmt.Errorf("port range %q exceeds maximum expansion limit of 50 ports", raw)
	}

	out := make([]models.PortMapping, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, models.PortMapping{
			HostPort:      hStart + i,
			ContainerPort: cStart + i,
			Protocol:      proto,
		})
	}
	return out, nil
}

func parsePortRange(part string) (int, int, error) {
	part = strings.TrimSpace(part)
	if part == "" {
		return 0, 0, errors.New("empty port number")
	}
	if dash := strings.Index(part, "-"); dash >= 0 {
		a, err1 := strconv.Atoi(strings.TrimSpace(part[:dash]))
		b, err2 := strconv.Atoi(strings.TrimSpace(part[dash+1:]))
		if err1 != nil || err2 != nil || a < 1 || b > 65535 || a > b {
			return 0, 0, fmt.Errorf("invalid port range %q", part)
		}
		return a, b, nil
	}
	p, err := strconv.Atoi(part)
	if err != nil || p < 1 || p > 65535 {
		return 0, 0, fmt.Errorf("invalid port number %q", part)
	}
	return p, p, nil
}

func parseVolumeSpec(raw string) (models.VolumeMapping, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return models.VolumeMapping{}, errors.New("empty volume specification")
	}

	parts := splitVolumeParts(s)
	switch len(parts) {
	case 1:
		return models.VolumeMapping{
			ContainerPath: parts[0],
		}, nil
	case 2:
		return models.VolumeMapping{
			HostPath:      parts[0],
			ContainerPath: parts[1],
		}, nil
	case 3:
		ro := false
		for _, opt := range strings.Split(parts[2], ",") {
			if strings.EqualFold(strings.TrimSpace(opt), "ro") {
				ro = true
			}
		}
		return models.VolumeMapping{
			HostPath:      parts[0],
			ContainerPath: parts[1],
			ReadOnly:      ro,
		}, nil
	default:
		return models.VolumeMapping{}, fmt.Errorf("invalid volume specification %q", raw)
	}
}

func splitVolumeParts(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ':' {
			// Preserve Windows drive prefix like C:\path
			if i == 1 && len(parts) == 0 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
				continue
			}
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func parseEnvAssignment(raw string) (models.EnvVar, bool) {
	idx := strings.IndexByte(raw, '=')
	if idx < 0 {
		key := strings.TrimSpace(raw)
		return models.EnvVar{
			Key:      key,
			IsSecret: isSecretEnvKey(key),
		}, false
	}
	key := strings.TrimSpace(raw[:idx])
	val := raw[idx+1:]
	return models.EnvVar{
		Key:      key,
		Value:    val,
		IsSecret: isSecretEnvKey(key),
	}, true
}

func isSecretEnvKey(key string) bool {
	u := strings.ToUpper(strings.TrimSpace(key))
	secretTokens := []string{
		"PASSWORD", "PASSWD", "SECRET", "TOKEN", "API_KEY", "APIKEY",
		"PRIVATE_KEY", "AUTH_KEY", "ENCRYPTION_KEY", "ACCESS_KEY",
		"PASSPHRASE", "SIGNING_KEY",
	}
	for _, tok := range secretTokens {
		if strings.Contains(u, tok) {
			return true
		}
	}
	return strings.HasSuffix(u, "_PASS") || strings.HasSuffix(u, "_PWD")
}

func isWeakDefaultSecret(val string) bool {
	v := strings.ToLower(strings.TrimSpace(val))
	switch v {
	case "", "changeme", "change_me", "change-me", "password", "admin",
		"admin123", "1234", "12345", "123456", "12345678", "secret",
		"default", "root", "pass", "letmein", "qwerty", "test",
		"example", "your_secret_here", "replace_me", "supersecret", "mysecret":
		return true
	default:
		return false
	}
}

func expectsPUIDPGID(image string) bool {
	img := strings.ToLower(image)
	if strings.Contains(img, "linuxserver") || strings.Contains(img, "hotio") || strings.Contains(img, "binhex") {
		return true
	}
	for _, kw := range []string{
		"jellyfin", "plex", "qbittorrent", "sonarr", "radarr", "lidarr",
		"prowlarr", "bazarr", "transmission", "deluge", "sabnzbd", "nzbget",
		"syncthing", "emby", "overseerr",
	} {
		if strings.Contains(img, kw) {
			return true
		}
	}
	return false
}

func expectsTZ(image string) bool {
	if expectsPUIDPGID(image) {
		return true
	}
	img := strings.ToLower(image)
	for _, kw := range []string{
		"homeassistant", "home-assistant", "adguard", "pihole", "pi-hole",
		"vaultwarden", "uptime-kuma", "gitea", "memos", "immich", "paperless",
		"nextcloud", "photoprism", "nginx-proxy-manager", "stirling-pdf", "open-webui",
	} {
		if strings.Contains(img, kw) {
			return true
		}
	}
	return false
}

func isInsideUGOSStoreMetadata(hostPath string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(hostPath), "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if strings.EqualFold(seg, "ugos-community-store") {
			return true
		}
	}
	return false
}

func containsTraversalSegment(p string) bool {
	norm := strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isValidHostVolumeRef(hp string) bool {
	if hp == "" || hp == "/" || strings.ContainsRune(hp, '\x00') || strings.ContainsRune(hp, ':') {
		return false
	}
	if containsTraversalSegment(hp) {
		return false
	}
	if strings.HasPrefix(hp, "/") || strings.HasPrefix(hp, "./") {
		return true
	}
	return namedVolumeRe.MatchString(hp)
}

func splitShellArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inTok := false
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		if inDouble {
			if escaped {
				cur.WriteByte(ch)
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		switch ch {
		case '\\':
			inTok = true
			escaped = true
		case '\'':
			inTok = true
			inSingle = true
		case '"':
			inTok = true
			inDouble = true
		case ' ', '\t', '\n', '\r':
			if inTok {
				args = append(args, cur.String())
				cur.Reset()
				inTok = false
			}
		default:
			inTok = true
			cur.WriteByte(ch)
		}
	}

	if inSingle || inDouble || escaped {
		return nil, errors.New("unclosed quote or trailing escape in command")
	}
	if inTok {
		args = append(args, cur.String())
	}
	return args, nil
}

func formatYAMLScalar(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := false
	if strings.TrimSpace(s) != s {
		needsQuote = true
	}
	lower := strings.ToLower(s)
	switch lower {
	case "true", "false", "yes", "no", "on", "off", "null", "~":
		needsQuote = true
	}
	if !needsQuote {
		first := s[0]
		if strings.ContainsRune("-?:,[]{}#&*!|>'\"%@`", rune(first)) {
			needsQuote = true
		}
	}
	if !needsQuote {
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if ch < 0x20 || ch == '#' || ch == '"' || ch == '\'' ||
				ch == '{' || ch == '}' || ch == '[' || ch == ']' || ch == '\\' ||
				ch == '$' {
				needsQuote = true
				break
			}
			if ch == ':' && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t') {
				needsQuote = true
				break
			}
		}
	}
	if !needsQuote {
		return s
	}
	return yamlDoubleQuoted(s)
}

func yamlDoubleQuoted(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if s[i] < 0x20 {
				b.WriteString(fmt.Sprintf(`\x%02x`, s[i]))
			} else {
				b.WriteByte(s[i])
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
