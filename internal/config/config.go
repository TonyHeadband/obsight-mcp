// Package config loads obsight-mcp settings from environment variables and a YAML file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

type HindsightConfig struct {
	URL, APIKey, KnowledgeBank, MemoryBank string
}

type Config struct {
	VaultDir, Listen, StateFile, DefaultFolder string
	Hindsight                                  *HindsightConfig  // nil when OBSIGHT_HINDSIGHT_URL is unset
	Agents                                     map[string]string // token -> author
	FolderDefaults                             map[string]note.Kind
	Ignore                                     []string
}

type fileConfig struct {
	Agents []struct {
		Name      string `yaml:"name"`
		Token     string `yaml:"token"`
		TokenFile string `yaml:"token_file"`
	} `yaml:"agents"`
	FolderDefaults map[string]string `yaml:"folder_defaults"`
	Ignore         []string          `yaml:"ignore"`
}

var agentName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

func Load(getenv func(string) string) (*Config, error) {
	vault := getenv("OBSIGHT_VAULT_DIR")
	if vault == "" {
		return nil, errors.New("OBSIGHT_VAULT_DIR is required")
	}
	cfgPath := getenv("OBSIGHT_CONFIG")
	if cfgPath == "" {
		return nil, errors.New("OBSIGHT_CONFIG is required")
	}

	c := &Config{
		VaultDir:      vault,
		Listen:        orDefault(getenv("OBSIGHT_LISTEN"), ":8080"),
		DefaultFolder: orDefault(getenv("OBSIGHT_DEFAULT_FOLDER"), "Inbox"),
		StateFile:     getenv("OBSIGHT_STATE_FILE"),
	}
	if c.StateFile == "" {
		base := getenv("XDG_STATE_HOME")
		if base == "" {
			home := getenv("HOME")
			if home == "" {
				return nil, errors.New("set OBSIGHT_STATE_FILE: neither XDG_STATE_HOME nor HOME is set")
			}
			base = filepath.Join(home, ".local", "state")
		}
		c.StateFile = filepath.Join(base, "obsight-mcp", "state.json")
	}
	if err := checkStateOutsideVault(c.VaultDir, c.StateFile); err != nil {
		return nil, err
	}

	if url := getenv("OBSIGHT_HINDSIGHT_URL"); url != "" {
		key := getenv("OBSIGHT_HINDSIGHT_API_KEY")
		if f := getenv("OBSIGHT_HINDSIGHT_API_KEY_FILE"); f != "" && key == "" {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, fmt.Errorf("OBSIGHT_HINDSIGHT_API_KEY_FILE: %s", reason(err))
			}
			key = strings.TrimSpace(string(b))
		}
		c.Hindsight = &HindsightConfig{
			URL:           url,
			APIKey:        key,
			KnowledgeBank: orDefault(getenv("OBSIGHT_KNOWLEDGE_BANK"), "obsight"),
			MemoryBank:    orDefault(getenv("OBSIGHT_MEMORY_BANK"), "obsight-memory"),
		}
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("OBSIGHT_CONFIG %s: %s", cfgPath, reason(err))
	}
	var fc fileConfig
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&fc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("config file %s: %s", cfgPath, yamlProblem(raw, err))
	}
	if c.Agents, err = loadAgents(fc); err != nil {
		return nil, err
	}
	if c.FolderDefaults, err = loadFolderDefaults(fc.FolderDefaults); err != nil {
		return nil, err
	}
	c.Ignore = fc.Ignore
	return c, nil
}

func loadAgents(fc fileConfig) (map[string]string, error) {
	if len(fc.Agents) == 0 {
		return nil, errors.New("config: define at least one entry under agents")
	}
	agents := map[string]string{}
	names := map[string]bool{}
	for i, a := range fc.Agents {
		if a.Name == "" {
			return nil, fmt.Errorf("config: agents[%d] has no name", i)
		}
		if !agentName.MatchString(a.Name) {
			return nil, fmt.Errorf("agent %q: name must match %s", a.Name, agentName)
		}
		if a.Name == note.HumanAuthor {
			return nil, fmt.Errorf("agent %q: name is reserved for human-owned notes", a.Name)
		}
		if names[a.Name] {
			return nil, fmt.Errorf("agent %q: name is used more than once", a.Name)
		}
		names[a.Name] = true

		if (a.Token == "") == (a.TokenFile == "") {
			return nil, fmt.Errorf("agent %q: set exactly one of token or token_file", a.Name)
		}
		tok := a.Token
		if a.TokenFile != "" {
			b, err := os.ReadFile(a.TokenFile)
			if err != nil {
				return nil, fmt.Errorf("agent %q: token_file %s: %s", a.Name, a.TokenFile, reason(err))
			}
			tok = string(b)
		}
		tok = strings.TrimSpace(tok)
		if tok == "" {
			return nil, fmt.Errorf("agent %q: token is empty", a.Name)
		}
		if other, dup := agents[tok]; dup {
			return nil, fmt.Errorf("agent %q: token is already used by agent %q", a.Name, other)
		}
		agents[tok] = a.Name
	}
	return agents, nil
}

func loadFolderDefaults(in map[string]string) (map[string]note.Kind, error) {
	out := map[string]note.Kind{}
	for folder, v := range in {
		k := note.Kind(v)
		switch k {
		case note.KindKnowledge, note.KindMemory, note.KindNone:
		default:
			return nil, fmt.Errorf("folder_defaults %q: %q is not a valid kind; use knowledge, memory or none", folder, v)
		}
		clean := strings.TrimSuffix(path.Clean(strings.TrimSpace(folder)), "/")
		if clean == "." || clean == "" || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
			return nil, fmt.Errorf("folder_defaults %q: key must be a folder inside the vault", folder)
		}
		if _, dup := out[clean]; dup {
			return nil, fmt.Errorf("folder_defaults %q: folder is listed more than once", folder)
		}
		out[clean] = k
	}
	return out, nil
}

func checkStateOutsideVault(vault, state string) error {
	v, err := filepath.Abs(vault)
	if err != nil {
		return fmt.Errorf("OBSIGHT_VAULT_DIR %s: %w", vault, err)
	}
	if v, err = filepath.EvalSymlinks(v); err != nil {
		return fmt.Errorf("OBSIGHT_VAULT_DIR %s: %s", vault, reason(err))
	}
	s, err := resolveLoose(state)
	if err != nil {
		return fmt.Errorf("OBSIGHT_STATE_FILE %s: %w", state, err)
	}
	if rel, err := filepath.Rel(v, s); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("OBSIGHT_STATE_FILE %s is inside the vault; point it outside OBSIGHT_VAULT_DIR", state)
	}
	return nil
}

// resolveLoose makes p absolute and resolves symlinks in its nearest existing
// ancestor, since the state file and its directory may not exist yet.
func resolveLoose(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	for cur := abs; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// reason strips the path from fs errors so messages read "no such file".
var (
	yamlLine    = regexp.MustCompile(`^(?:yaml: )?line (\d+): `)
	unknownKey  = regexp.MustCompile(`^field (\S+) not found`)
	yamlSyntaxP = regexp.MustCompile(`^yaml: `)
)

// yamlProblem describes a YAML error without quoting config values: the
// library's own messages echo them, and values here include tokens.
func yamlProblem(raw []byte, err error) string {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return "invalid YAML: " + yamlSyntaxP.ReplaceAllString(err.Error(), "")
	}
	var parts []string
	for _, msg := range te.Errors {
		m := yamlLine.FindStringSubmatch(msg)
		if m == nil {
			continue
		}
		line, _ := strconv.Atoi(m[1])
		rest := msg[len(m[0]):]
		if u := unknownKey.FindStringSubmatch(rest); u != nil {
			parts = append(parts, fmt.Sprintf("line %d: unknown key %s", line, u[1]))
		} else if key := keyAtLine(raw, line); key != "" {
			parts = append(parts, fmt.Sprintf("line %d: wrong type for key %s", line, key))
		} else {
			parts = append(parts, fmt.Sprintf("line %d: wrong type for a value", line))
		}
	}
	if len(parts) == 0 {
		return "invalid YAML"
	}
	return strings.Join(parts, "; ")
}

// keyAtLine returns the mapping key whose key or value starts on line.
func keyAtLine(raw []byte, line int) string {
	var doc yaml.Node
	if yaml.Unmarshal(raw, &doc) != nil {
		return ""
	}
	var walk func(n *yaml.Node) string
	walk = func(n *yaml.Node) string {
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && (c.Line == line || n.Content[i+1].Line == line) {
				return c.Value
			}
			if k := walk(c); k != "" {
				return k
			}
		}
		return ""
	}
	return walk(&doc)
}

func reason(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return strings.ToLower(pe.Err.Error())
	}
	return err.Error()
}
