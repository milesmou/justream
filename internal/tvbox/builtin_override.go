package tvbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// BuiltinCineFlowSourcesEnv points to a self-hosted JSON list that replaces
	// the embedded CineFlow sites without shipping a new build. Leave it unset
	// to keep using the embedded list.
	BuiltinCineFlowSourcesEnv = "JUSTREAM_CINEFLOW_SITES_URL"

	builtinCineFlowOverrideFile = "builtin-cineflow.json"
	builtinCineFlowMaxBytes     = 64 << 10
	builtinCineFlowMaxSites     = 64
	builtinCineFlowFetchTimeout = 5 * time.Second
)

// BuiltinCineFlowList is the JSON document accepted by the built-in source
// override (file or remote URL).
type BuiltinCineFlowList struct {
	SchemaVersion int                   `json:"schemaVersion,omitempty"`
	Revision      int                   `json:"revision,omitempty"`
	UpdatedAt     string                `json:"updatedAt,omitempty"`
	Sites         []BuiltinCineFlowSite `json:"sites"`
}

// BuiltinCineFlowSite is one source in a remotely managed CineFlow list.
type BuiltinCineFlowSite struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	API  string `json:"api"`
}

func parseBuiltinCineFlowList(raw []byte) ([]builtinSiteSpec, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty built-in source list")
	}
	if len(raw) > builtinCineFlowMaxBytes {
		return nil, fmt.Errorf("built-in source list exceeds %d bytes", builtinCineFlowMaxBytes)
	}
	var doc BuiltinCineFlowList
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.SchemaVersion < 0 || doc.SchemaVersion > 1 {
		return nil, fmt.Errorf("unsupported built-in source schema version %d", doc.SchemaVersion)
	}
	specs := make([]builtinSiteSpec, len(doc.Sites))
	for i, site := range doc.Sites {
		specs[i] = builtinSiteSpec{key: site.Key, name: site.Name, api: site.API}
	}
	return validateBuiltinCineFlowSpecs(specs)
}

func validateBuiltinCineFlowSpecs(in []builtinSiteSpec) ([]builtinSiteSpec, error) {
	if len(in) == 0 {
		return nil, errors.New("built-in source list has no sites")
	}
	if len(in) > builtinCineFlowMaxSites {
		return nil, fmt.Errorf("built-in source list has more than %d sites", builtinCineFlowMaxSites)
	}
	seen := make(map[string]bool, len(in))
	out := make([]builtinSiteSpec, 0, len(in))
	for i, s := range in {
		s.key = strings.TrimSpace(s.key)
		s.name = strings.TrimSpace(s.name)
		s.api = strings.TrimSpace(s.api)
		if s.key == "" || s.name == "" {
			return nil, fmt.Errorf("site %d needs key and name", i+1)
		}
		if !isHTTP(s.api) {
			return nil, fmt.Errorf("site %q needs an http(s) api", s.key)
		}
		if seen[s.key] {
			return nil, fmt.Errorf("duplicate site key %q", s.key)
		}
		seen[s.key] = true
		out = append(out, s)
	}
	return out, nil
}

func (c *Client) loadBuiltinCineFlow(ctx context.Context) *LoadedConfig {
	cachePath := ""
	if strings.TrimSpace(c.cfg.ProfileDir) != "" {
		cachePath = filepath.Join(c.cfg.ProfileDir, builtinCineFlowOverrideFile)
	}
	if rawURL := strings.TrimSpace(os.Getenv(BuiltinCineFlowSourcesEnv)); rawURL != "" {
		fctx, cancel := context.WithTimeout(ctx, builtinCineFlowFetchTimeout)
		raw, _, err := c.do(fctx, http.MethodGet, rawURL, nil, nil, c.ua, builtinCineFlowMaxBytes)
		cancel()
		if err == nil {
			if specs, perr := parseBuiltinCineFlowList(raw); perr == nil {
				if cachePath != "" {
					_ = writeBuiltinOverride(cachePath, raw)
				}
				return builtinCineFlowConfigFromSpecs(specs)
			}
		}
	}
	if cachePath != "" {
		if raw, err := os.ReadFile(cachePath); err == nil {
			if specs, perr := parseBuiltinCineFlowList(raw); perr == nil {
				return builtinCineFlowConfigFromSpecs(specs)
			}
		}
	}
	return BuiltinCineFlowConfig()
}

func writeBuiltinOverride(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), builtinCineFlowOverrideFile+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(raw)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// SaveBuiltinCineFlowOverride atomically replaces the local CineFlow source
// list used when JUSTREAM_CINEFLOW_SITES_URL is not configured. Revision 0
// advances the existing local revision. The returned document contains the
// normalized sites, revision and timestamp that were written.
func SaveBuiltinCineFlowOverride(profileDir string, doc BuiltinCineFlowList) (BuiltinCineFlowList, error) {
	profileDir = strings.TrimSpace(profileDir)
	if profileDir == "" {
		return BuiltinCineFlowList{}, errors.New("CineFlow profile directory is empty")
	}
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = 1
	}
	if doc.SchemaVersion != 1 {
		return BuiltinCineFlowList{}, fmt.Errorf("unsupported built-in source schema version %d", doc.SchemaVersion)
	}
	specs := make([]builtinSiteSpec, len(doc.Sites))
	for i, site := range doc.Sites {
		specs[i] = builtinSiteSpec{key: site.Key, name: site.Name, api: site.API}
	}
	specs, err := validateBuiltinCineFlowSpecs(specs)
	if err != nil {
		return BuiltinCineFlowList{}, err
	}
	doc.Sites = make([]BuiltinCineFlowSite, len(specs))
	for i, spec := range specs {
		doc.Sites[i] = BuiltinCineFlowSite{Key: spec.key, Name: spec.name, API: spec.api}
	}
	if doc.Revision == 0 {
		doc.Revision = localBuiltinRevision(filepath.Join(profileDir, builtinCineFlowOverrideFile)) + 1
	}
	if strings.TrimSpace(doc.UpdatedAt) == "" {
		doc.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return BuiltinCineFlowList{}, err
	}
	raw = append(raw, '\n')
	if _, err := parseBuiltinCineFlowList(raw); err != nil {
		return BuiltinCineFlowList{}, err
	}
	if err := writeBuiltinOverride(filepath.Join(profileDir, builtinCineFlowOverrideFile), raw); err != nil {
		return BuiltinCineFlowList{}, err
	}
	return doc, nil
}

func localBuiltinRevision(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var doc struct {
		Revision int `json:"revision"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Revision < 0 {
		return 0
	}
	return doc.Revision
}
