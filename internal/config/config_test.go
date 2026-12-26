package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TonyHeadband/obsight-mcp/internal/note"
)

type fixture struct {
	dir, vault, cfgPath string
	env                 map[string]string
}

func newFixture(t *testing.T, yaml string) *fixture {
	t.Helper()
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	if err := os.Mkdir(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return &fixture{dir, vault, cfgPath, map[string]string{
		"OBSIGHT_VAULT_DIR": vault,
		"OBSIGHT_CONFIG":    cfgPath,
		"XDG_STATE_HOME":    filepath.Join(dir, "state"),
	}}
}

func (f *fixture) load() (*Config, error) {
	return Load(func(k string) string { return f.env[k] })
}

const oneAgent = "agents:\n  - name: hermes\n    token: secret-1\n"

func TestLoadDefaults(t *testing.T) {
	f := newFixture(t, oneAgent)
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" {
		t.Errorf("listen: %q", c.Listen)
	}
	if want := filepath.Join(f.dir, "state", "obsight-mcp", "state.json"); c.StateFile != want {
		t.Errorf("state file %q want %q", c.StateFile, want)
	}
	if c.Agents["secret-1"] != "hermes" || len(c.Agents) != 1 {
		t.Errorf("agents %v", c.Agents)
	}
	if c.Hindsight != nil {
		t.Errorf("hindsight should be off")
	}
}

func TestStateFileHomeFallback(t *testing.T) {
	f := newFixture(t, oneAgent)
	delete(f.env, "XDG_STATE_HOME")
	f.env["HOME"] = filepath.Join(f.dir, "home")
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(f.dir, "home", ".local", "state", "obsight-mcp", "state.json"); c.StateFile != want {
		t.Errorf("state file %q want %q", c.StateFile, want)
	}
}

func TestHindsightDefaultsAndKeyFile(t *testing.T) {
	f := newFixture(t, oneAgent)
	keyPath := filepath.Join(f.dir, "key")
	os.WriteFile(keyPath, []byte("k-123\n"), 0o600)
	f.env["OBSIGHT_HINDSIGHT_URL"] = "http://hs:8888"
	f.env["OBSIGHT_HINDSIGHT_API_KEY_FILE"] = keyPath
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	h := c.Hindsight
	if h == nil || h.URL != "http://hs:8888" || h.APIKey != "k-123" || h.KnowledgeBank != "obsight" || h.MemoryBank != "obsight-memory" {
		t.Errorf("hindsight %+v", h)
	}
}

func TestHindsightOffWithoutURL(t *testing.T) {
	f := newFixture(t, oneAgent)
	f.env["OBSIGHT_HINDSIGHT_API_KEY"] = "x"
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Hindsight != nil {
		t.Errorf("Hindsight = %+v, want nil", c.Hindsight)
	}
}

func TestTokenFromFileTrimmed(t *testing.T) {
	f := newFixture(t, "")
	tok := filepath.Join(f.dir, "tok")
	os.WriteFile(tok, []byte("abc123\n"), 0o600)
	os.WriteFile(f.cfgPath, []byte("agents:\n  - name: hermes\n    token_file: "+tok+"\n"), 0o600)
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Agents["abc123"] != "hermes" {
		t.Errorf("agents %v", c.Agents)
	}
}

func TestDuplicateTokenRejected(t *testing.T) {
	f := newFixture(t, "agents:\n  - {name: a, token: same}\n  - {name: b, token: same}\n")
	_, err := f.load()
	if err == nil || !strings.Contains(err.Error(), `"b"`) || strings.Contains(err.Error(), "same") {
		t.Errorf("err = %v", err)
	}
}

func TestEmptyTokenRejected(t *testing.T) {
	f := newFixture(t, "")
	tok := filepath.Join(f.dir, "tok")
	os.WriteFile(tok, []byte(" \n"), 0o600)
	os.WriteFile(f.cfgPath, []byte("agents:\n  - name: hermes\n    token_file: "+tok+"\n"), 0o600)
	if _, err := f.load(); err == nil || !strings.Contains(err.Error(), `agent "hermes"`) {
		t.Errorf("err = %v", err)
	}
}

func TestMissingTokenFileNamesAgent(t *testing.T) {
	f := newFixture(t, "agents:\n  - name: hermes\n    token_file: /nonexistent/x\n")
	_, err := f.load()
	if err == nil || !strings.Contains(err.Error(), `agent "hermes": token_file /nonexistent/x`) {
		t.Errorf("err = %v", err)
	}
}

func TestAgentValidation(t *testing.T) {
	cases := map[string]string{
		"both":     "agents:\n  - {name: a, token: x, token_file: /y}\n",
		"neither":  "agents:\n  - {name: a}\n",
		"reserved": "agents:\n  - {name: human, token: x}\n",
		"badname":  "agents:\n  - {name: Bad Name, token: x}\n",
		"noname":   "agents:\n  - {token: x}\n",
		"dupname":  "agents:\n  - {name: a, token: x}\n  - {name: a, token: y}\n",
		"noagents": "agents: []\n",
	}
	for name, y := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, y)
			if _, err := f.load(); err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestStateFileInsideVaultRejected(t *testing.T) {
	f := newFixture(t, oneAgent)
	f.env["OBSIGHT_STATE_FILE"] = filepath.Join(f.vault, "sub", "state.json")
	if _, err := f.load(); err == nil || !strings.Contains(err.Error(), "OBSIGHT_STATE_FILE") {
		t.Errorf("err = %v", err)
	}
}

func TestStateFileInsideVaultViaSymlinkRejected(t *testing.T) {
	f := newFixture(t, oneAgent)
	link := filepath.Join(f.dir, "link")
	if err := os.Symlink(f.vault, link); err != nil {
		t.Fatal(err)
	}
	f.env["OBSIGHT_STATE_FILE"] = filepath.Join(link, "state.json")
	if _, err := f.load(); err == nil {
		t.Error("expected error")
	}
}

func TestFolderDefaults(t *testing.T) {
	f := newFixture(t, oneAgent+"folder_defaults:\n  Memory/: memory\n  Private: none\nignore: [\"Templates/\"]\n")
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if c.FolderDefaults["Memory"] != note.KindMemory || c.FolderDefaults["Private"] != note.KindNone {
		t.Errorf("folder defaults %v", c.FolderDefaults)
	}
	if len(c.Ignore) != 1 || c.Ignore[0] != "Templates/" {
		t.Errorf("ignore %v", c.Ignore)
	}
}

func TestBadFolderDefaultKind(t *testing.T) {
	f := newFixture(t, oneAgent+"folder_defaults:\n  Memory: memories\n")
	if _, err := f.load(); err == nil || !strings.Contains(err.Error(), `"Memory"`) {
		t.Errorf("err = %v", err)
	}
}

func TestRequiredEnv(t *testing.T) {
	for _, k := range []string{"OBSIGHT_VAULT_DIR", "OBSIGHT_CONFIG"} {
		f := newFixture(t, oneAgent)
		delete(f.env, k)
		if _, err := f.load(); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s: err = %v", k, err)
		}
	}
}

func TestUnknownKeyRejectedByName(t *testing.T) {
	f := newFixture(t, oneAgent+"ignroe: [\"Private/\"]\n")
	_, err := f.load()
	if err == nil || !strings.Contains(err.Error(), "ignroe") || !strings.Contains(err.Error(), "line 4") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigErrorsNeverEchoValues(t *testing.T) {
	for name, yaml := range map[string]string{
		"wrong type":  "agents:\n  - name: hermes\n    token: tok-SECRET-xyz\nignore: tok-SECRET-xyz\n",
		"bad syntax":  "agents:\n  - name: hermes\n    token: tok-SECRET-xyz\n  bad: [tok-SECRET-xyz\n",
		"nested type": "agents: tok-SECRET-xyz\n",
	} {
		_, err := newFixture(t, yaml).load()
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: error echoes a value: %v", name, err)
		}
		if !strings.Contains(err.Error(), "line ") {
			t.Errorf("%s: no line number: %v", name, err)
		}
	}
	_, err := newFixture(t, "ignore: tok-SECRET-xyz\n").load()
	if err == nil || !strings.Contains(err.Error(), "key ignore") {
		t.Errorf("wrong-type error should name the key: %v", err)
	}
}

func TestDefaultFolderEnvIgnored(t *testing.T) {
	f := newFixture(t, oneAgent)
	f.env["OBSIGHT_DEFAULT_FOLDER"] = "Inbox"
	c, err := f.load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Agents["secret-1"] != "hermes" {
		t.Errorf("agents %v", c.Agents)
	}
}
