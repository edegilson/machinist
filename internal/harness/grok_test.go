package harness

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// grokStream is shaped like a real `grok -p --output-format
// streaming-messages-json` run: thinking blocks, Grok's own tool names and
// input keys, and a subscription login that reports no cost.
const grokStream = `{"type":"system","subtype":"init","session_id":"s1","apiKeySource":"oauth","model":"grok-4.7","cwd":"/work","permissionMode":"bypassPermissions","tools":["run_terminal_command","read_file"]}
{"type":"assistant","message":{"id":"msg_0","role":"assistant","model":"grok-4.7","content":[{"type":"thinking","thinking":"Let me look.","signature":""},{"type":"text","text":"I'll read the upload code first.\n"},{"type":"tool_use","id":"c1","name":"read_file","input":{"target_file":"/work/src/upload.ts"}},{"type":"tool_use","id":"c2","name":"glob","input":{"target_directory":"/work/src"}},{"type":"tool_use","id":"c2b","name":"glob","input":{"target_directory":"**/*.md"}}],"stop_reason":"tool_use"}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":"{\"type\":\"ReadFile\"}","is_error":false}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c3","name":"run_terminal_command","input":{"command":"npm test -- upload\nnpm run lint","description":"Run tests"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c3","content":"FAIL src/upload.test.ts\nmore","is_error":true}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"c4","name":"search_replace","input":{"file_path":"/work/src/upload.ts"}},{"type":"tool_use","id":"c5","name":"write","input":{"file_path":"/work/src/retry.ts","content":"x"}},{"type":"tool_use","id":"c6","name":"grep","input":{"pattern":"retry"}},{"type":"tool_use","id":"c7","name":"use_tool","input":{}}]}}
Hooks loaded with 1 error. See /hooks or grok inspect.
{"type":"result","subtype":"success","is_error":false,"duration_ms":12910,"duration_api_ms":0,"num_turns":3,"result":"Done.","stop_reason":"end_turn","total_cost_usd":0.0,"usage":{"input_tokens":35190,"output_tokens":366,"cache_read_input_tokens":77184,"cache_creation_input_tokens":0,"server_tool_use":{"web_search_requests":0}},"modelUsage":{},"session_id":"s1"}
`

func TestGrokFormatTurnsStreamingMessagesJSONIntoLines(t *testing.T) {
	var out bytes.Buffer
	usage, err := Grok{}.Format(strings.NewReader(grokStream), &out, "/work")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"Grok started with grok-4.7",
		"I'll read the upload code first.",
		"▸ Read src/upload.ts",
		"▸ List src",
		"▸ Find **/*.md",
		"▸ Run npm test -- upload",
		"  failed: FAIL src/upload.test.ts",
		"▸ Edit src/upload.ts",
		"▸ Write src/retry.ts",
		"▸ Search for retry",
		"▸ Use use_tool",
		"Hooks loaded with 1 error. See /hooks or grok inspect.",
		"Finished after 3 turns in 13s",
		"",
	}, "\n")
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
	if usage == nil || usage.Tokens != 112740 || usage.Cost != 0 || !usage.CostUnknown || usage.Model != "grok-4.7" {
		t.Fatalf("usage = %+v", usage)
	}
}

func TestGrokFormatReportsAPaidCost(t *testing.T) {
	var out bytes.Buffer
	line := `{"type":"result","subtype":"success","is_error":false,"num_turns":7,"duration_ms":4000,"total_cost_usd":0.0127,"usage":{"input_tokens":812,"output_tokens":210,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}`
	usage, err := Grok{}.Format(strings.NewReader(line+"\n"), &out, "")
	if err != nil {
		t.Fatal(err)
	}
	if usage == nil || usage.Tokens != 1022 || usage.Cost != 0.0127 || usage.CostUnknown {
		t.Fatalf("usage = %+v", usage)
	}
	if out.String() != "Finished after 7 turns in 4s, $0.01\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestGrokFormatSaysWhenARunStops(t *testing.T) {
	var out bytes.Buffer
	line := `{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":2,"duration_ms":1000,"total_cost_usd":0.0,"usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}`
	usage, err := Grok{}.Format(strings.NewReader(line+"\n"), &out, "")
	if err != nil {
		t.Fatal(err)
	}
	if usage == nil || usage.CostUnknown {
		t.Fatalf("usage = %+v", usage)
	}
	if out.String() != "Stopped (error_max_turns) after 2 turns in 1s\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestGrokCommandLeavesOutAnEmptyModel(t *testing.T) {
	args, stdin := Grok{}.Command(Request{System: "Rules.", Prompt: "--help"})
	if slices.Contains(args, "--model") || stdin != "--help" {
		t.Fatalf("args = %q, stdin = %q", args, stdin)
	}
}
