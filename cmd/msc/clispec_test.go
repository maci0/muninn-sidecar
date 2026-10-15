package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maci0/muninn-sidecar/internal/agents"
)

// runCapture runs the real entry point and returns its exit code and both
// streams. stdout is a pipe, so output auto resolves to JSON.
func runCapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldArgs := os.Args
	os.Args = append([]string{"msc"}, args...)
	defer func() { os.Args = oldArgs }()

	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	outC := make(chan string, 1)
	errC := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(outR)
		outC <- string(b)
	}()
	go func() {
		b, _ := io.ReadAll(errR)
		errC <- string(b)
	}()

	code := run()
	os.Stdout, os.Stderr = oldOut, oldErr
	outW.Close()
	errW.Close()
	stdout, stderr := <-outC, <-errC
	outR.Close()
	errR.Close()
	return code, stdout, stderr
}

func lastNonEmpty(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i] != "" {
			return lines[i]
		}
	}
	return ""
}

func decodeObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, raw)
	}
	return doc
}

func commandByName(t *testing.T, doc map[string]any, name string) map[string]any {
	t.Helper()
	cmds, _ := doc["commands"].([]any)
	for _, c := range cmds {
		m, _ := c.(map[string]any)
		if m["name"] == name {
			return m
		}
	}
	t.Fatalf("schema has no command %q", name)
	return nil
}

func TestSchemaNoConfig(t *testing.T) {
	const sentinel = "msc-schema-sentinel-token"
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MUNINN_TOKEN", sentinel)
	t.Setenv("MUNINN_TOKEN_FILE", filepath.Join(home, "no-such-token"))
	// A refused port. schema must not dial it; a health check would fail the
	// command or take the client's timeout.
	t.Setenv("MUNINN_MCP_URL", "http://127.0.0.1:1/mcp")

	code, stdout, stderr := runCapture(t, "schema")
	if code != 0 {
		t.Fatalf("schema exit %d, want 0; stderr: %s", code, stderr)
	}
	if strings.Contains(stdout, sentinel) || strings.Contains(stderr, sentinel) {
		t.Fatal("schema printed the token")
	}
	doc := decodeObject(t, stdout)
	if doc["clispec"] != "0.3" {
		t.Errorf("clispec = %v", doc["clispec"])
	}
	if doc["name"] != "msc" {
		t.Errorf("name = %v", doc["name"])
	}
	if doc["version"] != version || version == "" {
		t.Errorf("version = %v, want the build stamp %q", doc["version"], version)
	}
	out, _ := doc["output"].(map[string]any)
	if out["tty"] != "text" || out["piped"] != "json" {
		t.Errorf("output = %v, want tty text and piped json", doc["output"])
	}
	if _, ok := doc["global_args"].([]any); !ok {
		t.Fatalf("global_args = %T", doc["global_args"])
	}
	if _, ok := doc["errors"].([]any); !ok {
		t.Fatalf("errors = %T", doc["errors"])
	}

	var sawOutput, sawJSON bool
	for _, a := range doc["global_args"].([]any) {
		m, _ := a.(map[string]any)
		switch m["name"] {
		case "--output":
			sawOutput = true
			if m["short"] != "-o" || m["default"] != "auto" {
				t.Errorf("--output = %v", m)
			}
			enums, _ := m["enum"].([]any)
			got := map[string]bool{}
			for _, e := range enums {
				s, _ := e.(string)
				got[s] = true
			}
			for _, want := range []string{"auto", "text", "json"} {
				if !got[want] {
					t.Errorf("--output enum missing %s: %v", want, enums)
				}
			}
		case "--json":
			sawJSON = true
		}
	}
	if !sawOutput || !sawJSON {
		t.Errorf("global args missing --output (%v) or --json (%v)", sawOutput, sawJSON)
	}

	usageCode := -1
	failure := false
	codes := map[int]string{}
	for _, e := range doc["errors"].([]any) {
		m, _ := e.(map[string]any)
		kind, _ := m["kind"].(string)
		codeF, _ := m["exit_code"].(float64)
		code := int(codeF)
		if kind == "" || code < 1 {
			t.Errorf("error entry %v", m)
		}
		if _, dup := codes[code]; dup && kind != "unavailable" && kind != "internal" && codes[code] != "unavailable" && codes[code] != "internal" {
			t.Errorf("exit %d claimed by %s and %s", code, codes[code], kind)
		}
		codes[code] = kind
		if kind == "usage" {
			usageCode = code
			if m["retryable"] != false {
				t.Errorf("usage retryable = %v", m["retryable"])
			}
		}
		if kind == "internal" || kind == "unavailable" || kind == "not_found" {
			failure = true
		}
	}
	if usageCode != exitUsage {
		t.Errorf("usage exit_code = %d, want %d", usageCode, exitUsage)
	}
	if !failure {
		t.Fatal("schema declares no failure kind")
	}
	if _, ok := doc["outcomes"]; ok {
		t.Errorf("outcomes must not share the error codes: %v", doc["outcomes"])
	}

	cmds, _ := doc["commands"].([]any)
	names := map[string]bool{}
	for _, name := range agents.ListSorted() {
		names[name] = true
	}
	for _, fixed := range []string{"list", "status", "ca", "version", "schema", "help", "completion"} {
		names[fixed] = true
	}
	if len(cmds) != len(names) {
		t.Errorf("command count %d, want %d", len(cmds), len(names))
	}
	for _, c := range cmds {
		m, _ := c.(map[string]any)
		name, _ := m["name"].(string)
		if !names[name] {
			t.Errorf("command %q is not invocable", name)
		}
		delete(names, name)
		if m["description"] == "" || m["effects"] == "" {
			t.Errorf("%s missing description or effects", name)
		}
		kind, _ := m["output_kind"].(string)
		switch kind {
		case "data":
			card, _ := m["cardinality"].(string)
			if card == "" {
				t.Errorf("%s data command has no cardinality", name)
			}
			if m["output_fields"] == nil && m["stdout_schema"] == nil {
				t.Errorf("%s data command describes no output", name)
			}
			if _, ok := m["media_type"]; ok {
				t.Errorf("%s data command declares media_type", name)
			}
			if card == "unbounded" && (m["pagination"] == nil || m["fields_arg"] == nil) {
				t.Errorf("%s unbounded without pagination and fields_arg", name)
			}
		case "opaque":
			if m["media_type"] == "" || m["media_type"] == nil {
				t.Errorf("%s opaque command has no media_type", name)
			}
			if _, ok := m["cardinality"]; ok {
				t.Errorf("%s opaque command declares cardinality", name)
			}
		default:
			t.Errorf("%s output_kind %q", name, kind)
		}
	}
	if len(names) != 0 {
		t.Errorf("schema omitted commands: %v", names)
	}

	list := commandByName(t, doc, "list")
	if list["effects"] != "read_only" || list["cardinality"] != "bounded" {
		t.Errorf("list = effects %v cardinality %v", list["effects"], list["cardinality"])
	}
	if _, ok := list["pagination"]; ok {
		t.Error("list is bounded and must not declare pagination")
	}
	claude := commandByName(t, doc, "claude")
	if claude["effects"] != "non_idempotent" || claude["output_kind"] != "opaque" {
		t.Errorf("claude is not a separate non-idempotent command: %v", claude["effects"])
	}
	desc, _ := claude["description"].(string)
	if !strings.Contains(desc, "cannot be made safe") {
		t.Errorf("claude description does not say a retry cannot be made safe: %s", desc)
	}
}

func TestSchemaFiltersCommandPath(t *testing.T) {
	code, stdout, stderr := runCapture(t, "schema", "list")
	if code != 0 {
		t.Fatalf("schema list exit %d: %s", code, stderr)
	}
	doc := decodeObject(t, stdout)
	if doc["clispec"] != "0.3" || doc["name"] != "msc" || doc["global_args"] == nil || doc["errors"] == nil {
		t.Fatalf("filtered schema dropped top-level keys: %v", doc)
	}
	cmds := doc["commands"].([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "list" {
		t.Fatalf("schema list commands = %v", cmds)
	}

	code, stdout, stderr = runCapture(t, "schema", "claude")
	if code != 0 {
		t.Fatalf("schema claude exit %d: %s", code, stderr)
	}
	doc = decodeObject(t, stdout)
	cmds = doc["commands"].([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "claude" {
		t.Fatalf("schema claude commands = %v", cmds)
	}

	// -o does not re-encode a successful schema print.
	code, stdout, _ = runCapture(t, "-o", "text", "schema")
	if code != 0 {
		t.Fatalf("schema -o text exit %d", code)
	}
	if decodeObject(t, stdout)["clispec"] != "0.3" {
		t.Fatalf("schema -o text was not the JSON document: %s", stdout)
	}
}

func TestListJSONItemsAndText(t *testing.T) {
	code, stdout, stderr := runCapture(t, "-o", "json", "list")
	if code != 0 {
		t.Fatalf("list -o json exit %d: %s", code, stderr)
	}
	if strings.TrimSpace(stdout) == "" || strings.TrimSpace(stdout)[0] == '[' {
		t.Fatalf("list JSON must be an object, not a bare array: %s", stdout)
	}
	var doc struct {
		Items []struct {
			Name       string `json:"name"`
			EnvKey     string `json:"env_key"`
			DefaultURL string `json:"default_url"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("list JSON: %v\n%s", err, stdout)
	}
	if len(doc.Items) != len(agents.ListSorted()) || doc.Items[0].Name == "" || doc.Items[0].DefaultURL == "" {
		t.Fatalf("items = %+v", doc.Items)
	}
	// Compact when stdout is not a terminal: one line, plus the encoder newline.
	if strings.Count(stdout, "\n") != 1 {
		t.Errorf("piped JSON should be one line, got %d newlines", strings.Count(stdout, "\n"))
	}

	// --json stays a synonym, before or after the command.
	for _, args := range [][]string{{"--json", "list"}, {"list", "--json"}, {"list", "-o", "json"}} {
		code, stdout, stderr = runCapture(t, args...)
		if code != 0 {
			t.Fatalf("%v exit %d: %s", args, code, stderr)
		}
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil || len(doc.Items) == 0 {
			t.Fatalf("%v did not produce an items envelope: %v\n%s", args, err, stdout)
		}
	}

	code, stdout, stderr = runCapture(t, "-o", "text", "list")
	if code != 0 {
		t.Fatalf("list -o text exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "Supported agents:") {
		t.Fatalf("text list missing the table:\n%s", stdout)
	}
	if json.Valid([]byte(stdout)) {
		t.Fatalf("-o text list was JSON:\n%s", stdout)
	}

	// auto on this pipe is JSON, which is the piped default.
	code, stdout, stderr = runCapture(t, "list")
	if code != 0 {
		t.Fatalf("list auto exit %d: %s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || len(doc.Items) == 0 {
		t.Fatalf("piped list should be the items envelope: %v\n%s", err, stdout)
	}
}

func TestVersionJSONIsOneObject(t *testing.T) {
	code, stdout, stderr := runCapture(t, "-o", "json", "version")
	if code != 0 {
		t.Fatalf("version exit %d: %s", code, stderr)
	}
	doc := decodeObject(t, stdout)
	if doc["version"] != version {
		t.Errorf("version = %v", doc["version"])
	}
	if _, ok := doc["items"]; ok {
		t.Errorf("version is a single document, got items: %s", stdout)
	}
}

func TestJSONFailureEnvelope(t *testing.T) {
	code, stdout, stderr := runCapture(t, "-o", "json", "--nope")
	if code != exitUsage {
		t.Fatalf("exit %d, want %d", code, exitUsage)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("usage failure wrote stdout: %s", stdout)
	}
	last := lastNonEmpty(stderr)
	var env struct {
		Error struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(last), &env); err != nil {
		t.Fatalf("last stderr line is not the envelope: %v\n%s", err, stderr)
	}
	if env.Error.Kind != kindUsage || !strings.Contains(env.Error.Message, "--nope") {
		t.Errorf("envelope = %+v", env.Error)
	}
	if env.Error.Hint == "" {
		t.Error("usage envelope should name the next step")
	}
	// The envelope is the whole last line, not a prefix of a longer log line.
	if strings.TrimSpace(last) != last {
		t.Errorf("envelope is not a single trimmed line: %q", last)
	}

	code, _, stderr = runCapture(t, "-o", "text", "--nope")
	if code != exitUsage {
		t.Fatalf("text failure exit %d, want %d", code, exitUsage)
	}
	if strings.Contains(stderr, `"kind"`) || json.Valid([]byte(lastNonEmpty(stderr))) {
		t.Fatalf("text mode failure was JSON:\n%s", stderr)
	}
	if !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("text mode failure did not name the flag:\n%s", stderr)
	}
}

func TestHelpMentionsSchema(t *testing.T) {
	code, stdout, stderr := runCapture(t, "--help")
	if code != 0 {
		t.Fatalf("help exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "schema") || !strings.Contains(stdout, "--output") {
		t.Fatalf("root help should name schema and --output:\n%s", stdout)
	}
}

func TestCAJSONChanged(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MUNINN_TOKEN", "")

	code, stdout, stderr := runCapture(t, "-o", "json", "ca")
	if code != 0 {
		t.Fatalf("first ca exit %d: %s", code, stderr)
	}
	first := decodeObject(t, stdout)
	if first["changed"] != true || first["path"] == "" || first["sha256"] == "" || first["certificate"] == "" {
		t.Fatalf("first ca = %v", first)
	}

	code, stdout, stderr = runCapture(t, "-o", "json", "ca")
	if code != 0 {
		t.Fatalf("second ca exit %d: %s", code, stderr)
	}
	second := decodeObject(t, stdout)
	if second["changed"] != false {
		t.Fatalf("reused CA should report changed false: %v", second)
	}
	if second["sha256"] != first["sha256"] {
		t.Fatalf("fingerprint changed across a reuse: %v vs %v", first["sha256"], second["sha256"])
	}
}
