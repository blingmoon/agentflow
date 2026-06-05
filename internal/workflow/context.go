package workflow

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var templatePattern = regexp.MustCompile(`\{\{\s*workflow\.([a-zA-Z0-9_.-]+)\s*\}\}`)

func NormalizeContext(body []byte) ([]byte, error) {
	if len(strings.TrimSpace(string(body))) == 0 {
		return []byte("{}"), nil
	}
	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	normalized, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

func RenderTemplate(input string, contextJSON string) (string, error) {
	if !templatePattern.MatchString(input) {
		return input, nil
	}
	var context map[string]any
	if err := json.Unmarshal([]byte(contextJSON), &context); err != nil {
		return "", err
	}
	var renderErr error
	rendered := templatePattern.ReplaceAllStringFunc(input, func(match string) string {
		groups := templatePattern.FindStringSubmatch(match)
		if len(groups) != 2 {
			return match
		}
		value, ok := lookup(context, strings.Split(groups[1], "."))
		if !ok {
			renderErr = fmt.Errorf("template value workflow.%s not found", groups[1])
			return ""
		}
		switch v := value.(type) {
		case string:
			return v
		default:
			return fmt.Sprint(v)
		}
	})
	if renderErr != nil {
		return "", renderErr
	}
	return rendered, nil
}

func RenderArgs(args []string, contextJSON string) ([]string, error) {
	rendered := make([]string, len(args))
	for i, arg := range args {
		value, err := RenderTemplate(arg, contextJSON)
		if err != nil {
			return nil, err
		}
		rendered[i] = value
	}
	return rendered, nil
}

func lookup(data map[string]any, path []string) (any, bool) {
	var current any = data
	for _, key := range path {
		obj, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = obj[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
