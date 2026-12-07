package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

var migratedRoles = map[string]string{
	"orchestrator": "coordinator", "worker": "builder", "worker-alt": "builder-alt",
	"guardian": "review-lead", "critic": "review-peer",
}

// MigrationPaths are explicit so the operation never guesses at a live state tree.
type MigrationPaths struct {
	LegacyState  string
	State        string
	LegacyConfig string
	Config       string
}

type migrationManifest struct {
	Version           int               `json:"version"`
	Source            string            `json:"source"`
	Destination       string            `json:"destination"`
	ConfigSource      string            `json:"config_source,omitempty"`
	ConfigDestination string            `json:"config_destination,omitempty"`
	SourceSHA256      string            `json:"source_sha256"`
	DestinationSHA256 string            `json:"destination_sha256"`
	ConfigSHA256      string            `json:"config_sha256,omitempty"`
	ConfigCreated     bool              `json:"config_created,omitempty"`
	Completed         bool              `json:"completed"`
	Activated         bool              `json:"activated,omitempty"`
	CompletedAt       string            `json:"completed_at"`
	OriginalModes     map[string]uint32 `json:"original_modes"`
}

func (p MigrationPaths) validate() error {
	for _, value := range []string{p.LegacyState, p.State, p.LegacyConfig, p.Config} {
		if value == "" || !filepath.IsAbs(value) || filepath.Clean(value) != value {
			return errors.New("migration requires four clean absolute paths")
		}
	}
	if p.Config == p.State || strings.HasPrefix(p.Config, p.State+string(os.PathSeparator)) {
		return errors.New("migration config destination overlaps state destination")
	}
	if p.LegacyState == p.State || p.LegacyConfig == p.Config ||
		strings.HasPrefix(p.State+string(os.PathSeparator), p.LegacyState+string(os.PathSeparator)) ||
		strings.HasPrefix(p.LegacyState+string(os.PathSeparator), p.State+string(os.PathSeparator)) {
		return errors.New("migration source and destination overlap")
	}
	return nil
}

func migratedRole(role string) string {
	if mapped, ok := migratedRoles[role]; ok {
		return mapped
	}
	return role
}

var (
	migrationHeading   = regexp.MustCompile("^(## (?:[0-9]+\\. )?`)([^`]+)(`.*)$")
	migrationRoleField = regexp.MustCompile(`^(\s*(?:-\s+)?(?:interface_node|role):\s*)([a-zA-Z][a-zA-Z0-9_-]*)(\s*)$`)
	migrationNode      = regexp.MustCompile(`[a-zA-Z_][a-zA-Z0-9_-]*`)
)

// Only topology syntax names roles. Prose, commands, skill paths, and URLs in
// the user's configuration remain their own text.
func migratedConfig(value string) string {
	lines := strings.SplitAfter(value, "\n")
	frontmatter := len(lines) > 0 && strings.TrimSpace(lines[0]) == "---"
	inEdges, inMermaid := false, false
	for i, line := range lines {
		body, newline := strings.TrimSuffix(line, "\n"), ""
		if body != line {
			newline = "\n"
		}
		if i > 0 && frontmatter {
			if strings.TrimSpace(body) == "---" {
				frontmatter = false
			} else if match := migrationRoleField.FindStringSubmatch(body); match != nil {
				body = match[1] + migratedRole(match[2]) + match[3]
			}
		} else if match := migrationHeading.FindStringSubmatch(body); match != nil {
			inEdges = match[2] == "edges"
			inMermaid = false
			body = match[1] + migratedRole(match[2]) + match[3]
		} else if inEdges {
			trimmed := strings.TrimSpace(body)
			switch {
			case trimmed == "```mermaid":
				inMermaid = true
			case trimmed == "```":
				inMermaid = false
			case inMermaid && trimmed != "" && !strings.HasPrefix(trimmed, "%%") && !strings.HasPrefix(trimmed, "graph ") && !strings.HasPrefix(trimmed, "flowchart ") && !strings.HasPrefix(trimmed, "classDef "):
				body = migrationNode.ReplaceAllStringFunc(body, migratedRole)
			}
		}
		lines[i] = body + newline
	}
	return strings.Join(lines, "")
}

func migratedJSON(value any, key string, p MigrationPaths) any {
	switch item := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(item))
		for name, child := range item {
			target := name
			if key != "body" {
				target = migratedRole(name)
			}
			if name == "body" || name == "reason" || name == "command" || name == "scope" {
				out[target] = child
			} else {
				out[target] = migratedJSON(child, name, p)
			}
		}
		return out
	case []any:
		for i, child := range item {
			item[i] = migratedJSON(child, key, p)
		}
		return item
	case string:
		switch key {
		case "role", "from", "to", "node", "interface_role", "reviewer":
			return migratedRole(item)
		}
		if item == p.LegacyConfig {
			return p.Config
		}
		if item == p.LegacyState {
			return p.State
		}
		if strings.HasPrefix(item, p.LegacyState+string(os.PathSeparator)) {
			return p.State + strings.TrimPrefix(item, p.LegacyState)
		}
		return item
	default:
		return value
	}
}

func migratedRelative(rel string) string {
	parts := strings.Split(rel, string(os.PathSeparator))
	if len(parts) >= 3 && parts[1] == "agents" {
		parts[2] = migratedRole(parts[2])
	}
	return filepath.Join(parts...)
}

func migratedFile(rel string, raw []byte, p MigrationPaths) ([]byte, error) {
	parts := strings.Split(rel, string(os.PathSeparator))
	if len(parts) >= 5 && parts[1] == "agents" && strings.HasSuffix(rel, ".md") {
		switch parts[3] {
		case "inbox", "read", "sent", "draft", "failed":
			msg, err := DecodeArchive(raw)
			if err != nil {
				return nil, fmt.Errorf("decode %s: %w", rel, err)
			}
			msg.From, msg.To = migratedRole(msg.From), migratedRole(msg.To)
			msg.GuidanceVersion = 3
			return encodeMessage(msg)
		}
	}
	if strings.HasSuffix(rel, ".json") {
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("decode %s: %w", rel, err)
		}
		return json.Marshal(migratedJSON(value, "", p))
	}
	return raw, nil
}

func privateMigrationEntry(path string, info fs.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("migration entry is not owned by caller: %s", path)
	}
	switch {
	case info.Mode().IsRegular():
		if info.Mode().Perm() != 0o600 || stat.Nlink != 1 {
			return fmt.Errorf("migration file must be private and single-link: %s", path)
		}
	case info.IsDir():
		if info.Mode().Perm() != 0o700 {
			return fmt.Errorf("migration directory must be private: %s", path)
		}
	case info.Mode()&os.ModeSymlink == 0:
		return fmt.Errorf("unsupported migration entry: %s", path)
	}
	return nil
}

func scanLegacy(p MigrationPaths) (map[string]uint32, error) {
	rootInfo, err := os.Lstat(p.LegacyState)
	if err != nil {
		return nil, err
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("legacy state root must be a directory: %s", p.LegacyState)
	}
	canonicalRoot, err := filepath.EvalSymlinks(p.LegacyState)
	if err != nil {
		return nil, err
	}
	modes := map[string]uint32{}
	seen := map[string]bool{}
	err = filepath.WalkDir(p.LegacyState, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if err := privateMigrationEntry(path, info); err != nil {
			return err
		}
		rel, err := filepath.Rel(p.LegacyState, path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			target, err = filepath.Abs(target)
			if err != nil {
				return err
			}
			if target != canonicalRoot && !strings.HasPrefix(target, canonicalRoot+string(os.PathSeparator)) {
				return fmt.Errorf("migration symlink escapes state root: %s", path)
			}
			return nil
		}
		modes[rel] = uint32(info.Mode().Perm())
		if rel != "." {
			mapped := migratedRelative(rel)
			if seen[mapped] {
				return fmt.Errorf("migration role mapping collides at %s", mapped)
			}
			seen[mapped] = true
		}
		if entry.Name() == "binding.json" && filepath.Base(filepath.Dir(path)) == "runtime" {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var record runtimeRecord
			if err := json.Unmarshal(raw, &record); err != nil || !record.Owner.valid() {
				return fmt.Errorf("invalid legacy binding at %s", path)
			}
			live, err := (Tmux{Socket: record.Owner.Server}).Probe(context.Background(), record.Owner)
			if err != nil || live != Dead {
				return fmt.Errorf("legacy binding owner is live or unknown at %s", path)
			}
		}
		return nil
	})
	return modes, err
}

func migrationDigest(root string) (string, error) {
	hash := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "migration.json" || entry.IsDir() {
			return nil
		}
		if _, err := hash.Write([]byte(rel + "\x00")); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_, err = hash.Write([]byte(target))
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = hash.Write(raw)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyMigrationTree(p MigrationPaths, staging string) error {
	return filepath.WalkDir(p.LegacyState, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(p.LegacyState, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		// A legacy registration fingerprints the old role graph. Preserve it
		// only in the frozen source; a normal verified operation re-registers.
		name := filepath.Base(rel)
		if filepath.Base(filepath.Dir(rel)) == "runtime" && strings.HasPrefix(name, "status-config-p") && strings.HasSuffix(name, ".json") {
			return nil
		}
		target := filepath.Join(staging, migratedRelative(rel))
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return os.Mkdir(target, 0o700)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			canonicalRoot, err := filepath.EvalSymlinks(p.LegacyState)
			if err != nil {
				return err
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			targetRel, err := filepath.Rel(canonicalRoot, resolved)
			if err != nil || targetRel == ".." || strings.HasPrefix(targetRel, ".."+string(os.PathSeparator)) {
				return fmt.Errorf("migration symlink escapes state root: %s", path)
			}
			link, err := filepath.Rel(filepath.Dir(target), filepath.Join(staging, migratedRelative(targetRel)))
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		raw, err = migratedFile(rel, raw, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o600)
	})
}

func validateMigratedMail(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(os.PathSeparator))
		if len(parts) < 5 || parts[1] != "agents" {
			return nil
		}
		switch parts[3] {
		case "inbox", "read", "sent", "draft", "failed":
		default:
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		msg, err := DecodeArchive(raw)
		if err != nil {
			return err
		}
		if parts[3] == "sent" || parts[3] == "draft" || parts[3] == "failed" {
			if msg.From != parts[2] {
				return fmt.Errorf("migrated sender role mismatch: %s", rel)
			}
		} else if msg.To != parts[2] {
			return fmt.Errorf("migrated recipient role mismatch: %s", rel)
		}
		if parts[3] == "read" {
			receiptPath := strings.TrimSuffix(path, ".md") + ".pop.json"
			raw, err := os.ReadFile(receiptPath)
			if err != nil {
				return err
			}
			var receipt ClaimReceipt
			if json.Unmarshal(raw, &receipt) != nil || receipt.ID != msg.ID || receipt.Role != msg.To {
				return fmt.Errorf("migrated POP receipt mismatch: %s", rel)
			}
		}
		return nil
	})
}

func legacyPathsDeepestFirst(modes map[string]uint32) []string {
	paths := make([]string, 0, len(modes))
	for rel := range modes {
		paths = append(paths, rel)
	}
	sort.Slice(paths, func(i, j int) bool {
		if paths[i] == "." {
			return false
		}
		if paths[j] == "." {
			return true
		}
		left := strings.Count(paths[i], string(os.PathSeparator))
		right := strings.Count(paths[j], string(os.PathSeparator))
		if left != right {
			return left > right
		}
		return paths[i] < paths[j]
	})
	return paths
}

func freezeLegacy(root string, modes map[string]uint32) error {
	for _, rel := range legacyPathsDeepestFirst(modes) {
		path := filepath.Join(root, rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o400)
		if info.IsDir() {
			mode = 0o500
		}
		if err := os.Chmod(path, mode); err != nil {
			return err
		}
	}
	return nil
}

func restoreLegacy(root string, modes map[string]uint32) error {
	for _, rel := range legacyPathsDeepestFirst(modes) {
		if err := os.Chmod(filepath.Join(root, rel), os.FileMode(modes[rel])); err != nil {
			return err
		}
	}
	return nil
}

// publishMigrationConfig never exposes a partial final config. An exact, private
// config left by an interrupted migration is safe to reuse on retry.
func publishMigrationConfig(path string, content []byte) (bool, error) {
	return publishMigrationConfigWithHook(path, content, nil)
}

func publishMigrationConfigWithHook(path string, content []byte, beforeWrite func(*os.File) error) (created bool, retErr error) {
	if info, err := os.Lstat(path); err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			return false, errors.New("existing migration config is not a private owned file")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		if !bytes.Equal(raw, content) {
			return false, errors.New("existing migration config differs from expected output")
		}
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	file, err := os.CreateTemp(dir, ".panepals-config-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	defer func() { _ = file.Close() }()
	if beforeWrite != nil {
		if err := beforeWrite(file); err != nil {
			return false, err
		}
	}
	if _, err := file.Write(content); err != nil {
		return false, err
	}
	if err := file.Sync(); err != nil {
		return false, err
	}
	if err := file.Close(); err != nil {
		return false, err
	}
	if err := os.Link(file.Name(), path); err != nil {
		return false, err
	}
	created = true
	defer func() {
		if retErr != nil {
			_ = os.Remove(path)
		}
	}()
	parent, err := os.Open(dir)
	if err != nil {
		return created, err
	}
	defer func() { _ = parent.Close() }()
	if err := parent.Sync(); err != nil {
		return created, err
	}
	return created, nil
}

// MigrateLegacyOffline copies a stopped legacy tree and publishes a new root only
// after archive/receipt validation. A failed pre-publication step restores old modes.
func MigrateLegacyOffline(p MigrationPaths) error {
	return migrateLegacyOffline(p, nil, nil)
}

func syncMigrationParent(state string) error {
	parent, err := os.Open(filepath.Dir(state))
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	return parent.Sync()
}

func migrateLegacyOffline(p MigrationPaths, beforePublish func() error, syncParent func(string) error) (retErr error) {
	if err := p.validate(); err != nil {
		return err
	}
	if syncParent == nil {
		syncParent = syncMigrationParent
	}
	if _, err := os.Lstat(p.State); err == nil {
		raw, err := os.ReadFile(filepath.Join(p.State, "migration.json"))
		if err != nil {
			return errors.New("destination exists without a readable migration manifest")
		}
		var record migrationManifest
		if json.Unmarshal(raw, &record) != nil || record.Version != 1 || !record.Completed || record.Source != p.LegacyState || record.Destination != p.State {
			return errors.New("destination is not this completed migration")
		}
		if got, err := migrationDigest(p.State); err != nil || got != record.DestinationSHA256 {
			return errors.New("completed migration destination changed")
		}
		if got, err := migrationDigest(p.LegacyState); err != nil || got != record.SourceSHA256 {
			return errors.New("completed migration source changed")
		}
		if record.ConfigDestination != "" {
			config, err := os.ReadFile(p.Config)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(config)
			if record.ConfigDestination != p.Config || record.ConfigSource != p.LegacyConfig || hex.EncodeToString(sum[:]) != record.ConfigSHA256 {
				return errors.New("completed migration config changed")
			}
		}
		if err := syncParent(p.State); err != nil {
			return fmt.Errorf("sync published migration parent: %w", err)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(p.LegacyState); err != nil {
		return err
	}
	modes, err := scanLegacy(p)
	if err != nil {
		return err
	}
	sourceHash, err := migrationDigest(p.LegacyState)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.State), 0o700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(p.State), ".panepals-migrating-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := copyMigrationTree(p, staging); err != nil {
		return err
	}
	if err := validateMigratedMail(staging); err != nil {
		return err
	}
	destHash, err := migrationDigest(staging)
	if err != nil {
		return err
	}
	published := false
	configCopied := false
	configCreated := false
	configHash := ""
	if raw, err := os.ReadFile(p.LegacyConfig); err == nil {
		info, err := os.Lstat(p.LegacyConfig)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			return errors.New("legacy config must be a private regular file")
		}
		content := []byte(migratedConfig(string(raw)))
		created, err := publishMigrationConfig(p.Config, content)
		if err != nil {
			return err
		}
		configCopied = true
		configCreated = created
		configSum := sha256.Sum256(content)
		configHash = hex.EncodeToString(configSum[:])
		if created {
			defer func() {
				if retErr != nil && !published {
					_ = os.Remove(p.Config)
				}
			}()
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	record := migrationManifest{Version: 1, Source: p.LegacyState, Destination: p.State, SourceSHA256: sourceHash, DestinationSHA256: destHash, ConfigSHA256: configHash, Completed: true, CompletedAt: time.Now().UTC().Format(time.RFC3339Nano), OriginalModes: modes}
	if configCopied {
		record.ConfigSource, record.ConfigDestination = p.LegacyConfig, p.Config
		record.ConfigCreated = configCreated
	}
	manifest, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(staging, "migration.json"), manifest, 0o600); err != nil {
		return err
	}
	if err := freezeLegacy(p.LegacyState, modes); err != nil {
		_ = restoreLegacy(p.LegacyState, modes)
		return err
	}
	if current, err := migrationDigest(p.LegacyState); err != nil || current != sourceHash {
		_ = restoreLegacy(p.LegacyState, modes)
		return errors.New("legacy state changed during migration staging")
	}
	defer func() {
		if retErr != nil && !published {
			_ = restoreLegacy(p.LegacyState, modes)
		}
	}()
	if beforePublish != nil {
		if err := beforePublish(); err != nil {
			return err
		}
	}
	// Publish atomically and fail closed if any destination appeared during
	// staging, including an empty directory or symlink. No intermediate root
	// becomes visible to PanePals operations.
	if err := renameMigrationNoReplace(staging, p.State); err != nil {
		return fmt.Errorf("publish migration destination: %w", err)
	}
	published = true
	if err := syncParent(p.State); err != nil {
		return fmt.Errorf("sync published migration parent: %w", err)
	}
	return nil
}

// RollbackLegacyOffline reactivates the unchanged legacy tree. The migrated tree
// remains as a read-only archive; its manifest is invalidated before old writes resume.
func RollbackLegacyOffline(p MigrationPaths) error {
	return rollbackLegacyOffline(p, os.Remove)
}

func rollbackLegacyOffline(p MigrationPaths, removeConfig func(string) error) error {
	if err := p.validate(); err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(p.State, "migration.json"))
	if err != nil {
		return err
	}
	var record migrationManifest
	if err := json.Unmarshal(raw, &record); err != nil {
		return err
	}
	if record.Version != 1 || record.Source != p.LegacyState || record.Destination != p.State ||
		record.ConfigSource != "" && record.ConfigSource != p.LegacyConfig ||
		record.ConfigDestination != "" && record.ConfigDestination != p.Config {
		return errors.New("migration manifest does not match supplied paths")
	}
	if !record.Completed {
		legacy, err := os.Lstat(p.LegacyState)
		if err != nil {
			return err
		}
		// restoreLegacy writes the root mode last, so a writable root means
		// the interrupted rollback has already finished restoring every entry.
		if legacy.Mode().Perm() == os.FileMode(record.OriginalModes["."]) {
			return nil
		}
		state, err := os.Lstat(p.State)
		if err != nil || !state.IsDir() || state.Mode().Perm()&0o200 != 0 {
			return errors.New("invalidated migration state is not frozen")
		}
		if got, err := migrationDigest(p.State); err != nil || got != record.DestinationSHA256 {
			return errors.New("invalidated migration destination changed; manual reconciliation required")
		}
		if got, err := migrationDigest(p.LegacyState); err != nil || got != record.SourceSHA256 {
			return errors.New("invalidated migration source changed; manual reconciliation required")
		}
		if record.ConfigDestination != "" {
			raw, err := os.ReadFile(p.Config)
			if err != nil && (!record.ConfigCreated || !errors.Is(err, os.ErrNotExist)) {
				return err
			}
			if err == nil {
				sum := sha256.Sum256(raw)
				if hex.EncodeToString(sum[:]) != record.ConfigSHA256 {
					return errors.New("invalidated migration config changed; manual reconciliation required")
				}
				if record.ConfigCreated {
					if err := removeConfig(p.Config); err != nil && !errors.Is(err, os.ErrNotExist) {
						return err
					}
				}
			}
		}
		return restoreLegacy(p.LegacyState, record.OriginalModes)
	}
	if got, err := migrationDigest(p.State); err != nil || got != record.DestinationSHA256 {
		return errors.New("migrated state changed since cutover; rollback requires manual reconciliation")
	}
	if got, err := migrationDigest(p.LegacyState); err != nil || got != record.SourceSHA256 {
		return errors.New("legacy source changed since cutover; rollback requires manual reconciliation")
	}
	if record.ConfigDestination != "" {
		raw, err := os.ReadFile(p.Config)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != record.ConfigSHA256 {
			return errors.New("migrated config changed since cutover; rollback requires manual reconciliation")
		}
	}
	newModes, err := scanLegacy(MigrationPaths{LegacyState: p.State, State: p.LegacyState, LegacyConfig: p.Config, Config: p.LegacyConfig})
	if err != nil {
		return err
	}
	if err := freezeLegacy(p.State, newModes); err != nil {
		_ = restoreLegacy(p.State, newModes)
		return err
	}
	// The marker is the activation gate. Invalidate it before restoring old writes.
	if err := os.Chmod(filepath.Join(p.State, "migration.json"), 0o600); err != nil {
		_ = restoreLegacy(p.State, newModes)
		return err
	}
	record.Completed = false
	invalidated, err := json.Marshal(record)
	if err != nil {
		_ = restoreLegacy(p.State, newModes)
		return err
	}
	if err := os.WriteFile(filepath.Join(p.State, "migration.json"), invalidated, 0o600); err != nil {
		_ = restoreLegacy(p.State, newModes)
		return err
	}
	if err := os.Chmod(filepath.Join(p.State, "migration.json"), 0o400); err != nil {
		return err
	}
	if record.ConfigCreated {
		if err := removeConfig(p.Config); err != nil {
			return err
		}
	}
	return restoreLegacy(p.LegacyState, record.OriginalModes)
}
