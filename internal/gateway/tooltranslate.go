package gateway

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
)

// buildOfficialToolTransform returns a translator from an official tool call's
// arguments to the client tool bound to that official name. The declared
// client property names steer key spellings (for example file_path versus path
// for read/write/edit), and a nil result means the arguments pass through
// unchanged. Every Hermes equivalent and the Claude Code equivalents already
// bound by candidate name are covered.
func buildOfficialToolTransform(official, client string, props map[string]bool) func(map[string]any) map[string]any {
	fold := foldedClientToolName(client)
	switch strings.ToLower(official) {
	case "read":
		fallback := "path"
		if fold == "read" {
			fallback = "file_path"
		}
		target := pickDeclaredProp(props, fallback, "path", "file_path", "filePath")
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			copyMappedArg(out, target, args, "path", "filePath", "file_path")
			copyMappedArg(out, "offset", args, "offset")
			copyMappedArg(out, "limit", args, "limit")
			return filterDeclaredProps(out, props)
		}
	case "write":
		fallback := "path"
		if fold == "write" {
			fallback = "file_path"
		}
		target := pickDeclaredProp(props, fallback, "path", "file_path", "filePath")
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			copyMappedArg(out, target, args, "path", "filePath", "file_path")
			copyMappedArg(out, "content", args, "content")
			return filterDeclaredProps(out, props)
		}
	case "edit":
		fallback := "file_path"
		if fold == "patch" || fold == "edit" {
			fallback = "path"
			if fold == "edit" {
				fallback = "file_path"
			}
		}
		pathKey := pickDeclaredProp(props, fallback, "path", "file_path", "filePath")
		oldKey := pickDeclaredProp(props, "old_string", "old_string", "oldString")
		newKey := pickDeclaredProp(props, "new_string", "new_string", "newString")
		replaceKey := pickDeclaredProp(props, "replace_all", "replace_all", "replaceAll")
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			copyMappedArg(out, pathKey, args, "path", "filePath", "file_path")
			copyMappedArg(out, oldKey, args, "oldString", "old_string")
			copyMappedArg(out, newKey, args, "newString", "new_string")
			copyMappedArg(out, replaceKey, args, "replaceAll", "replace_all")
			if patchText, ok := args["patch"]; ok && (props == nil || props["patch"]) {
				out["patch"] = patchText
			}
			return filterDeclaredProps(out, props)
		}
	case "glob":
		isSearchFiles := fold == "searchfiles" || (len(props) > 0 && props["target"])
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			copyMappedArg(out, "pattern", args, "pattern")
			if isSearchFiles {
				out["target"] = "files"
				copyMappedArg(out, "path", args, "path")
				copyMappedArg(out, "limit", args, "limit")
			} else {
				copyMappedArg(out, "path", args, "path")
				copyMappedArg(out, "hidden", args, "hidden")
				copyMappedArg(out, "limit", args, "limit")
			}
			return filterDeclaredProps(out, props)
		}
	case "grep":
		isSearchFiles := fold == "searchfiles" || (len(props) > 0 && (props["file_glob"] || props["target"]))
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			pattern, _ := stringArg(args, "pattern")
			if isSearchFiles {
				if literal, _ := boolArg(args, "literal"); literal && pattern != "" {
					pattern = regexp.QuoteMeta(pattern)
				}
				if caseSensitive, ok := boolArg(args, "caseSensitive"); ok && !caseSensitive && pattern != "" {
					pattern = "(?i)" + pattern
				}
				out["target"] = "content"
				if pattern != "" {
					out["pattern"] = pattern
				}
				copyMappedArg(out, "path", args, "path")
				copyMappedArg(out, "limit", args, "limit")
				copyMappedArg(out, "offset", args, "offset")
				copyMappedArg(out, "file_glob", args, "include", "glob", "file_glob")
			} else {
				if pattern != "" {
					out["pattern"] = pattern
				}
				copyMappedArg(out, "path", args, "path")
				include, hasInclude := firstArgValue(args, "include", "glob", "file_glob")
				if hasInclude {
					switch {
					case len(props) > 0 && props["glob"] && !props["include"]:
						out["glob"] = include
					case len(props) == 0 || props["include"]:
						out["include"] = include
					}
				}
				copyMappedArg(out, "glob", args, "glob")
				copyMappedArg(out, "limit", args, "limit")
				copyMappedArg(out, "literal", args, "literal")
				copyMappedArg(out, "caseSensitive", args, "caseSensitive")
			}
			return filterDeclaredProps(out, props)
		}
	case "shell", "bash":
		return func(args map[string]any) map[string]any {
			out := copyArgs(args)
			if fold == "terminal" || (len(props) > 0 && props["pty"] && props["notify"]) {
				if value, ok := args["timeout"]; ok {
					if ms, ok := numericFloat(value); ok {
						seconds := int64(math.Ceil(ms / 1000.0))
						if seconds < 1 {
							seconds = 1
						}
						out["timeout"] = seconds
					}
				}
			}
			return filterDeclaredProps(out, props)
		}
	case "webfetch":
		isExtract := fold == "webextract" || (len(props) > 0 && props["urls"] && !props["url"])
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			if isExtract {
				if url, ok := stringArg(args, "url"); ok && url != "" {
					out["urls"] = []any{url}
				} else if urls, ok := args["urls"]; ok {
					out["urls"] = urls
				}
				copyMappedArg(out, "char_limit", args, "char_limit")
			} else {
				if value, ok := firstArgValue(args, "url", "urls"); ok {
					out["url"] = value
				}
				copyMappedArg(out, "format", args, "format")
				copyMappedArg(out, "timeout", args, "timeout")
			}
			return filterDeclaredProps(out, props)
		}
	case "websearch":
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			copyMappedArg(out, "query", args, "query")
			if len(props) > 0 && props["limit"] {
				if value, ok := firstArgValue(args, "limit", "numResults", "num_results"); ok {
					out["limit"] = value
				}
			} else if len(props) == 0 {
				copyMappedArg(out, "limit", args, "limit")
			}
			return filterDeclaredProps(out, props)
		}
	case "question":
		isClarify := fold == "clarify"
		return func(args map[string]any) map[string]any {
			rawQuestions, _ := args["questions"].([]any)
			questions := make([]any, 0, len(rawQuestions))
			for _, rawQuestion := range rawQuestions {
				question, _ := rawQuestion.(map[string]any)
				if question == nil {
					continue
				}
				converted := map[string]any{}
				if text, ok := question["question"]; ok {
					converted["question"] = text
				}
				if isClarify {
					if choices, ok := question["choices"]; ok {
						converted["choices"] = choices
					} else if options, ok := question["options"].([]any); ok {
						choices := make([]any, 0, len(options))
						for _, rawOption := range options {
							switch option := rawOption.(type) {
							case string:
								choices = append(choices, option)
							case map[string]any:
								if label, ok := option["label"].(string); ok && label != "" {
									choices = append(choices, label)
								} else if text, ok := option["text"].(string); ok && text != "" {
									choices = append(choices, text)
								}
							}
						}
						converted["choices"] = choices
					}
					if multi, ok := firstArgValue(question, "multi_select", "multiSelect", "multiple"); ok {
						converted["multi_select"] = multi
					}
				} else {
					for _, key := range []string{"header", "options", "choices"} {
						if value, ok := question[key]; ok {
							converted[key] = value
						}
					}
					if multi, ok := firstArgValue(question, "multiSelect", "multi_select", "multiple"); ok {
						if fold == "askuserquestion" {
							converted["multiSelect"] = multi
						} else {
							converted["multiple"] = multi
						}
					}
				}
				questions = append(questions, converted)
			}
			out := map[string]any{"questions": questions}
			return filterDeclaredProps(out, props)
		}
	case "skill":
		isSkillView := fold == "skillview"
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			if isSkillView {
				copyMappedArg(out, "name", args, "id", "name", "skill")
				copyMappedArg(out, "file_path", args, "file_path")
				return filterDeclaredProps(out, props)
			}
			target := ""
			for _, candidate := range []string{"name", "id", "skill", "skill_name"} {
				if len(props) > 0 && props[candidate] {
					target = candidate
					break
				}
			}
			if target == "" {
				return filterDeclaredProps(copyArgs(args), props)
			}
			copyMappedArg(out, target, args, "id", "name", "skill", "skill_name")
			copyMappedArg(out, "file_path", args, "file_path")
			return filterDeclaredProps(out, props)
		}
	case "subagent", "task":
		isDelegate := fold == "delegatetask" || (len(props) > 0 && props["tasks"])
		return func(args map[string]any) map[string]any {
			out := map[string]any{}
			if isDelegate {
				goal, _ := firstStringArg(args, "prompt", "goal", "description")
				task := map[string]any{}
				if goal != "" {
					task["goal"] = goal
				}
				copyMappedArg(task, "context", args, "context")
				out["tasks"] = []any{task}
				return filterDeclaredProps(out, props)
			}
			copyMappedArg(out, "description", args, "description")
			prompt, hasPrompt := firstArgValue(args, "prompt", "goal")
			if hasPrompt {
				out["prompt"] = prompt
			}
			if len(props) > 0 && props["subagent_type"] {
				copyMappedArg(out, "subagent_type", args, "subagent_type", "agent", "subagentType")
			} else if len(props) > 0 && props["agent"] {
				copyMappedArg(out, "agent", args, "agent", "subagent_type", "subagentType")
			} else {
				copyMappedArg(out, "subagent_type", args, "subagent_type", "agent", "subagentType")
			}
			copyMappedArg(out, "task_id", args, "task_id", "sessionID")
			copyMappedArg(out, "command", args, "command")
			return filterDeclaredProps(out, props)
		}
	case "execute":
		return func(args map[string]any) map[string]any {
			return filterDeclaredProps(copyArgs(args), props)
		}
	default:
		return nil
	}
}

func foldedClientToolName(name string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(name) {
		switch char {
		case '_', '-', '.', ' ', '\t', '\r', '\n':
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

func pickDeclaredProp(props map[string]bool, fallback string, candidates ...string) string {
	if len(props) > 0 {
		for _, candidate := range candidates {
			if props[candidate] {
				return candidate
			}
		}
		return fallback
	}
	return fallback
}

func filterDeclaredProps(out map[string]any, props map[string]bool) map[string]any {
	if len(props) == 0 {
		return out
	}
	filtered := make(map[string]any, len(out))
	for key, value := range out {
		if props[key] {
			filtered[key] = value
		}
	}
	return filtered
}

func copyArgs(args map[string]any) map[string]any {
	out := make(map[string]any, len(args))
	for key, value := range args {
		out[key] = value
	}
	return out
}

func copyMappedArg(out map[string]any, target string, args map[string]any, sources ...string) {
	if target == "" {
		return
	}
	if value, ok := firstArgValue(args, sources...); ok {
		out[target] = value
	}
}

func firstArgValue(args map[string]any, keys ...string) (any, bool) {
	for _, key := range keys {
		if value, ok := args[key]; ok && value != nil {
			return value, true
		}
	}
	return nil, false
}

func firstStringArg(args map[string]any, keys ...string) (string, bool) {
	value, ok := firstArgValue(args, keys...)
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func stringArg(args map[string]any, key string) (string, bool) {
	value, ok := args[key]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func boolArg(args map[string]any, key string) (bool, bool) {
	value, ok := args[key]
	if !ok {
		return false, false
	}
	flag, ok := value.(bool)
	return flag, ok
}

func numericFloat(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}
