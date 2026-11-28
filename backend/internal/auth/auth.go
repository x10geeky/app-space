package auth

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"

	"ugos-appstore/backend/internal/models"
)

// MaskedPlaceholder replaces sensitive values when secrets must be redacted.
const MaskedPlaceholder = "********"

// User represents the authenticated UGOS or local development identity.
type User struct {
	Username      string `json:"username"`
	Role          string `json:"role"`
	IsAdmin       bool   `json:"isAdmin"`
	AuthMode      string `json:"authMode"`
	Authenticated bool   `json:"authenticated"`
}

// Adapter resolves UGOS session headers/cookies and enforces admin authorization.
type Adapter struct {
	mode       string
	adminToken string
}

// NewAdapter creates an Adapter configured from UGOS_AUTH_MODE and UGOS_ADMIN_TOKEN.
func NewAdapter() *Adapter {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("UGOS_AUTH_MODE")))
	if mode == "" {
		mode = "auto"
	}
	return &Adapter{
		mode:       mode,
		adminToken: strings.TrimSpace(os.Getenv("UGOS_ADMIN_TOKEN")),
	}
}

// NewAdapterWithConfig creates an Adapter with explicit mode and optional bearer token.
func NewAdapterWithConfig(mode, adminToken string) *Adapter {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = "auto"
	}
	return &Adapter{
		mode:       m,
		adminToken: strings.TrimSpace(adminToken),
	}
}

// Resolve extracts the caller identity from UGOS headers, cookies, or Bearer token.
// Returns (User, httpStatusError, message) where httpStatusError != 0 indicates an auth failure (401).
func (a *Adapter) Resolve(r *http.Request) (User, int, string) {
	headerUser := strings.TrimSpace(r.Header.Get("X-UGOS-User"))
	headerRole := strings.TrimSpace(r.Header.Get("X-UGOS-Role"))
	bearer := extractBearerToken(r.Header.Get("Authorization"))

	cookieUser := readCookie(r, "ugos_user")
	cookieRole := readCookie(r, "ugos_role")
	cookieToken := readCookie(r, "ugos_token")

	user := firstNonEmpty(headerUser, cookieUser)
	role := firstNonEmpty(headerRole, cookieRole)
	token := firstNonEmpty(bearer, cookieToken)

	// Validate Bearer / cookie token if provided.
	tokenMatchedAdmin := false
	if token != "" {
		if a.adminToken != "" {
			if subtle.ConstantTimeCompare([]byte(token), []byte(a.adminToken)) != 1 {
				return User{}, http.StatusUnauthorized, "invalid bearer authorization token"
			}
			tokenMatchedAdmin = true
		} else if user == "" && role == "" {
			// Without UGOS_ADMIN_TOKEN or proxy identity headers, do not blindly trust arbitrary tokens.
			return User{}, http.StatusUnauthorized, "bearer token validation is not configured"
		}
	}

	// If explicit UGOS role header/cookie is present, always enforce it strictly.
	if role != "" {
		normRole := strings.ToLower(role)
		isAdmin := isAdminRole(normRole)
		if user == "" {
			if isAdmin {
				user = "admin"
			} else {
				user = "ugos-user"
			}
		}
		return User{
			Username:      user,
			Role:          normRole,
			IsAdmin:       isAdmin,
			AuthMode:      a.mode,
			Authenticated: true,
		}, 0, ""
	}

	// If token matched configured UGOS_ADMIN_TOKEN and no non-admin role overrode it.
	if tokenMatchedAdmin {
		if user == "" {
			user = "admin"
		}
		return User{
			Username:      user,
			Role:          "admin",
			IsAdmin:       true,
			AuthMode:      a.mode,
			Authenticated: true,
		}, 0, ""
	}

	// If X-UGOS-User is supplied without X-UGOS-Role, do not elevate arbitrary usernames to admin.
	if user != "" {
		if a.mode != "strict" && a.mode != "ugos" && isAdminUsername(user) {
			return User{
				Username:      user,
				Role:          "admin",
				IsAdmin:       true,
				AuthMode:      a.mode,
				Authenticated: true,
			}, 0, ""
		}
		return User{
			Username:      user,
			Role:          "viewer",
			IsAdmin:       false,
			AuthMode:      a.mode,
			Authenticated: true,
		}, 0, ""
	}

	// No session headers or tokens present.
	if a.mode == "strict" || a.mode == "ugos" {
		return User{}, http.StatusUnauthorized, "UGOS authentication credentials required"
	}

	// Safe local dev fallback when running outside UGOS App Center reverse proxy.
	devUser := strings.TrimSpace(os.Getenv("UGOS_DEV_USER"))
	if devUser == "" {
		devUser = "local-admin"
	}
	return User{
		Username:      devUser,
		Role:          "admin",
		IsAdmin:       true,
		AuthMode:      "dev",
		Authenticated: true,
	}, 0, ""
}

// Authorize checks whether the request has valid authentication and, if requireAdmin is true, admin privileges.
func (a *Adapter) Authorize(r *http.Request, requireAdmin bool) (User, int, string) {
	u, status, msg := a.Resolve(r)
	if status != 0 {
		return u, status, msg
	}
	if requireAdmin && !u.IsAdmin {
		return u, http.StatusForbidden, "administrator privileges required for this operation"
	}
	return u, 0, ""
}

// WriteAuthError writes a structured JSON authentication/authorization error response.
func WriteAuthError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": message,
	})
}

func isAdminRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin", "administrator", "root", "superadmin":
		return true
	default:
		return false
	}
}

func isAdminUsername(username string) bool {
	switch strings.ToLower(strings.TrimSpace(username)) {
	case "admin", "administrator", "root":
		return true
	default:
		return false
	}
}

func extractBearerToken(header string) string {
	h := strings.TrimSpace(header)
	if len(h) < 7 {
		return ""
	}
	if !strings.EqualFold(h[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[7:])
}

func readCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// IsSecretKey returns true if an environment variable key likely holds sensitive credentials.
func IsSecretKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	// Avoid false positives on standard non-secret container vars.
	switch upper {
	case "PUID", "PGID", "TZ", "PUBLIC_URL", "PUBLIC_HOST", "KEYMAP":
		return false
	}
	secretMarkers := []string{
		"PASSWORD",
		"PASSWD",
		"SECRET",
		"TOKEN",
		"API_KEY",
		"APIKEY",
		"ACCESS_KEY",
		"PRIVATE_KEY",
		"AUTH_KEY",
		"ENCRYPTION_KEY",
		"SIGNING_KEY",
		"JWT_KEY",
		"DB_PASS",
		"MYSQL_ROOT",
		"POSTGRES_PASS",
		"ADMIN_PASS",
		"ADMIN_PWD",
	}
	for _, marker := range secretMarkers {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return strings.HasSuffix(upper, "_PASS") || strings.HasSuffix(upper, "_PWD") || strings.HasSuffix(upper, "_KEY")
}

// MaskSecretValue masks a non-empty secret string for safe display or logging.
func MaskSecretValue(val string) string {
	if val == "" {
		return ""
	}
	return MaskedPlaceholder
}

// MarkSecretEnvVars marks IsSecret=true on EnvVars whose keys look sensitive without altering values.
func MarkSecretEnvVars(envs []models.EnvVar) []models.EnvVar {
	out := make([]models.EnvVar, len(envs))
	for i, env := range envs {
		if !env.IsSecret && IsSecretKey(env.Key) {
			env.IsSecret = true
		}
		out[i] = env
	}
	return out
}

// MaskEnvVars returns a copy of envs with secret values masked.
func MaskEnvVars(envs []models.EnvVar) []models.EnvVar {
	out := make([]models.EnvVar, len(envs))
	for i, env := range envs {
		if env.IsSecret || IsSecretKey(env.Key) {
			env.IsSecret = true
			env.Value = MaskSecretValue(env.Value)
		}
		out[i] = env
	}
	return out
}

var composeSecretLinePattern = regexp.MustCompile(`(?i)([A-Z0-9_]*(?:PASSWORD|PASSWD|SECRET|TOKEN|API_KEY|APIKEY|ACCESS_KEY|PRIVATE_KEY|AUTH_KEY|ENCRYPTION_KEY|SIGNING_KEY|DB_PASS|_PASS|_PWD|_KEY)\s*[:=]\s*)(["']?)([^"'\r\n#]+)(["']?)`)

// MaskComposeSecrets redacts sensitive environment values inside Compose YAML text.
func MaskComposeSecrets(yamlStr string) string {
	if yamlStr == "" {
		return ""
	}
	return composeSecretLinePattern.ReplaceAllStringFunc(yamlStr, func(match string) string {
		sub := composeSecretLinePattern.FindStringSubmatch(match)
		if len(sub) != 5 {
			return match
		}
		if strings.TrimSpace(sub[3]) == "" {
			return match
		}
		return sub[1] + sub[2] + MaskedPlaceholder + sub[4]
	})
}

// MaskAppConfig returns a copy of AppConfig with secret env values and Compose YAML secrets masked.
func MaskAppConfig(cfg models.AppConfig) models.AppConfig {
	masked := cfg
	masked.Environment = MaskEnvVars(cfg.Environment)
	masked.ComposeYAML = MaskComposeSecrets(cfg.ComposeYAML)
	return masked
}

// MaskInstalledApp returns a copy of InstalledApp with secrets redacted for unprivileged viewers.
func MaskInstalledApp(app models.InstalledApp) models.InstalledApp {
	masked := app
	masked.Config = MaskAppConfig(app.Config)
	masked.ComposeYAML = MaskComposeSecrets(app.ComposeYAML)
	return masked
}

var detailSecretPattern = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:PASSWORD|PASSWD|SECRET|TOKEN|KEY|PWD)\s*[:=]\s*)([^\s,;]+)`)

// SanitizeAuditDetails strips potential secret values before writing audit log details.
func SanitizeAuditDetails(details string) string {
	if details == "" {
		return ""
	}
	return detailSecretPattern.ReplaceAllString(details, "${1}"+MaskedPlaceholder)
}
