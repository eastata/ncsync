package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"ncsync/internal/resource"
)

const (
	configSchemaVersion = 2
	maxConfigBytes      = 1 << 20
	minimumMemoryBudget = 256 << 20
	defaultMemoryBudget = 1 << 30
)

// PushMode selects how the continuous controller uses optional Client Push.
// Current production configuration defaults to auto; the explicit variants
// remain useful to isolated scheduler tests and runtime composition.
type PushMode string

const (
	PushModeOff      PushMode = "off"
	PushModeAuto     PushMode = "auto"
	PushModeRequired PushMode = "required"
)

// Source identifies the remote account and the secret-file reference. Password
// material is deliberately not part of a configuration generation.
type Source struct {
	URL        string
	Account    string
	Root       string
	SecretFile string
}

// Volume describes the intended service filesystem. Step 2.2 proves that the
// identity is actually mounted before any operation that can mutate it.
type Volume struct {
	Root     string
	Identity string
}

// StorageMode identifies the explicitly selected backing storage policy.
type StorageMode string

const (
	StorageModeDedicated StorageMode = "dedicated"
	StorageModeDirectory StorageMode = "directory"
)

// StorageSettings select the storage root and, for dedicated mode only, its
// independently provisioned mount identity.
type StorageSettings struct {
	Mode          StorageMode
	Root          string
	MountIdentity string
}

// Policy contains decisions that can affect mirror ownership or deletion.
type Policy struct {
	DeleteRemote bool
}

// MemoryProfile contains values derived from a total service memory budget.
// The Go limit is a soft runtime limit, not an RSS or container-memory cap.
type MemoryProfile struct {
	BudgetBytes            int64
	GoMemoryLimitBytes     int64
	SQLiteCacheTargetBytes int64
}

// ResourceSettings contains optional ceilings. Zero means allocation-aware
// automatic behavior for CPU and concurrency, or unlimited bandwidth.
type ResourceSettings struct {
	CPULimit              float64
	WorkerLimit           int
	HTTPRequestLimit      int
	TCPConnectionLimit    int
	NetworkBytesPerSecond int64
	AuditBytesPerSecond   int64
}

// Generation is a validated, immutable-by-interface snapshot. Its fields are
// private; accessors return values so later runtime components cannot mutate the
// generation observed by another component.
type Generation struct {
	schemaVersion            int
	source                   Source
	storage                  StorageSettings
	storageMountIdentitySet  bool
	policy                   Policy
	memory                   MemoryProfile
	resources                ResourceSettings
	goMemoryLimitWasExplicit bool
}

func (g Generation) SchemaVersion() int       { return g.schemaVersion }
func (g Generation) Source() Source           { return g.source }
func (g Generation) Storage() StorageSettings { return g.storage }

// Volume is retained as an internal adapter for the dedicated-only guard
// implementation until its mode-aware session API is introduced.
func (g Generation) Volume() Volume {
	return Volume{Root: g.storage.Root, Identity: g.storage.MountIdentity}
}
func (g Generation) Policy() Policy              { return g.policy }
func (g Generation) Memory() MemoryProfile       { return g.memory }
func (g Generation) Resources() ResourceSettings { return g.resources }

// ResourceRequest maps the immutable configuration generation to the runtime
// admission planner without exposing mutable internal state.
func (g Generation) ResourceRequest() resource.Requested {
	return resource.Requested{
		MemoryBudgetBytes:     g.memory.BudgetBytes,
		GoMemoryLimitBytes:    explicitGoMemoryLimit(g),
		CPULimit:              g.resources.CPULimit,
		WorkerLimit:           g.resources.WorkerLimit,
		HTTPRequestLimit:      g.resources.HTTPRequestLimit,
		TCPConnectionLimit:    g.resources.TCPConnectionLimit,
		NetworkBytesPerSecond: g.resources.NetworkBytesPerSecond,
		AuditBytesPerSecond:   g.resources.AuditBytesPerSecond,
	}
}

func explicitGoMemoryLimit(g Generation) int64 {
	if g.goMemoryLimitWasExplicit {
		return g.memory.GoMemoryLimitBytes
	}
	return 0
}

// LoadGeneration loads defaults, an optional versioned JSON file, and explicit
// NC_* environment overrides in that precedence order. The environment is
// snapshotted once so a generation is internally consistent.
func LoadGeneration(configPath string) (Generation, error) {
	return loadGeneration(configPath, os.Environ())
}

type fileConfig struct {
	SchemaVersion *int           `json:"schema_version"`
	Source        *fileSource    `json:"source"`
	Storage       *fileStorage   `json:"storage"`
	Policy        *filePolicy    `json:"policy"`
	Resources     *fileResources `json:"resources"`
}

type fileSource struct {
	URL        *string `json:"url"`
	Account    *string `json:"account"`
	Root       *string `json:"root"`
	SecretFile *string `json:"secret_file"`
}

type fileStorage struct {
	Mode          *string `json:"mode"`
	Root          *string `json:"root"`
	MountIdentity *string `json:"mount_identity"`
}

type filePolicy struct {
	DeleteRemote *bool `json:"delete_remote"`
}

type fileResources struct {
	MemoryBudget       *byteSize `json:"memory_budget"`
	GoMemoryLimit      *byteSize `json:"go_memory_limit"`
	CPULimit           *float64  `json:"cpu_limit"`
	WorkerLimit        *int      `json:"worker_limit"`
	HTTPRequestLimit   *int      `json:"http_request_limit"`
	TCPConnectionLimit *int      `json:"tcp_connection_limit"`
	NetworkBandwidth   *byteRate `json:"network_bandwidth"`
	AuditBandwidth     *byteRate `json:"audit_bandwidth"`
}

type byteSize int64

type byteRate int64

func (b *byteSize) UnmarshalJSON(data []byte) error {
	var raw string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &raw); err != nil {
			return errors.New("memory_budget must be a byte count or size string")
		}
	} else {
		raw = string(data)
	}
	value, err := parseByteSize(raw)
	if err != nil {
		return errors.New("memory_budget must be a positive byte count or use B, KiB, MiB, or GiB")
	}
	*b = byteSize(value)
	return nil
}

func (b *byteRate) UnmarshalJSON(data []byte) error {
	var raw string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &raw); err != nil {
			return errors.New("network_bandwidth must be a byte rate or unlimited")
		}
	} else {
		raw = string(data)
	}
	value, err := parseByteRate(raw)
	if err != nil {
		return errors.New("network_bandwidth must be unlimited or a positive byte rate ending in /s")
	}
	*b = byteRate(value)
	return nil
}

func loadGeneration(configPath string, environ []string) (Generation, error) {
	g := Generation{
		schemaVersion: configSchemaVersion,
		policy:        Policy{DeleteRemote: false},
		memory:        deriveMemoryProfile(defaultMemoryBudget),
	}
	if configPath != "" {
		data, err := readConfig(configPath)
		if err != nil {
			return Generation{}, err
		}
		if err := rejectDuplicateJSONKeys(data); err != nil {
			return Generation{}, err
		}
		var file fileConfig
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&file); err != nil {
			return Generation{}, errors.New("configuration has invalid JSON syntax or field types")
		}
		if err := ensureJSONEOF(decoder); err != nil {
			return Generation{}, err
		}
		if file.SchemaVersion == nil {
			return Generation{}, errors.New("configuration requires schema_version")
		}
		if *file.SchemaVersion != configSchemaVersion {
			return Generation{}, fmt.Errorf("unsupported configuration schema_version %d", *file.SchemaVersion)
		}
		if file.Source != nil {
			applyString(&g.source.URL, file.Source.URL)
			applyString(&g.source.Account, file.Source.Account)
			applyString(&g.source.Root, file.Source.Root)
			applyString(&g.source.SecretFile, file.Source.SecretFile)
		}
		if file.Storage != nil {
			if file.Storage.Mode != nil {
				g.storage.Mode = StorageMode(*file.Storage.Mode)
			}
			applyString(&g.storage.Root, file.Storage.Root)
			if file.Storage.MountIdentity != nil {
				g.storage.MountIdentity = *file.Storage.MountIdentity
				g.storageMountIdentitySet = true
			}
		}
		if file.Policy != nil && file.Policy.DeleteRemote != nil {
			g.policy.DeleteRemote = *file.Policy.DeleteRemote
		}
		if file.Resources != nil && file.Resources.MemoryBudget != nil {
			g.memory.BudgetBytes = int64(*file.Resources.MemoryBudget)
		}
		if file.Resources != nil && file.Resources.GoMemoryLimit != nil {
			g.memory.GoMemoryLimitBytes = int64(*file.Resources.GoMemoryLimit)
			g.goMemoryLimitWasExplicit = true
		}
		if file.Resources != nil {
			if file.Resources.CPULimit != nil {
				g.resources.CPULimit = *file.Resources.CPULimit
			}
			if file.Resources.WorkerLimit != nil {
				g.resources.WorkerLimit = *file.Resources.WorkerLimit
			}
			if file.Resources.HTTPRequestLimit != nil {
				g.resources.HTTPRequestLimit = *file.Resources.HTTPRequestLimit
			}
			if file.Resources.TCPConnectionLimit != nil {
				g.resources.TCPConnectionLimit = *file.Resources.TCPConnectionLimit
			}
			if file.Resources.NetworkBandwidth != nil {
				g.resources.NetworkBytesPerSecond = int64(*file.Resources.NetworkBandwidth)
			}
			if file.Resources.AuditBandwidth != nil {
				g.resources.AuditBytesPerSecond = int64(*file.Resources.AuditBandwidth)
			}
			if file.Resources.CPULimit != nil && (*file.Resources.CPULimit <= 0 || math.IsNaN(*file.Resources.CPULimit) || math.IsInf(*file.Resources.CPULimit, 0)) {
				return Generation{}, errors.New("resources.cpu_limit must be a finite positive quota")
			}
			if file.Resources.WorkerLimit != nil && *file.Resources.WorkerLimit < 1 {
				return Generation{}, errors.New("resources.worker_limit must be positive")
			}
			if file.Resources.HTTPRequestLimit != nil && *file.Resources.HTTPRequestLimit < 1 {
				return Generation{}, errors.New("resources.http_request_limit must be positive")
			}
			if file.Resources.TCPConnectionLimit != nil && *file.Resources.TCPConnectionLimit < 1 {
				return Generation{}, errors.New("resources.tcp_connection_limit must be positive")
			}
		}
	}

	if err := applyEnvironment(&g, environ); err != nil {
		return Generation{}, err
	}
	if err := validateGeneration(&g); err != nil {
		return Generation{}, err
	}
	return g, nil
}

func readConfig(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open configuration: %w", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	if len(data) > maxConfigBytes {
		return nil, fmt.Errorf("configuration exceeds %d bytes", maxConfigBytes)
	}
	return data, nil
}

func applyString(dst *string, value *string) {
	if value != nil {
		*dst = *value
	}
}

var environmentOverrides = map[string]func(*Generation, string) error{
	"NC_URL":         func(g *Generation, value string) error { g.source.URL = value; return nil },
	"NC_ACCOUNT":     func(g *Generation, value string) error { g.source.Account = value; return nil },
	"NC_REMOTE_ROOT": func(g *Generation, value string) error { g.source.Root = value; return nil },
	"NC_SECRET_FILE": func(g *Generation, value string) error { g.source.SecretFile = value; return nil },
	"NC_STORAGE_MODE": func(g *Generation, value string) error {
		mode := StorageMode(value)
		if mode != StorageModeDedicated && mode != StorageModeDirectory {
			return errors.New("NC_STORAGE_MODE must be dedicated or directory")
		}
		g.storage.Mode = mode
		return nil
	},
	"NC_STORAGE_ROOT": func(g *Generation, value string) error { g.storage.Root = value; return nil },
	"NC_STORAGE_MOUNT_IDENTITY": func(g *Generation, value string) error {
		g.storage.MountIdentity = value
		g.storageMountIdentitySet = true
		return nil
	},
	"NC_DELETE_REMOTE": func(g *Generation, value string) error {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return errors.New("NC_DELETE_REMOTE must be true or false")
		}
		g.policy.DeleteRemote = parsed
		return nil
	},
	"NC_MEMORY_BUDGET": func(g *Generation, value string) error {
		parsed, err := parseByteSize(value)
		if err != nil {
			return errors.New("NC_MEMORY_BUDGET must be a byte count or use B, KiB, MiB, or GiB")
		}
		g.memory.BudgetBytes = parsed
		return nil
	},
	"NC_GO_MEMORY_LIMIT": func(g *Generation, value string) error {
		parsed, err := parseByteSize(value)
		if err != nil {
			return errors.New("NC_GO_MEMORY_LIMIT must be a byte count or use B, KiB, MiB, or GiB")
		}
		g.memory.GoMemoryLimitBytes = parsed
		g.goMemoryLimitWasExplicit = true
		return nil
	},
	"NC_CPU_LIMIT": func(g *Generation, value string) error {
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil || parsed <= 0 || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return errors.New("NC_CPU_LIMIT must be a positive CPU quota")
		}
		g.resources.CPULimit = parsed
		return nil
	},
	"NC_WORKER_LIMIT": func(g *Generation, value string) error {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return errors.New("NC_WORKER_LIMIT must be a positive integer")
		}
		g.resources.WorkerLimit = parsed
		return nil
	},
	"NC_HTTP_REQUEST_LIMIT": func(g *Generation, value string) error {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return errors.New("NC_HTTP_REQUEST_LIMIT must be a positive integer")
		}
		g.resources.HTTPRequestLimit = parsed
		return nil
	},
	"NC_TCP_CONNECTION_LIMIT": func(g *Generation, value string) error {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return errors.New("NC_TCP_CONNECTION_LIMIT must be a positive integer")
		}
		g.resources.TCPConnectionLimit = parsed
		return nil
	},
	"NC_NETWORK_BANDWIDTH": func(g *Generation, value string) error {
		parsed, err := parseByteRate(value)
		if err != nil {
			return errors.New("NC_NETWORK_BANDWIDTH must be unlimited or a positive byte rate ending in /s")
		}
		g.resources.NetworkBytesPerSecond = parsed
		return nil
	},
	"NC_AUDIT_BANDWIDTH": func(g *Generation, value string) error {
		parsed, err := parseByteRate(value)
		if err != nil {
			return errors.New("NC_AUDIT_BANDWIDTH must be unlimited or a positive byte rate ending in /s")
		}
		g.resources.AuditBytesPerSecond = parsed
		return nil
	},
}

func applyEnvironment(g *Generation, environ []string) error {
	var errs []error
	seen := make(map[string]struct{})
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !strings.HasPrefix(key, "NC_") {
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			errs = append(errs, fmt.Errorf("environment override %s is specified more than once", key))
			continue
		}
		seen[key] = struct{}{}
		if key == "NC_APP_PASSWORD" {
			errs = append(errs, errors.New("NC_APP_PASSWORD is unsupported; configure NC_SECRET_FILE instead"))
			continue
		}
		if key == "NC_ONCE" {
			errs = append(errs, errors.New("NC_ONCE is unsupported; select sync-once explicitly"))
			continue
		}
		apply, known := environmentOverrides[key]
		if !known {
			errs = append(errs, fmt.Errorf("unknown environment override %s", key))
			continue
		}
		if strings.TrimSpace(value) == "" {
			errs = append(errs, fmt.Errorf("%s cannot be empty when explicitly set", key))
			continue
		}
		if err := apply(g, value); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func validateGeneration(g *Generation) error {
	var errs []error
	parsedURL, err := url.Parse(g.source.URL)
	if err != nil || parsedURL == nil || parsedURL.Scheme != "https" || parsedURL.Host == "" || parsedURL.User != nil || parsedURL.RawQuery != "" || parsedURL.ForceQuery || parsedURL.Fragment != "" {
		errs = append(errs, errors.New("source.url must be an https URL without userinfo, query, or fragment"))
	}
	if strings.TrimSpace(g.source.Account) == "" {
		errs = append(errs, errors.New("source.account is required"))
	}
	g.source.Root = strings.Trim(g.source.Root, "/")
	invalidRoot := g.source.Root == "." || path.IsAbs(g.source.Root)
	for _, segment := range strings.Split(g.source.Root, "/") {
		invalidRoot = invalidRoot || segment == ".."
	}
	if invalidRoot {
		errs = append(errs, errors.New("source.root must be a relative path within the account"))
	}
	if strings.TrimSpace(g.source.SecretFile) == "" || !filepath.IsAbs(g.source.SecretFile) {
		errs = append(errs, errors.New("source.secret_file must be an absolute path"))
	}
	if g.storage.Mode != StorageModeDedicated && g.storage.Mode != StorageModeDirectory {
		errs = append(errs, errors.New("storage.mode is required and must be dedicated or directory"))
	}
	if strings.TrimSpace(g.storage.Root) == "" || !filepath.IsAbs(g.storage.Root) {
		errs = append(errs, errors.New("storage.root must be an existing absolute directory other than /"))
	} else {
		g.storage.Root = filepath.Clean(g.storage.Root)
		if g.storage.Root == string(filepath.Separator) {
			errs = append(errs, errors.New("storage.root must be an existing absolute directory other than /"))
		} else if info, err := os.Stat(g.storage.Root); err != nil || !info.IsDir() {
			errs = append(errs, errors.New("storage.root must be an existing absolute directory other than /"))
		}
	}
	switch g.storage.Mode {
	case StorageModeDedicated:
		if strings.TrimSpace(g.storage.MountIdentity) == "" {
			errs = append(errs, errors.New("storage.mount_identity is required for dedicated mode and must be independently provisioned"))
		}
	case StorageModeDirectory:
		if g.storageMountIdentitySet {
			errs = append(errs, errors.New("storage.mount_identity is not valid for directory mode"))
		}
	}
	if g.memory.BudgetBytes < minimumMemoryBudget {
		errs = append(errs, fmt.Errorf("resources.memory_budget must be at least %d bytes (256 MiB)", minimumMemoryBudget))
	} else {
		profile := deriveMemoryProfile(g.memory.BudgetBytes)
		if g.goMemoryLimitWasExplicit {
			if g.memory.GoMemoryLimitBytes > profile.GoMemoryLimitBytes {
				errs = append(errs, errors.New("resources.go_memory_limit exceeds the derived limit for resources.memory_budget"))
			} else {
				profile.GoMemoryLimitBytes = g.memory.GoMemoryLimitBytes
			}
		}
		g.memory = profile
	}
	return errors.Join(errs...)
}

func deriveMemoryProfile(budget int64) MemoryProfile {
	reserve := budget / 4
	if reserve < 176<<20 {
		reserve = 176 << 20
	}
	return MemoryProfile{
		BudgetBytes:            budget,
		GoMemoryLimitBytes:     budget - reserve,
		SQLiteCacheTargetBytes: budget / 64,
	}
}

func parseByteSize(raw string) (int64, error) {
	value := strings.TrimSpace(raw)
	unit := int64(1)
	for _, sizeUnit := range []struct {
		suffix     string
		multiplier int64
	}{
		{suffix: "GiB", multiplier: 1 << 30},
		{suffix: "MiB", multiplier: 1 << 20},
		{suffix: "KiB", multiplier: 1 << 10},
		{suffix: "B", multiplier: 1},
	} {
		suffix, multiplier := sizeUnit.suffix, sizeUnit.multiplier
		if strings.HasSuffix(value, suffix) {
			unit = multiplier
			value = strings.TrimSpace(strings.TrimSuffix(value, suffix))
			break
		}
	}
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0, errors.New("invalid byte size")
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt64/unit {
		return 0, errors.New("invalid byte size")
	}
	return n * unit, nil
}

func parseByteRate(raw string) (int64, error) {
	value := strings.TrimSpace(raw)
	if strings.EqualFold(value, "unlimited") {
		return 0, nil
	}
	if !strings.HasSuffix(value, "/s") {
		return 0, errors.New("missing per-second unit")
	}
	return parseByteSize(strings.TrimSpace(strings.TrimSuffix(value, "/s")))
}

func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	first, err := decoder.Token()
	if err != nil {
		return errors.New("configuration is not valid JSON")
	}
	if first != json.Delim('{') {
		return errors.New("configuration must be a JSON object")
	}
	if err := scanJSONObject(decoder, "root"); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("configuration must contain exactly one JSON object")
	}
	return nil
}

var schemaKeys = map[string]map[string]string{
	"root": {
		"schema_version": "",
		"source":         "source",
		"storage":        "storage",
		"policy":         "policy",
		"resources":      "resources",
	},
	"source": {
		"url": "", "account": "", "root": "", "secret_file": "",
	},
	"storage": {
		"mode": "", "root": "", "mount_identity": "",
	},
	"policy": {
		"delete_remote": "",
	},
	"resources": {
		"memory_budget": "", "go_memory_limit": "", "cpu_limit": "",
		"worker_limit": "", "http_request_limit": "", "tcp_connection_limit": "",
		"network_bandwidth": "", "audit_bandwidth": "",
	},
}

func scanJSONObject(decoder *json.Decoder, schema string) error {
	keys := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return errors.New("configuration is not valid JSON")
		}
		key, ok := token.(string)
		if !ok {
			return errors.New("configuration is not valid JSON")
		}
		if _, duplicate := keys[key]; duplicate {
			return errors.New("configuration contains a duplicate key in a JSON object")
		}
		keys[key] = struct{}{}
		childSchema := ""
		if schema != "" {
			var known bool
			childSchema, known = schemaKeys[schema][key]
			if !known {
				if schema == "root" && key == "volume" {
					return errors.New("legacy volume field is unsupported; use storage")
				}
				return errors.New("configuration contains an unknown field")
			}
		}
		if err := scanJSONValue(decoder, childSchema); err != nil {
			return err
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return errors.New("configuration is not valid JSON")
	}
	return nil
}

func scanJSONValue(decoder *json.Decoder, schema string) error {
	token, err := decoder.Token()
	if err != nil {
		return errors.New("configuration is not valid JSON")
	}
	if token == nil {
		return errors.New("configuration fields cannot be null")
	}
	switch token {
	case json.Delim('{'):
		return scanJSONObject(decoder, schema)
	case json.Delim('['):
		for decoder.More() {
			if err := scanJSONValue(decoder, ""); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil || closing != json.Delim(']') {
			return errors.New("configuration is not valid JSON")
		}
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("configuration must contain exactly one JSON object")
	}
	return nil
}
