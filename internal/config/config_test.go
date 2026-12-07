package config

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func unmarshalForTest(raw []byte, dst *Config) error {
	return yaml.Unmarshal(raw, dst)
}

// relevant_tokens and whole_history_tokens are on by default, and a
// negative value in a config file turns each of them off.
func TestNegativeTokenBudgetsTurnTheRulesOff(t *testing.T) {
	d := Default()
	if d.RelevantTokens != 8000 || d.WholeHistoryTokens != 60000 {
		t.Fatalf("defaults: relevant_tokens %d, whole_history_tokens %d", d.RelevantTokens, d.WholeHistoryTokens)
	}
	path := filepath.Join(t.TempDir(), "cx.yaml")
	if err := os.WriteFile(path, []byte("relevant_tokens: -1\nwhole_history_tokens: -1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.RelevantTokens >= 0 || c.WholeHistoryTokens >= 0 {
		t.Fatalf("after -1: relevant_tokens %d, whole_history_tokens %d", c.RelevantTokens, c.WholeHistoryTokens)
	}
	// a file that does not name them keeps the defaults
	if err := os.WriteFile(path, []byte("recent_turns: 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err = Load(path); err != nil || c.RelevantTokens != 8000 || c.WholeHistoryTokens != 60000 {
		t.Fatalf("unset: relevant_tokens %d, whole_history_tokens %d, err %v", c.RelevantTokens, c.WholeHistoryTokens, err)
	}
}

func TestExplicitZeroRecallRoundsDisablesRecall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cx.yaml")
	if err := os.WriteFile(path, []byte("recall_rounds: 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || c.RecallRounds != 0 {
		t.Fatalf("expected RecallRounds=0, got %d (err %v)", c.RecallRounds, err)
	}
}

func TestExplicitZeroAndFalseCompilerOverridesRoundTrip(t *testing.T) {
	base := Default()
	base.AdaptivePack = true
	base.SessionRoute = true
	base.AutoReplyWindow = true
	base.AtlasUncovered = true
	base.AtomValueTop = 4
	base.RareBridgeTop = 4
	base.KeySupersedeTokens = 360
	base.EventRecallTokens = 320
	base.EventTopK = 3

	path := filepath.Join(t.TempDir(), "override.yaml")
	yamlText := "adaptive_pack: false\nsession_route: false\nauto_reply_window: false\natlas_uncovered: false\natom_value_top: 0\nrare_bridge_top: 0\nkey_supersede_tokens: 0\nevent_recall_tokens: 0\nevent_top_k: 0\n"
	if err := os.WriteFile(path, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// atom_value_top: 0 maps to -1 sentinel so compileOptions sets AtomValueTop=0 rather than default 2.
	if loaded.AtomValueTop != -1 {
		t.Fatalf("expected AtomValueTop=-1 sentinel for explicit 0, got %d", loaded.AtomValueTop)
	}
	// Also verify merge() over a populated base clears every explicitly zeroed/false knob.
	over := Config{}
	if err := os.WriteFile(path, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	c2 := base
	raw, _ := os.ReadFile(path)
	if err := unmarshalForTest(raw, &over); err != nil {
		t.Fatal(err)
	}
	merge(&c2, over)
	if c2.AdaptivePack || c2.SessionRoute || c2.AutoReplyWindow || c2.AtlasUncovered {
		t.Fatalf("expected explicit false booleans to clear base flags, got %+v", c2)
	}
	if c2.AtomValueTop != -1 || c2.RareBridgeTop != 0 || c2.KeySupersedeTokens != 0 || c2.EventRecallTokens != 0 || c2.EventTopK != 0 {
		t.Fatalf("expected explicit zero budgets/counts to clear base values, got %+v", c2)
	}
}
