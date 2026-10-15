package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Error kinds msc reports. The exit code is the part a caller can branch on
// without reading stderr; the JSON envelope names the kind when the selected
// output is JSON. Two kinds share exit 1 (unavailable and internal). No kind
// shares a code with an outcome, because msc declares none: a non-zero status
// from the wrapped agent is that process's code, not an msc outcome.
const (
	kindUsage       = "usage"
	kindUnavailable = "unavailable"
	kindInternal    = "internal"
	kindNotFound    = "not_found"
)

func exitForKind(kind string) int {
	switch kind {
	case kindUsage:
		return exitUsage
	case kindNotFound:
		return exitNotFound
	default:
		return 1
	}
}

// applyOutput resolves auto to text on a terminal and JSON otherwise. An
// explicit -o or --json already stored on o.output wins, including -o text
// when stdout is a pipe.
func applyOutput(o *opts) {
	switch o.output {
	case outputJSON:
		o.asJSON = true
	case outputText:
		o.asJSON = false
	default:
		o.asJSON = !isTerminal(os.Stdout)
	}
}

// fail reports a failure and returns its exit code. Text mode is a human line
// on stderr. JSON mode's last stderr line is the error envelope, and nothing
// is written after it.
func fail(o *opts, kind, message, hint string) int {
	if o != nil && o.asJSON {
		writeErrorJSON(os.Stderr, kind, message, hint)
	} else {
		logerr("%s", message)
		if hint != "" {
			logf("%s", hint)
		}
	}
	return exitForKind(kind)
}

// writeErrorJSON writes one JSON line. Hint is omitted when empty. HTML
// escaping is off, matching the stdout encoder, so a URL in the message is
// not rewritten.
func writeErrorJSON(w io.Writer, kind, message, hint string) {
	body := map[string]string{
		"kind":    kind,
		"message": message,
	}
	if hint != "" {
		body["hint"] = hint
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"error": body}); err != nil {
		fmt.Fprintf(w, "{\"error\":{\"kind\":%q,\"message\":%q}}\n", kindInternal, "failed to encode error")
		return
	}
	_, _ = w.Write(buf.Bytes())
}
