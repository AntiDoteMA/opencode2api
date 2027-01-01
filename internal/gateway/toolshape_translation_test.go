package gateway

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	wire "opencode2api/internal/protocol"
)

func hermesToolPayload(t *testing.T) map[string]any {
	t.Helper()
	raw := `{
		"model": "deepseek-v4.1-flash-free",
		"messages": [{"role": "user", "content": "hello"}],
		"tools": [
			{"type":"function","function":{"name":"terminal","description":"Run a command","parameters":{"type":"object","properties":{"command":{"type":"string"},"background":{"type":"boolean"},"timeout":{"type":"integer"},"workdir":{"type":"string"},"pty":{"type":"boolean"},"notify":{}},"required":["command"]}}},
			{"type":"function","function":{"name":"read_file","description":"Read a file","parameters":{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"integer"},"limit":{"type":"integer"}},"required":["path"]}}},
			{"type":"function","function":{"name":"write_file","description":"Write a file","parameters":{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}}},
			{"type":"function","function":{"name":"patch","description":"Patch a file","parameters":{"type":"object","properties":{"path":{"type":"string"},"old_string":{"type":"string"},"new_string":{"type":"string"},"replace_all":{"type":"boolean"}},"required":["path","old_string","new_string"]}}},
			{"type":"function","function":{"name":"search_files","description":"Search files","parameters":{"type":"object","properties":{"pattern":{"type":"string"},"target":{"type":"string"},"path":{"type":"string"},"file_glob":{"type":"string"},"limit":{"type":"integer"},"offset":{"type":"integer"},"order":{"type":"string"},"output_mode":{"type":"string"},"context":{"type":"integer"}},"required":["pattern"]}}},
			{"type":"function","function":{"name":"web_extract","description":"Extract pages","parameters":{"type":"object","properties":{"urls":{"type":"array"},"char_limit":{"type":"integer"}},"required":["urls"]}}},
			{"type":"function","function":{"name":"web_search","description":"Search the web","parameters":{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"required":["query"]}}},
			{"type":"function","function":{"name":"clarify","description":"Ask the user","parameters":{"type":"object","properties":{"questions":{"type":"array"}},"required":["questions"]}}},
			{"type":"function","function":{"name":"delegate_task","description":"Delegate work","parameters":{"type":"object","properties":{"tasks":{"type":"array"},"action":{"type":"string"},"subagent_id":{"type":"string"},"message":{"type":"string"}}}}},
			{"type":"function","function":{"name":"skill_view","description":"View a skill","parameters":{"type":"object","properties":{"name":{"type":"string"},"file_path":{"type":"string"}},"required":["name"]}}},
			{"type":"function","function":{"name":"execute_code","description":"Execute Python","parameters":{"type":"object","properties":{"code":{"type":"string"},"reset":{"type":"boolean"}},"required":["code"]}}}
		]
	}`
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestHermesOfficialToolCallsRestoreAndTranslate(t *testing.T) {
	payload := hermesToolPayload(t)
	renames, changed := renameAndCompleteTools(payload, wire.Chat, false, "linux")
	if !changed || renames == nil {
		t.Fatal("expected shaping to modify the request")
	}
	bindings := map[string]string{
		"shell":     "terminal",
		"read":      "read_file",
		"write":     "write_file",
		"edit":      "patch",
		"glob":      "search_files",
		"grep":      "search_files",
		"webfetch":  "web_extract",
		"websearch": "web_search",
		"question":  "clarify",
		"subagent":  "delegate_task",
		"skill":     "skill_view",
		"execute":   "execute_code",
	}
	for official, want := range bindings {
		got, ok := renames.Official(official)
		if !ok || got != want {
			t.Fatalf("official %q bound to %q (ok=%v), want %q", official, got, ok, want)
		}
	}

	cases := []struct {
		official string
		args     string
		wantName string
		wantArgs map[string]any
	}{
		{"shell", `{"command":"ls","timeout":120000,"background":true,"workdir":"/tmp"}`, "terminal", map[string]any{"command": "ls", "timeout": float64(120), "background": true, "workdir": "/tmp"}},
		{"read", `{"path":"a.txt","offset":2,"limit":5}`, "read_file", map[string]any{"path": "a.txt", "offset": float64(2), "limit": float64(5)}},
		{"write", `{"path":"a.txt","content":"hi"}`, "write_file", map[string]any{"path": "a.txt", "content": "hi"}},
		{"edit", `{"path":"a.txt","oldString":"a","newString":"b","replaceAll":true}`, "patch", map[string]any{"path": "a.txt", "old_string": "a", "new_string": "b", "replace_all": true}},
		{"glob", `{"pattern":"*.go","path":".","limit":10,"hidden":true}`, "search_files", map[string]any{"pattern": "*.go", "target": "files", "path": ".", "limit": float64(10)}},
		{"grep", `{"pattern":"foo","path":".","include":"*.go","limit":5}`, "search_files", map[string]any{"target": "content", "pattern": "foo", "path": ".", "limit": float64(5), "file_glob": "*.go"}},
		{"webfetch", `{"url":"https://example.com","format":"markdown","timeout":30}`, "web_extract", map[string]any{"urls": []any{"https://example.com"}}},
		{"websearch", `{"query":"news","numResults":3}`, "web_search", map[string]any{"query": "news", "limit": float64(3)}},
		{"question", `{"questions":[{"question":"Pick","header":"H","options":[{"label":"A","description":"a"}],"multiple":true}]}`, "clarify", map[string]any{"questions": []any{map[string]any{"question": "Pick", "choices": []any{"A"}, "multi_select": true}}}},
		{"subagent", `{"agent":"general","description":"label","prompt":"do it"}`, "delegate_task", map[string]any{"tasks": []any{map[string]any{"goal": "do it"}}}},
		{"skill", `{"id":"opencode"}`, "skill_view", map[string]any{"name": "opencode"}},
		{"execute", `{"code":"print(1)"}`, "execute_code", map[string]any{"code": "print(1)"}},
	}
	for _, tc := range cases {
		response := map[string]any{
			"choices": []any{map[string]any{
				"index": 0,
				"message": map[string]any{
					"role": "assistant",
					"tool_calls": []any{map[string]any{
						"id":   "call_1",
						"type": "function",
						"function": map[string]any{
							"name":      tc.official,
							"arguments": tc.args,
						},
					}},
				},
			}},
		}
		raw, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		restored := wire.RenameResponseTool(raw, wire.Chat, renames)
		var decoded map[string]any
		if err := json.Unmarshal(restored, &decoded); err != nil {
			t.Fatal(err)
		}
		choices := decoded["choices"].([]any)
		message := choices[0].(map[string]any)["message"].(map[string]any)
		call := message["tool_calls"].([]any)[0].(map[string]any)
		function := call["function"].(map[string]any)
		if got := function["name"]; got != tc.wantName {
			t.Errorf("%s: restored name %v, want %s", tc.official, got, tc.wantName)
		}
		var gotArgs map[string]any
		if err := json.Unmarshal([]byte(function["arguments"].(string)), &gotArgs); err != nil {
			t.Errorf("%s: translated arguments invalid: %v", tc.official, err)
			continue
		}
		if !jsonEqual(gotArgs, tc.wantArgs) {
			t.Errorf("%s: translated args %#v, want %#v", tc.official, gotArgs, tc.wantArgs)
		}
	}
}

func TestHermesStreamedOfficialCallArgumentsTranslate(t *testing.T) {
	payload := hermesToolPayload(t)
	renames, changed := renameAndCompleteTools(payload, wire.Chat, false, "linux")
	if !changed || renames == nil {
		t.Fatal("expected shaping to modify the request")
	}
	stream := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"edit","arguments":""}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":\"a.txt\",\"old"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"String\":\"x\",\"newString\":\"y\"}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
	}, "\n\n") + "\n\n"
	output, err := io.ReadAll(wire.RenameStreamReader(strings.NewReader(stream), wire.Chat, renames))
	if err != nil {
		t.Fatal(err)
	}
	name := ""
	var args strings.Builder
	sawFinish := false
	for _, line := range strings.Split(string(output), "\n") {
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &frame); err != nil {
			t.Fatalf("invalid output frame %q: %v", line, err)
		}
		choices, _ := frame["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		choice, _ := choices[0].(map[string]any)
		if reason, ok := choice["finish_reason"].(string); ok && reason != "" {
			sawFinish = true
		}
		delta, _ := choice["delta"].(map[string]any)
		for _, rawCall := range sliceOfAny(delta["tool_calls"]) {
			call, _ := rawCall.(map[string]any)
			function, _ := call["function"].(map[string]any)
			if value, ok := function["name"].(string); ok && value != "" {
				name = value
			}
			if value, ok := function["arguments"].(string); ok {
				args.WriteString(value)
			}
		}
	}
	if name != "patch" {
		t.Fatalf("streamed tool name = %q, want patch", name)
	}
	if !sawFinish {
		t.Fatal("stream lost its finish_reason frame")
	}
	var gotArgs map[string]any
	if err := json.Unmarshal([]byte(args.String()), &gotArgs); err != nil {
		t.Fatalf("streamed arguments %q are invalid: %v", args.String(), err)
	}
	wantArgs := map[string]any{"path": "a.txt", "old_string": "x", "new_string": "y"}
	if !jsonEqual(gotArgs, wantArgs) {
		t.Fatalf("streamed args %#v, want %#v", gotArgs, wantArgs)
	}
}

func sliceOfAny(raw any) []any {
	items, _ := raw.([]any)
	return items
}

func jsonEqual(a, b map[string]any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}
