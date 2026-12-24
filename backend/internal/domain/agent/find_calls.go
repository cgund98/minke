package agent

import (
	"encoding/json"
	"slices"
	"strings"
)

// CallsContaining returns the IDs of the calls that have a text in what was sent or
// came back. The entries have to be full.
func CallsContaining(entries []Entry, text string) []string {
	text = strings.ToLower(text)
	var ids []string
	add := func(id string) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, entry := range entries {
		switch {
		case entry.Tool != nil && (inputContains(entry.Tool.Input, text) || strings.Contains(strings.ToLower(entry.Tool.Name), text)):
			add(entry.Tool.ID)
		case entry.Result != nil && strings.Contains(strings.ToLower(entry.Result.Output), text):
			add(entry.Result.CallID)
		}
	}
	return ids
}

// inputContains looks at the values, in which nothing is escaped as it is in JSON.
func inputContains(input, text string) bool {
	var value any
	if json.Unmarshal([]byte(input), &value) != nil {
		return false
	}
	return valueContains(value, text)
}

func valueContains(value any, text string) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(strings.ToLower(value), text)
	case []any:
		return slices.ContainsFunc(value, func(each any) bool { return valueContains(each, text) })
	case map[string]any:
		for _, each := range value {
			if valueContains(each, text) {
				return true
			}
		}
	}
	return false
}
