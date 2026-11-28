package engine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"ugos-appstore/backend/internal/models"
)

var knownUnsupportedBoolFlags = map[string]bool{
	"-i":                      true,
	"--interactive":           true,
	"-t":                      true,
	"--tty":                   true,
	"--rm":                    true,
	"-P":                      true,
	"--publish-all":           true,
	"--init":                  true,
	"--read-only":             true,
	"--oom-kill-disable":      true,
	"--sig-proxy":             true,
	"--no-healthcheck":        true,
	"--disable-content-trust": true,
}

var knownUnsupportedValueFlags = map[string]bool{
	"--gpus":               true,
	"--ulimit":             true,
	"--pid":                true,
	"--label":              true,
	"-l":                   true,
	"--label-file":         true,
	"--env-file":           true,
	"--user":               true,
	"-u":                   true,
	"--group-add":          true,
	"--hostname":           true,
	"-h":                   true,
	"--domainname":         true,
	"--workdir":            true,
	"-w":                   true,
	"--add-host":           true,
	"--dns":                true,
	"--dns-opt":            true,
	"--dns-search":         true,
	"--expose":             true,
	"--ip":                 true,
	"--ip6":                true,
	"--ipc":                true,
	"--uts":                true,
	"--userns":             true,
	"--cgroupns":           true,
	"--cgroup-parent":      true,
	"--cidfile":            true,
	"--cpuset-cpus":        true,
	"--cpuset-mems":        true,
	"--cpu-period":         true,
	"--cpu-quota":          true,
	"--cpu-rt-period":      true,
	"--cpu-rt-runtime":     true,
	"--blkio-weight":       true,
	"--device-read-bps":    true,
	"--device-write-bps":   true,
	"--device-read-iops":   true,
	"--device-write-iops":  true,
	"--health-cmd":         true,
	"--health-interval":    true,
	"--health-retries":     true,
	"--health-start-period": true,
	"--health-timeout":     true,
	"--isolation":          true,
	"--kernel-memory":      true,
	"--link":               true,
	"--link-local-ip":      true,
	"--log-driver":         true,
	"--log-opt":            true,
	"--mac-address":        true,
	"--memory-reservation": true,
	"--memory-swap":        true,
	"--memory-swappiness":  true,
	"--network-alias":      true,
	"--net-alias":          true,
	"--oom-score-adj":      true,
	"--pids-limit":         true,
	"--platform":           true,
	"--pull":               true,
	"--runtime":            true,
	"--security-opt":       true,
	"--shm-size":           true,
	"--stop-signal":        true,
	"--stop-timeout":       true,
	"--storage-opt":        true,
	"--sysctl":             true,
	"--tmpfs":              true,
	"--volume-driver":      true,
	"--volumes-from":       true,
	"--annotation":         true,
	"-a":                   true,
	"--attach":             true,
	"--cap-drop":           true,
	"--cap_drop":           true,
}

// ParseDockerCLI safely lexes and parses a `docker run` command without executing any shell code.
// It rejects shell chaining/injection constructs and records unsupported flags in both
// UnsupportedFlags and Warnings.
func (e *Engine) ParseDockerCLI(cmdStr string) (models.CLIParseResult, error) {
	tokens, err := tokenizeDockerCLI(cmdStr)
	if err != nil {
		return models.CLIParseResult{}, err
	}
	if len(tokens) == 0 {
		return models.CLIParseResult{}, errors.New("docker command cannot be empty")
	}

	idx := 0
	if tokens[0] != "docker" {
		return models.CLIParseResult{}, fmt.Errorf("command must start with 'docker run' (got %q)", tokens[0])
	}
	idx++
	if idx < len(tokens) && tokens[idx] == "container" {
		idx++
	}
	if idx >= len(tokens) || tokens[idx] != "run" {
		return models.CLIParseResult{}, errors.New("only 'docker run' commands are supported (for Compose files, use Compose Import)")
	}
	idx++

	cfg := models.AppConfig{
		Ports:        make([]models.PortMapping, 0),
		Volumes:      make([]models.VolumeMapping, 0),
		Environment:  make([]models.EnvVar, 0),
		Devices:      make([]string, 0),
		Command:      make([]string, 0),
		Entrypoint:   make([]string, 0),
		Capabilities: make([]string, 0),
	}
	unsupportedFlags := make([]string, 0)
	unsupportedSeen := make(map[string]bool)
	warnings := make([]string, 0)

	addUnsupported := func(flag, val string, hasVal bool) {
		if !unsupportedSeen[flag] {
			unsupportedSeen[flag] = true
			unsupportedFlags = append(unsupportedFlags, flag)
		}
		if hasVal {
			warnings = append(warnings, fmt.Sprintf("Unsupported flag %s=%q is not converted to Compose YAML.", flag, val))
		} else {
			warnings = append(warnings, fmt.Sprintf("Unsupported flag %s is not converted to Compose YAML.", flag))
		}
	}

	takeValue := func(flag string, attachedVal string, hasAttached bool) (string, error) {
		if hasAttached {
			return attachedVal, nil
		}
		if idx+1 >= len(tokens) {
			return "", fmt.Errorf("flag %s requires an argument", flag)
		}
		idx++
		return tokens[idx], nil
	}

	imageFound := false
	for ; idx < len(tokens); idx++ {
		tok := tokens[idx]
		if tok == "--" {
			idx++
			break
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			img, tag := splitImageAndTag(tok)
			cfg.Image = img
			if tag == "" && !strings.Contains(img, "@") {
				cfg.Tag = "latest"
			} else {
				cfg.Tag = tag
			}
			imageFound = true
			idx++
			break
		}

		// Long flag: --name, --name=foo, etc.
		if strings.HasPrefix(tok, "--") {
			flag := tok
			val := ""
			hasEq := false
			if eq := strings.IndexByte(tok, '='); eq >= 0 {
				flag = tok[:eq]
				val = tok[eq+1:]
				hasEq = true
			}

			switch flag {
			case "--detach":
				if hasEq {
					if _, err := parseOptionalBool(flag, val); err != nil {
						return models.CLIParseResult{}, err
					}
				}
			case "--name":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.ContainerName = strings.TrimSpace(v)
			case "--publish":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				ports, err := parsePortSpec(v)
				if err != nil {
					return models.CLIParseResult{}, fmt.Errorf("invalid %s value %q: %w", flag, v, err)
				}
				cfg.Ports = append(cfg.Ports, ports...)
			case "--volume":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				vol, err := parseVolumeSpec(v)
				if err != nil {
					return models.CLIParseResult{}, fmt.Errorf("invalid %s value %q: %w", flag, v, err)
				}
				cfg.Volumes = append(cfg.Volumes, vol)
			case "--mount":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				vol, mountWarnings, isTmpfs, err := parseMountSpec(v)
				if err != nil {
					return models.CLIParseResult{}, fmt.Errorf("invalid --mount value %q: %w", v, err)
				}
				warnings = append(warnings, mountWarnings...)
				if !isTmpfs {
					cfg.Volumes = append(cfg.Volumes, vol)
				}
			case "--env":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				ev, hasAssign := parseEnvAssignment(v)
				if !hasAssign {
					warnings = append(warnings, fmt.Sprintf("Environment variable %q has no '=value'; defaulting to empty value in Compose YAML.", ev.Key))
				}
				cfg.Environment = append(cfg.Environment, ev)
			case "--network", "--net":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.NetworkMode = strings.TrimSpace(v)
			case "--restart":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.RestartPolicy = strings.TrimSpace(v)
			case "--memory":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.MemoryLimit = strings.TrimSpace(v)
			case "--cpus":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.CPUs = strings.TrimSpace(v)
			case "--cpu-shares":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				shares, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil {
					return models.CLIParseResult{}, fmt.Errorf("invalid --cpu-shares value %q: %w", v, err)
				}
				cfg.CPUShares = shares
			case "--device":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.Devices = append(cfg.Devices, strings.TrimSpace(v))
			case "--privileged":
				if hasEq {
					b, err := parseOptionalBool(flag, val)
					if err != nil {
						return models.CLIParseResult{}, err
					}
					cfg.Privileged = b
				} else {
					cfg.Privileged = true
				}
			case "--cap-add":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				cfg.Capabilities = append(cfg.Capabilities, strings.TrimSpace(v))
			case "--entrypoint":
				v, err := takeValue(flag, val, hasEq)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				args, err := splitShellArgs(v)
				if err != nil {
					return models.CLIParseResult{}, fmt.Errorf("invalid --entrypoint value: %w", err)
				}
				cfg.Entrypoint = args
			default:
				if knownUnsupportedBoolFlags[flag] {
					addUnsupported(flag, val, hasEq)
				} else if knownUnsupportedValueFlags[flag] {
					v, err := takeValue(flag, val, hasEq)
					if err != nil {
						return models.CLIParseResult{}, err
					}
					addUnsupported(flag, v, true)
				} else if hasEq {
					addUnsupported(flag, val, true)
				} else if idx+2 < len(tokens) && !strings.HasPrefix(tokens[idx+1], "-") {
					// Heuristic: unknown flag followed by an argument and at least one more token (the image).
					idx++
					addUnsupported(flag, tokens[idx], true)
				} else {
					addUnsupported(flag, "", false)
				}
			}
			continue
		}

		// Short flag(s): -d, -dit, -p 80:80, -p80:80, -p=80:80
		rest := tok[1:]
		for pos := 0; pos < len(rest); pos++ {
			ch := rest[pos]
			shortFlag := "-" + string(ch)

			isValueFlag := ch == 'p' || ch == 'v' || ch == 'e' || ch == 'm' || ch == 'c' ||
				knownUnsupportedValueFlags[shortFlag]

			if isValueFlag {
				var v string
				var hasAttached bool
				if pos+1 < len(rest) {
					after := rest[pos+1:]
					if strings.HasPrefix(after, "=") {
						v = after[1:]
					} else {
						v = after
					}
					hasAttached = true
				}
				arg, err := takeValue(shortFlag, v, hasAttached)
				if err != nil {
					return models.CLIParseResult{}, err
				}
				switch ch {
				case 'p':
					ports, err := parsePortSpec(arg)
					if err != nil {
						return models.CLIParseResult{}, fmt.Errorf("invalid -p value %q: %w", arg, err)
					}
					cfg.Ports = append(cfg.Ports, ports...)
				case 'v':
					vol, err := parseVolumeSpec(arg)
					if err != nil {
						return models.CLIParseResult{}, fmt.Errorf("invalid -v value %q: %w", arg, err)
					}
					cfg.Volumes = append(cfg.Volumes, vol)
				case 'e':
					ev, hasAssign := parseEnvAssignment(arg)
					if !hasAssign {
						warnings = append(warnings, fmt.Sprintf("Environment variable %q has no '=value'; defaulting to empty value in Compose YAML.", ev.Key))
					}
					cfg.Environment = append(cfg.Environment, ev)
				case 'm':
					cfg.MemoryLimit = strings.TrimSpace(arg)
				case 'c':
					shares, err := strconv.Atoi(strings.TrimSpace(arg))
					if err != nil {
						return models.CLIParseResult{}, fmt.Errorf("invalid -c value %q: %w", arg, err)
					}
					cfg.CPUShares = shares
				default:
					addUnsupported(shortFlag, arg, true)
				}
				break // consumed rest of short cluster
			}

			// Short boolean flag
			switch ch {
			case 'd':
				// Supported detach flag (Compose runs detached by default).
			default:
				addUnsupported(shortFlag, "", false)
			}
		}
	}

	if !imageFound && idx < len(tokens) {
		img, tag := splitImageAndTag(tokens[idx])
		cfg.Image = img
		if tag == "" && !strings.Contains(img, "@") {
			cfg.Tag = "latest"
		} else {
			cfg.Tag = tag
		}
		imageFound = true
		idx++
	}

	if !imageFound || strings.TrimSpace(cfg.Image) == "" {
		return models.CLIParseResult{}, errors.New("missing container image in docker run command")
	}

	if idx < len(tokens) {
		cfg.Command = append(cfg.Command, tokens[idx:]...)
	}

	if cfg.ContainerName != "" {
		cfg.Name = sanitizeServiceName(cfg.ContainerName, "", cfg.Image)
		cfg.Title = cfg.ContainerName
	} else {
		cfg.Name = sanitizeServiceName("", "", cfg.Image)
		cfg.Title = cfg.Name
	}
	cfg.ID = cfg.Name

	composeYAML, err := e.GenerateCompose(cfg)
	if err != nil {
		return models.CLIParseResult{}, err
	}
	cfg.ComposeYAML = composeYAML

	return models.CLIParseResult{
		Config:           cfg,
		ComposeYAML:      composeYAML,
		UnsupportedFlags: unsupportedFlags,
		Warnings:         warnings,
	}, nil
}

func tokenizeDockerCLI(input string) ([]string, error) {
	s := strings.ReplaceAll(input, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("docker command cannot be empty")
	}

	var tokens []string
	var cur strings.Builder
	inTok := false
	inSingle := false
	inDouble := false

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
			if ch == '`' {
				return nil, errors.New("shell backtick command substitution is not permitted in docker run input")
			}
			if ch == '$' && i+1 < len(s) && s[i+1] == '(' {
				return nil, errors.New("shell command substitution '$(...)' is not permitted in docker run input")
			}
			if ch == '\\' {
				if i+1 >= len(s) {
					return nil, errors.New("trailing backslash inside double quotes")
				}
				next := s[i+1]
				if next == '\n' {
					// Line continuation inside double quotes.
					i++
					continue
				}
				if next == '"' || next == '\\' || next == '$' || next == '`' {
					cur.WriteByte(next)
					i++
					continue
				}
				cur.WriteByte('\\')
				continue
			}
			if ch == '"' {
				inDouble = false
				continue
			}
			cur.WriteByte(ch)
			continue
		}

		// Outside quotes: strictly reject shell chaining, redirection, and command substitution.
		switch ch {
		case ';', '|', '&', '>', '<', '`':
			return nil, fmt.Errorf("shell operator %q is not permitted in docker run input", string(ch))
		case '$':
			if i+1 < len(s) && s[i+1] == '(' {
				return nil, errors.New("shell command substitution '$(...)' is not permitted in docker run input")
			}
			inTok = true
			cur.WriteByte(ch)
		case '\\':
			if i+1 >= len(s) {
				return nil, errors.New("trailing backslash in docker run command")
			}
			if s[i+1] == '\n' {
				// Line continuation: treat as token separator if already building token, else skip.
				if inTok {
					tokens = append(tokens, cur.String())
					cur.Reset()
					inTok = false
				}
				i++
				continue
			}
			inTok = true
			cur.WriteByte(s[i+1])
			i++
		case '\n':
			if strings.TrimSpace(s[i+1:]) != "" {
				return nil, errors.New("newline-chained commands are not permitted; use '\\' for multi-line continuation")
			}
			if inTok {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inTok = false
			}
		case ' ', '\t':
			if inTok {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inTok = false
			}
		case '\'':
			inTok = true
			inSingle = true
		case '"':
			inTok = true
			inDouble = true
		default:
			inTok = true
			cur.WriteByte(ch)
		}
	}

	if inSingle || inDouble {
		return nil, errors.New("unclosed quote in docker run command")
	}
	if inTok {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func parseMountSpec(raw string) (models.VolumeMapping, []string, bool, error) {
	parts := strings.Split(raw, ",")
	var vm models.VolumeMapping
	var warnings []string
	mountType := "bind"

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, hasEq := strings.Cut(part, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)

		switch k {
		case "type":
			mountType = strings.ToLower(v)
			if mountType != "bind" && mountType != "volume" && mountType != "tmpfs" {
				return vm, nil, false, fmt.Errorf("unsupported mount type %q", v)
			}
		case "source", "src":
			vm.HostPath = v
		case "target", "dst", "destination":
			vm.ContainerPath = v
		case "readonly", "ro":
			if !hasEq {
				vm.ReadOnly = true
			} else {
				b, err := parseOptionalBool(k, v)
				if err != nil {
					return vm, nil, false, err
				}
				vm.ReadOnly = b
			}
		default:
			warnings = append(warnings, fmt.Sprintf("Mount option %q is not represented in basic volume fields.", part))
		}
	}

	if vm.ContainerPath == "" {
		return vm, nil, false, errors.New("--mount requires target/dst/destination")
	}
	if mountType == "tmpfs" {
		warnings = append(warnings, fmt.Sprintf("--mount type=tmpfs for %q is not represented in bind volume fields.", vm.ContainerPath))
		return vm, warnings, true, nil
	}
	return vm, warnings, false, nil
}

func parseOptionalBool(flag, val string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q for %s", val, flag)
	}
}
