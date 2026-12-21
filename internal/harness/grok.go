package harness

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// Grok runs xAI's Grok Build CLI headless and reads its streaming-messages-json
// output, which has the same events as Claude Code's stream-json: system,
// assistant, user and result. The task goes on stdin, and the instructions go
// in --rules, which Grok appends to its own system prompt.
type Grok struct{}

func (Grok) Name() string { return "grok" }

func (Grok) Command(request Request) ([]string, string) {
	args := []string{"grok", "-p", "--output-format", "streaming-messages-json", "--always-approve", "--rules", request.System}
	if request.Model != "" {
		args = append(args, "--model", request.Model)
	}
	return args, request.Prompt
}

// grokEvents are the event types Grok's streaming-messages-json writes. A JSON
// line of any other type is not Grok's, so it passes through.
var grokEvents = map[string]bool{"system": true, "assistant": true, "user": true, "result": true}

// Format copies Grok's streaming-messages-json output from r to w as readable
// lines. A Grok account signed in with a subscription reports a cost of 0, so
// a run that spent tokens at no reported cost marks the cost as unknown.
func (Grok) Format(r io.Reader, w io.Writer, cwd string) (*Usage, error) {
	var usage *Usage
	var model string
	err := eachLine(r, w, cwd, func(line string) ([]string, bool) {
		var parsed event
		if json.Unmarshal([]byte(line), &parsed) != nil || !grokEvents[parsed.Type] {
			return nil, false
		}
		if parsed.Type == "system" && parsed.Subtype == "init" && parsed.Model != "" {
			model = parsed.Model
		}
		if parsed.Type == "result" {
			u := parsed.Usage
			usage = &Usage{Tokens: u.Input + u.Output + u.CacheCreation + u.CacheRead}
			if parsed.TotalCost != nil && *parsed.TotalCost > 0 {
				usage.Cost = *parsed.TotalCost
			} else {
				usage.CostUnknown = usage.Tokens > 0
			}
		}
		return describeGrok(parsed, cwd), true
	})
	return withModel(usage, model), err
}

func describeGrok(e event, cwd string) []string {
	switch e.Type {
	case "system":
		if e.Subtype == "init" && e.Model != "" {
			return []string{"Grok started with " + e.Model}
		}
	case "assistant":
		var lines []string
		for _, b := range e.Message.Content {
			switch b.Type {
			case "text":
				if text := strings.TrimSpace(b.Text); text != "" {
					lines = append(lines, text)
				}
			case "tool_use":
				lines = append(lines, ActionPrefix+grokAction(b, cwd))
			}
		}
		return lines
	case "user":
		var lines []string
		for _, b := range e.Message.Content {
			if b.Type == "tool_result" && b.IsError {
				lines = append(lines, "  failed: "+firstLine(resultText(b.Content), 200))
			}
		}
		return lines
	case "result":
		summary := fmt.Sprintf("Finished after %d turns in %s", e.NumTurns, (time.Duration(e.DurationMS) * time.Millisecond).Round(time.Second))
		if e.TotalCost != nil && *e.TotalCost > 0 {
			summary += fmt.Sprintf(", $%.2f", *e.TotalCost)
		}
		if e.IsError {
			summary = "Stopped (" + e.Subtype + ") after " + strings.TrimPrefix(summary, "Finished after ")
		}
		return []string{summary}
	}
	return nil
}

// grokAction names one of Grok's tool calls in a few words.
func grokAction(b block, cwd string) string {
	text := func(keys ...string) string {
		for _, key := range keys {
			if value, _ := b.Input[key].(string); value != "" {
				return value
			}
		}
		return ""
	}
	path := func() string { return relative(cwd, text("target_file", "file_path", "path")) }
	switch b.Name {
	case "run_terminal_command", "run_terminal_cmd", "bash":
		return "Run " + firstLine(text("command"), 160)
	case "read_file":
		return "Read " + path()
	case "search_replace":
		return "Edit " + path()
	case "write":
		return "Write " + path()
	case "Delete", "delete_file":
		return "Delete " + path()
	case "grep", "grep_search":
		return "Search for " + firstLine(text("pattern", "query"), 120)
	case "glob", "list_dir":
		// Grok's glob puts a pattern and a plain folder in the same key.
		target := text("pattern", "glob_pattern", "target_directory", "path")
		if strings.ContainsAny(target, "*?[{") {
			return "Find " + firstLine(target, 120)
		}
		return "List " + relative(cwd, target)
	case "web_fetch":
		return "Fetch " + text("url")
	case "web_search":
		return "Search the web for " + firstLine(text("query"), 120)
	case "spawn_subagent", "task":
		return "Start a subagent: " + firstLine(text("description", "prompt"), 120)
	case "todo_write":
		return "Update the plan"
	}
	return "Use " + b.Name
}
