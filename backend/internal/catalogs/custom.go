package catalogs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"ugos-appstore/backend/internal/models"
)

// ValidateRepoURL ensures a catalog repository URL uses http:// or https:// with a valid host
// and rejects unsafe schemes (file://, javascript:, ftp://, data:, etc.).
func ValidateRepoURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return errors.New("repository URL must not be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return errors.New("repository URL contains invalid control characters")
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid repository URL: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q: only http:// and https:// are allowed", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("repository URL must include a valid hostname")
	}
	if u.User != nil {
		return errors.New("repository URL must not embed credentials")
	}
	return nil
}

type customAppEntry struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Title         string                 `json:"title"`
	Description   string                 `json:"description"`
	Category      string                 `json:"category"`
	Publisher     string                 `json:"publisher"`
	Version       string                 `json:"version"`
	Image         string                 `json:"image"`
	Tag           string                 `json:"tag"`
	IconURL       string                 `json:"iconUrl"`
	IconAlt       string                 `json:"icon"`
	WebUIPort     int                    `json:"webUiPort"`
	WebUIPath     string                 `json:"webUiPath"`
	NetworkMode   string                 `json:"networkMode"`
	Architectures []string               `json:"architectures"`
	Ports         []models.PortMapping   `json:"ports"`
	Volumes       []models.VolumeMapping `json:"volumes"`
	Environment   []models.EnvVar        `json:"environment"`
	RestartPolicy string                 `json:"restartPolicy"`
	ShmSize       string                 `json:"shmSize,omitempty"`
	SecurityOpt   []string               `json:"securityOpt,omitempty"`
	Documentation string                 `json:"documentation"`
	Instructions  string                 `json:"instructions"`
}

func (m *Manager) fetchCustom(ctx context.Context, src models.CatalogSource) ([]models.CatalogApp, error) {
	raw, err := m.fetchURL(ctx, src.URL)
	if err != nil {
		return nil, err
	}
	apps, err := parseCustomCatalogJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("parse custom catalog %q: %w", src.Name, err)
	}
	return apps, nil
}

func parseCustomCatalogJSON(raw []byte) ([]models.CatalogApp, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("empty response body")
	}

	var entries []customAppEntry
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
			return nil, fmt.Errorf("invalid JSON array: %w", err)
		}
		return convertCustomEntries(entries)
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil, fmt.Errorf("invalid JSON object: %w", err)
	}

	for _, key := range []string{"apps", "items", "catalog", "data"} {
		rawList, ok := obj[key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(rawList, &entries); err != nil {
			return nil, fmt.Errorf("invalid %q array: %w", key, err)
		}
		return convertCustomEntries(entries)
	}

	return nil, errors.New("unrecognized custom catalog JSON schema: expected array or object with 'apps' list")
}

func convertCustomEntries(entries []customAppEntry) ([]models.CatalogApp, error) {
	apps := make([]models.CatalogApp, 0, len(entries))
	for i, e := range entries {
		name := strings.TrimSpace(e.Name)
		title := strings.TrimSpace(e.Title)
		image := strings.TrimSpace(e.Image)
		if name == "" && title == "" && image == "" {
			return nil, fmt.Errorf("catalog entry %d missing name, title, and image", i)
		}
		if image == "" {
			return nil, fmt.Errorf("catalog entry %d (%s) missing docker image", i, name+title)
		}
		if name == "" {
			name = sanitizeSlug(title)
		}
		icon := strings.TrimSpace(e.IconURL)
		if icon == "" {
			icon = strings.TrimSpace(e.IconAlt)
		}
		apps = append(apps, models.CatalogApp{
			ID:            strings.TrimSpace(e.ID),
			Name:          name,
			Title:         title,
			Description:   strings.TrimSpace(e.Description),
			Category:      strings.TrimSpace(e.Category),
			Publisher:     strings.TrimSpace(e.Publisher),
			Version:       strings.TrimSpace(e.Version),
			Image:         image,
			Tag:           strings.TrimSpace(e.Tag),
			IconURL:       icon,
			WebUIPort:     e.WebUIPort,
			WebUIPath:     strings.TrimSpace(e.WebUIPath),
			NetworkMode:   strings.TrimSpace(e.NetworkMode),
			Architectures: e.Architectures,
			Ports:         e.Ports,
			Volumes:       e.Volumes,
			Environment:   e.Environment,
			RestartPolicy: strings.TrimSpace(e.RestartPolicy),
			ShmSize:       strings.TrimSpace(e.ShmSize),
			SecurityOpt:   e.SecurityOpt,
			Documentation: strings.TrimSpace(e.Documentation),
			Instructions:  strings.TrimSpace(e.Instructions),
		})
	}
	return apps, nil
}
