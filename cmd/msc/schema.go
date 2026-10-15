package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/maci0/muninn-sidecar/internal/agents"
	"github.com/maci0/muninn-sidecar/internal/config"
	"github.com/maci0/muninn-sidecar/internal/grounding"
	"github.com/maci0/muninn-sidecar/internal/inject"
)

// schemaDoc is the clispec 0.3 document `msc schema` prints. It is built from
// the in-memory command tables and the build-stamped version. Nothing in this
// file reads config, a token, or the network.
type schemaDoc struct {
	Clispec     string          `json:"clispec"`
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Description string          `json:"description"`
	Output      schemaOutput    `json:"output"`
	GlobalArgs  []schemaArg     `json:"global_args"`
	Commands    []schemaCommand `json:"commands"`
	Errors      []schemaError   `json:"errors"`
}

type schemaOutput struct {
	TTY   string `json:"tty"`
	Piped string `json:"piped"`
}

type schemaArg struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}

type schemaCommand struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Effects      string         `json:"effects"`
	OutputKind   string         `json:"output_kind,omitempty"`
	MediaType    string         `json:"media_type,omitempty"`
	Cardinality  string         `json:"cardinality,omitempty"`
	Args         []schemaArg    `json:"args,omitempty"`
	OutputFields []schemaField  `json:"output_fields,omitempty"`
	Errors       []string       `json:"errors,omitempty"`
	Extensions   map[string]any `json:"extensions,omitempty"`
}

type schemaField struct {
	Name        string      `json:"name"`
	Type        string      `json:"type"`
	Nullable    bool        `json:"nullable,omitempty"`
	Enum        []string    `json:"enum,omitempty"`
	Items       *schemaType `json:"items,omitempty"`
	Description string      `json:"description,omitempty"`
}

type schemaType struct {
	Type string `json:"type"`
}

type schemaError struct {
	Kind        string `json:"kind"`
	ExitCode    int    `json:"exit_code"`
	Retryable   bool   `json:"retryable"`
	Description string `json:"description"`
}

func cliSchema() schemaDoc {
	doc := schemaDoc{
		Clispec:     "0.3",
		Name:        "msc",
		Version:     version,
		Description: "Transparent proxy that stores a coding agent's API traffic in MuninnDB and injects recalled memories.",
		Output:      schemaOutput{TTY: "text", Piped: "json"},
		GlobalArgs:  schemaGlobalArgs(),
		Errors:      schemaErrors(),
	}
	doc.Commands = append(doc.Commands, schemaDataCommands()...)
	for _, name := range agents.ListSorted() {
		doc.Commands = append(doc.Commands, schemaAgentCommand(name, agents.Registry[name]))
	}
	return doc
}

// schemaMatching returns doc with commands limited to path and to paths that
// start with it. The rest of the document stays. ok is false when nothing matches.
func schemaMatching(doc schemaDoc, path string) (schemaDoc, bool) {
	var kept []schemaCommand
	prefix := path + " "
	for _, c := range doc.Commands {
		if c.Name == path || strings.HasPrefix(c.Name, prefix) {
			kept = append(kept, c)
		}
	}
	if len(kept) == 0 {
		return doc, false
	}
	doc.Commands = kept
	return doc, true
}

func cmdSchema(o *opts, args []string) int {
	doc := cliSchema()
	if len(args) > 0 {
		path := strings.Join(args, " ")
		filtered, ok := schemaMatching(doc, path)
		if !ok {
			return fail(o, kindUsage, fmt.Sprintf("no command matches %q", path), "Run 'msc schema' for the full document.")
		}
		doc = filtered
	}
	// The document is the artifact. -o does not re-encode it: schema is
	// declared opaque application/json, and both text and json selections
	// print this document.
	if err := jsonEncoder(os.Stdout).Encode(doc); err != nil {
		return fail(o, kindInternal, "failed to encode schema: "+err.Error(), "")
	}
	return 0
}

func schemaErrors() []schemaError {
	return []schemaError{
		{
			Kind:        kindUsage,
			ExitCode:    exitUsage,
			Retryable:   false,
			Description: "The invocation was rejected: unknown command or flag, or a value the parser rejected. Nothing was attempted.",
		},
		{
			Kind:        kindUnavailable,
			ExitCode:    1,
			Retryable:   true,
			Description: "MuninnDB could not be reached.",
		},
		{
			Kind:        kindInternal,
			ExitCode:    1,
			Retryable:   false,
			Description: "msc failed while creating the proxy, writing the MITM CA, or encoding its own output.",
		},
		{
			Kind:        kindNotFound,
			ExitCode:    exitNotFound,
			Retryable:   false,
			Description: "The agent binary is not on PATH.",
		},
	}
}

func schemaGlobalArgs() []schemaArg {
	return []schemaArg{
		{
			Name:        "--output",
			Short:       "-o",
			Type:        "string",
			Enum:        []string{"auto", "text", "json"},
			Default:     "auto",
			Description: "Output format. auto is text on a terminal and JSON when stdout is not a terminal. An explicit value always wins.",
		},
		{
			Name:        "--json",
			Short:       "-j",
			Type:        "boolean",
			Description: "Synonym for --output json.",
		},
		{Name: "--help", Short: "-h", Type: "boolean", Description: "Show help. With a command or agent after it, show that topic."},
		{Name: "--version", Short: "-v", Type: "boolean", Description: "Print the version. Same as the version command."},
		{Name: "--debug", Short: "-d", Type: "boolean", Description: "Log at debug level on stderr."},
		{Name: "--quiet", Short: "-q", Type: "boolean", Description: "Suppress msc's own informational lines. Errors are still printed."},
		{Name: "--dry-run", Short: "-n", Type: "boolean", Description: "Print the resolved config and do not launch the agent. -o selects text or JSON for that preview."},
		{Name: "--force", Short: "-f", Type: "boolean", Description: "Launch even if MuninnDB is unreachable. Captures may be lost."},
		{Name: "--no-inject", Type: "boolean", Description: "Do not inject recalled memories."},
		{Name: "--no-auto-calibrate", Type: "boolean", Description: "Keep the injection threshold fixed."},
		{Name: "--no-redact", Type: "boolean", Description: "Store captured content without secret or personal-data redaction."},
		{Name: "--log-json", Type: "boolean", Description: "Write logs as JSON objects on stderr. This is not the data format selected by -o."},
		{Name: "--mitm", Type: "boolean", Description: "Intercept HTTPS with a local CA and a CONNECT proxy."},
		{
			Name:        "--mitm-host",
			Type:        "string[]",
			Description: "Also intercept HOST (repeatable, or comma-separated). Implies --mitm. * forces intercept-all.",
		},
		{
			Name:        "--inject-budget",
			Type:        "integer",
			Default:     inject.DefaultBudget,
			Description: fmt.Sprintf("Max tokens to inject per request (default %d).", inject.DefaultBudget),
		},
		{
			Name:        "--inject-min-score",
			Type:        "number",
			Default:     inject.DefaultMinScore,
			Description: fmt.Sprintf("Min cosine score to inject a memory, in (0,1] (default %g).", inject.DefaultMinScore),
		},
		{
			Name:        "--recall-mode",
			Type:        "string",
			Enum:        []string{"semantic", "recent", "balanced", "deep"},
			Default:     inject.DefaultRecallMode,
			Description: "MuninnDB recall mode.",
		},
		{
			Name:        "--ground-url",
			Type:        "string",
			Description: "Answer-grounding rerank via an OpenAI-compatible URL. The bearer token is OPENAI_API_KEY, not a flag.",
		},
		{Name: "--ground-cmd", Type: "string", Description: "Answer-grounding rerank via a CLI. Takes precedence over --ground-url."},
		{
			Name:        "--ground-model",
			Type:        "string",
			Default:     grounding.DefaultModel,
			Description: "Model name for --ground-url. Requires --ground-url or --ground-cmd.",
		},
		{
			Name:        "--ground-topk",
			Type:        "integer",
			Default:     inject.DefaultGroundTopK,
			Description: "Candidates to ground per recall. Requires --ground-url or --ground-cmd.",
		},
		{
			Name:        "--ground-timeout",
			Type:        "string",
			Default:     grounding.DefaultTimeout.String(),
			Description: "In-flight grounding-call timeout. Requires --ground-url or --ground-cmd.",
		},
		{
			Name: "--vault",
			Type: "string",
			Description: "MuninnDB vault. The flag overrides MSC_VAULT. Unset, the vault is the " +
				"current directory name, then " + config.DefaultVault + ".",
		},
		{
			Name:        "--mcp-url",
			Type:        "string",
			Default:     config.DefaultMCPURL,
			Description: "MuninnDB MCP endpoint. The flag overrides MUNINN_MCP_URL.",
		},
		{
			Name: "--token",
			Type: "string",
			Description: "MuninnDB bearer token. Prefer MUNINN_TOKEN, or the token file " +
				"(MUNINN_TOKEN_FILE, default ~/.muninn/mcp.token): a flag is visible in the process list. " +
				"The flag still works and msc warns when it is used. The value is never printed.",
		},
	}
}

func schemaDataCommands() []schemaCommand {
	usageInternal := []string{kindUsage, kindInternal}
	return []schemaCommand{
		{
			Name:        "list",
			Description: "List the agents msc can wrap. JSON is an object with an items array, one element per agent. The set is the built-in registry, so the result is bounded and is not paginated.",
			Effects:     "read_only",
			OutputKind:  "data",
			Cardinality: "bounded",
			OutputFields: []schemaField{
				{Name: "name", Type: "string"},
				{Name: "env_key", Type: "string", Description: "Env var msc overrides, or a detection hint when the agent is launched with a flag."},
				{Name: "base_url_source", Type: "string", Description: "Where the agent reads its API base URL from."},
				{Name: "extra_env_keys", Type: "array", Items: &schemaType{Type: "string"}, Description: "Further env vars set to the proxy URL. Omitted when there are none."},
				{Name: "default_url", Type: "string"},
			},
			Errors: usageInternal,
		},
		{
			Name:        "status",
			Description: "Report whether MuninnDB is reachable and, when it answers, the vault's memory count and health. Unreachable is kind unavailable (exit 1): the report is still on stdout, and in JSON mode the error envelope is the last stderr line.",
			Effects:     "read_only",
			OutputKind:  "data",
			Cardinality: "single",
			OutputFields: []schemaField{
				{Name: "mcp_url", Type: "string", Description: "Resolved endpoint, with any userinfo redacted."},
				{Name: "vault", Type: "string"},
				{Name: "status", Type: "string", Enum: []string{"reachable", "unreachable"}},
				{Name: "error", Type: "string", Nullable: true, Description: "Probe error when status is unreachable. Absent when the endpoint answered."},
				{Name: "memories", Type: "integer", Nullable: true, Description: "Vault memory count. Absent when the status tool did not answer."},
				{Name: "vault_health", Type: "string", Nullable: true, Description: "Vault health. Absent when the status tool did not answer."},
			},
			Errors: []string{kindUsage, kindUnavailable, kindInternal},
		},
		{
			Name:        "ca",
			Description: "Create the TLS-MITM CA if it is missing, or reuse the one on disk, and print its certificate path and SHA-256 fingerprint. Repeating the command converges: exit 0 either way, and JSON includes changed (false when the cert on disk was reused).",
			Effects:     "idempotent",
			OutputKind:  "data",
			Cardinality: "single",
			OutputFields: []schemaField{
				{Name: "path", Type: "string"},
				{Name: "sha256", Type: "string", Description: "Colon-separated SHA-256 fingerprint of the certificate."},
				{Name: "certificate", Type: "string", Description: "PEM certificate."},
				{Name: "changed", Type: "boolean", Description: "True when this run created or regenerated the CA. False when the cert on disk was reused."},
			},
			Errors: usageInternal,
		},
		{
			Name:        "version",
			Description: "Print the version, commit, build date, Go version, and platform. The version string is the one stamped at build time.",
			Effects:     "read_only",
			OutputKind:  "data",
			Cardinality: "single",
			OutputFields: []schemaField{
				{Name: "version", Type: "string"},
				{Name: "commit", Type: "string"},
				{Name: "date", Type: "string"},
				{Name: "go", Type: "string"},
				{Name: "os", Type: "string"},
				{Name: "arch", Type: "string"},
			},
			Errors: usageInternal,
		},
		{
			Name:        "schema",
			Description: "Print this clispec 0.3 document as JSON. Does not read a config file, a token, or the network. A command path limits commands to that path and to paths that start with it. -o does not change a successful print: stdout is always this document.",
			Effects:     "read_only",
			OutputKind:  "opaque",
			MediaType:   "application/json",
			Args: []schemaArg{{
				Name:        "path",
				Type:        "string",
				Description: "Command path to keep. Omit it for every command.",
			}},
			Errors: usageInternal,
		},
		{
			Name:        "help",
			Description: "Print help text for the tool, or for one command or agent. -o does not change a successful print.",
			Effects:     "read_only",
			OutputKind:  "opaque",
			MediaType:   "text/plain",
			Args: []schemaArg{{
				Name:        "topic",
				Type:        "string",
				Description: "Command or agent. Omit it for the global usage.",
			}},
			Errors: []string{kindUsage},
		},
		{
			Name:        "completion",
			Description: "Write a shell completion script to stdout. -o does not change a successful print.",
			Effects:     "read_only",
			OutputKind:  "opaque",
			MediaType:   "text/plain",
			Args: []schemaArg{{
				Name:        "shell",
				Type:        "string",
				Required:    true,
				Enum:        []string{"bash", "zsh", "fish"},
				Description: "Shell the script completes.",
			}},
			Errors: []string{kindUsage},
		},
	}
}

func schemaAgentCommand(name string, a agents.Agent) schemaCommand {
	return schemaCommand{
		Name: name,
		Description: fmt.Sprintf(
			"Wrap the %s agent and proxy its API traffic through MuninnDB. A retry starts another session and cannot be made safe. --dry-run previews the resolved config without launching, and -o applies to that preview only. Without --dry-run, stdout is the agent's own output and its exit code is returned unchanged (128+N if a signal killed it); that code is not an msc error.",
			name,
		),
		Effects:    "non_idempotent",
		OutputKind: "opaque",
		MediaType:  "application/octet-stream",
		Args: []schemaArg{{
			Name:        "agent-args",
			Type:        "string[]",
			Description: "Arguments passed through to the agent unmodified.",
		}},
		Errors: []string{kindUsage, kindUnavailable, kindInternal, kindNotFound},
		Extensions: map[string]any{
			"base_url_source":  a.BaseURLSource(),
			"default_upstream": a.DefaultURL,
			"dry_run_fields": []string{
				"agent", "binary", "upstream", "env", "proxy_args", "vault",
				"muninn_url", "muninn_status", "muninn_error", "inject",
				"inject_budget", "inject_min_score", "inject_recall_mode",
				"inject_calibration", "mitm", "mitm_hosts", "mitm_ca_cert",
			},
		},
	}
}
