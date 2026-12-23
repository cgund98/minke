package agent

import (
	"maps"
	"slices"
)

// The rules of open requests. No function changes its arguments.

// checkAnswerable returns nil when a request is open and nobody has answered it.
func checkAnswerable(open []Request, answers map[string]Answer, requestID string) error {
	if earlier, answered := answers[requestID]; answered {
		return &AlreadyAnsweredError{Answer: earlier}
	}
	if !slices.ContainsFunc(open, func(r Request) bool { return r.ID == requestID }) {
		return ErrRequestGone
	}
	return nil
}

func unansweredRequests(open []Request, answers map[string]Answer) (unanswered []Request) {
	for _, request := range open {
		if _, answered := answers[request.ID]; !answered {
			unanswered = append(unanswered, request)
		}
	}
	return unanswered
}

func withoutRequest(open []Request, id string) []Request {
	return slices.DeleteFunc(slices.Clone(open), func(r Request) bool { return r.ID == id })
}

func withDecision(decisions map[string]Decision, callID string, decision Decision) map[string]Decision {
	changed := maps.Clone(decisions)
	if changed == nil {
		changed = map[string]Decision{}
	}
	changed[callID] = decision
	return changed
}
