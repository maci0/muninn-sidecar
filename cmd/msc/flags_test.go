package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseFlags(t *testing.T) {
	t.Run("agent passthrough stops parsing", func(t *testing.T) {
		o := &opts{}
		rem, act, err := parseFlags([]string{"-d", "claude", "--weird", "x"}, o)
		if err != nil || act != actionNone {
			t.Fatalf("err=%v act=%v", err, act)
		}
		if !o.debug {
			t.Error("--debug should be set")
		}
		if len(rem) != 3 || rem[0] != "claude" || rem[1] != "--weird" {
			t.Errorf("agent args should pass through unparsed: %v", rem)
		}
	})

	t.Run("value flags", func(t *testing.T) {
		o := &opts{}
		_, _, err := parseFlags([]string{"--vault", "v", "--inject-budget", "1024", "--inject-min-score", "0.55", "--recall-mode", "deep", "--no-auto-calibrate", "claude"}, o)
		if err != nil {
			t.Fatal(err)
		}
		if o.vault != "v" || o.injectBudget != 1024 || o.minScore != 0.55 || o.recallMode != "deep" || !o.noAutoCalibrate {
			t.Errorf("flags not parsed: %+v", o)
		}
	})

	t.Run("grounding flags", func(t *testing.T) {
		o := &opts{}
		_, _, err := parseFlags([]string{"--ground-url", "http://x/v1", "--ground-model", "m", "--ground-topk", "4", "--ground-timeout", "8s", "claude"}, o)
		if err != nil {
			t.Fatal(err)
		}
		if o.groundURL != "http://x/v1" || o.groundModel != "m" || o.groundTopK != 4 || o.groundTimeout != 8*time.Second {
			t.Errorf("grounding flags not parsed: %+v", o)
		}
	})

	t.Run("grounding knobs need a backend", func(t *testing.T) {
		for _, args := range [][]string{
			{"--ground-model", "m", "claude"},
			{"--ground-topk", "4", "claude"},
			{"--ground-timeout", "8s", "claude"},
		} {
			o := &opts{}
			_, _, err := parseFlags(args, o)
			if err == nil || !strings.Contains(err.Error(), "--ground-url or --ground-cmd") {
				t.Errorf("parseFlags(%v) = %v, want a missing-backend error", args, err)
			}
		}
		// With a CLI backend the same flags parse, and a bare run (no grounding
		// flags at all) stays valid.
		o := &opts{}
		if _, _, err := parseFlags([]string{"--ground-cmd", "claude -p", "--ground-model", "m", "claude"}, o); err != nil {
			t.Errorf("--ground-cmd backend: %v", err)
		}
		if _, _, err := parseFlags([]string{"claude"}, &opts{}); err != nil {
			t.Errorf("plain run: %v", err)
		}
	})

	// A command of only whitespace names no executable. grounding.New splits it
	// to an empty argv and returns no grounder, so the run would proceed with
	// grounding silently off under flags that asked for it.
	t.Run("ground-cmd must name a command", func(t *testing.T) {
		for _, raw := range []string{" ", "   ", "\t"} {
			_, _, err := parseFlags([]string{"--ground-cmd", raw, "claude"}, &opts{})
			if err == nil || !strings.Contains(err.Error(), "--ground-cmd requires a non-empty value") {
				t.Errorf("parseFlags(--ground-cmd %q) = %v, want a non-empty-value error", raw, err)
			}
		}
	})

	t.Run("ground-url must be dialable", func(t *testing.T) {
		for _, raw := range []string{"localhost:1234/v1", "htp://localhost/v1", "http://"} {
			o := &opts{}
			_, _, err := parseFlags([]string{"--ground-url", raw, "claude"}, o)
			if err == nil || !strings.Contains(err.Error(), "--ground-url") {
				t.Errorf("parseFlags(--ground-url %q) = %v, want a URL error", raw, err)
			}
		}
	})

	t.Run("mitm flag", func(t *testing.T) {
		o := &opts{}
		rem, _, err := parseFlags([]string{"--mitm", "claude"}, o)
		if err != nil || !o.mitm {
			t.Fatalf("--mitm not parsed: err=%v mitm=%v", err, o.mitm)
		}
		if len(rem) != 1 || rem[0] != "claude" {
			t.Errorf("agent should follow --mitm: %v", rem)
		}
	})

	t.Run("mitm-host scoping implies mitm", func(t *testing.T) {
		o := &opts{}
		_, _, err := parseFlags([]string{"--mitm-host", "api.openai.com,chatgpt.com", "--mitm-host", "extra.host", "codex"}, o)
		if err != nil {
			t.Fatal(err)
		}
		if !o.mitm {
			t.Error("--mitm-host should imply --mitm")
		}
		want := []string{"api.openai.com", "chatgpt.com", "extra.host"}
		if len(o.mitmHosts) != len(want) {
			t.Fatalf("mitmHosts = %v, want %v", o.mitmHosts, want)
		}
		for i := range want {
			if o.mitmHosts[i] != want[i] {
				t.Errorf("mitmHosts[%d] = %q, want %q", i, o.mitmHosts[i], want[i])
			}
		}
	})

	t.Run("no-redact flag", func(t *testing.T) {
		o := &opts{}
		if _, _, err := parseFlags([]string{"--no-redact", "claude"}, o); err != nil || !o.noRedact {
			t.Fatalf("--no-redact not parsed: err=%v noRedact=%v", err, o.noRedact)
		}
		if _, _, err := parseFlags([]string{"--no-redact=1", "claude"}, &opts{}); err == nil {
			t.Error("expected error for --no-redact=1")
		}
	})

	t.Run("mitm-host rejects a value with no host", func(t *testing.T) {
		// An empty host list is intercept-all, the opposite of what the flag
		// asks for, so it must not silently widen TLS interception.
		for _, v := range []string{"", " ", ",", " , "} {
			o := &opts{}
			if _, _, err := parseFlags([]string{"--mitm-host", v, "claude"}, o); err == nil {
				t.Errorf("--mitm-host %q: want error, got mitm=%v hosts=%v", v, o.mitm, o.mitmHosts)
			}
		}
	})

	t.Run("mitm rejects =value", func(t *testing.T) {
		if _, _, err := parseFlags([]string{"--mitm=true", "claude"}, &opts{}); err == nil {
			t.Error("expected error for --mitm=true")
		}
	})

	t.Run("=value syntax", func(t *testing.T) {
		o := &opts{}
		if _, _, err := parseFlags([]string{"--vault=x", "claude"}, o); err != nil || o.vault != "x" {
			t.Errorf("=value: err=%v vault=%q", err, o.vault)
		}
	})

	t.Run("bool rejects =value", func(t *testing.T) {
		if _, _, err := parseFlags([]string{"--no-inject=false", "claude"}, &opts{}); err == nil {
			t.Error("expected error for --no-inject=false")
		}
	})

	t.Run("invalid values rejected", func(t *testing.T) {
		for _, args := range [][]string{
			{"--inject-budget", "0"},
			{"--inject-budget", "abc"},
			{"--inject-min-score", "9"},
			{"--inject-min-score", "x"},
			{"--recall-mode", "bogus"},
			{"--ground-topk", "0"},
			{"--ground-topk", "abc"},
			{"--ground-timeout", "nope"},
			{"--ground-timeout", "-5s"},
			{"--vault", ""},
			{"--unknown-flag"},
		} {
			if _, _, err := parseFlags(args, &opts{}); err == nil {
				t.Errorf("expected error for %v", args)
			}
		}
	})

	t.Run("missing value", func(t *testing.T) {
		if _, _, err := parseFlags([]string{"--vault"}, &opts{}); err == nil {
			t.Error("expected error for trailing --vault")
		}
	})

	t.Run("help/version actions", func(t *testing.T) {
		if _, a, _ := parseFlags([]string{"--help"}, &opts{}); a != actionHelp {
			t.Error("--help")
		}
		if _, a, _ := parseFlags([]string{"-v"}, &opts{}); a != actionVersion {
			t.Error("-v")
		}
	})

	t.Run("internal command keeps parsing flags after", func(t *testing.T) {
		o := &opts{}
		rem, _, err := parseFlags([]string{"status", "--json"}, o)
		if err != nil || !o.asJSON || o.output != outputJSON || len(rem) == 0 || rem[0] != "status" {
			t.Errorf("status --json: err=%v json=%v rem=%v", err, o.asJSON, rem)
		}
	})

	t.Run("output flag", func(t *testing.T) {
		o := &opts{}
		rem, _, err := parseFlags([]string{"-o", "json", "list"}, o)
		if err != nil || o.output != outputJSON || !o.asJSON || len(rem) != 1 || rem[0] != "list" {
			t.Fatalf(" -o json: err=%v output=%v json=%v rem=%v", err, o.output, o.asJSON, rem)
		}
		o = &opts{}
		if _, _, err := parseFlags([]string{"--output", "text", "status"}, o); err != nil || o.output != outputText || o.asJSON {
			t.Fatalf("--output text: err=%v output=%v json=%v", err, o.output, o.asJSON)
		}
		o = &opts{}
		if _, _, err := parseFlags([]string{"--json", "-o", "text", "list"}, o); err != nil || o.output != outputText || o.asJSON {
			t.Fatalf("last -o wins: err=%v output=%v json=%v", err, o.output, o.asJSON)
		}
		if _, _, err := parseFlags([]string{"-o", "yaml"}, &opts{}); err == nil {
			t.Fatal("--output yaml should be rejected")
		}
		if _, _, err := parseFlags([]string{"schema", "list"}, &opts{}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("double dash terminates", func(t *testing.T) {
		o := &opts{}
		rem, _, err := parseFlags([]string{"claude", "--", "-x"}, o)
		if err != nil {
			t.Fatal(err)
		}
		if rem[0] != "claude" {
			t.Errorf("rem=%v", rem)
		}
	})
}

func TestResolveConfig(t *testing.T) {
	o := &opts{mcpURL: "http://h/mcp", token: "tok", vault: "myvault"}
	u, tk, v := resolveConfig(o)
	if u != "http://h/mcp" || tk != "tok" || v != "myvault" {
		t.Errorf("explicit values not used: %q %q %q", u, tk, v)
	}
	// Defaults when empty (vault falls back to cwd basename or sidecar).
	u2, _, v2 := resolveConfig(&opts{})
	if u2 == "" || v2 == "" {
		t.Errorf("defaults empty: url=%q vault=%q", u2, v2)
	}
}

// FuzzParseFlags: parsing arbitrary arg lists must never panic.
func FuzzParseFlags(f *testing.F) {
	f.Add("--vault v --debug claude")
	f.Add("--inject-min-score 0.5 --recall-mode deep qwen")
	f.Add("--no-inject=bad")
	f.Add("status --json")
	f.Fuzz(func(t *testing.T, s string) {
		_, _, _ = parseFlags(strings.Fields(s), &opts{})
	})
}
