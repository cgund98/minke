package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCanContinue(t *testing.T) {
	cut := HistoryPage{Entries: []Entry{{ID: "a"}}, TurnUnfinished: true}
	ended := HistoryPage{Entries: []Entry{{ID: "a"}}}
	for name, test := range map[string]struct {
		observed ObservedState
		page     HistoryPage
		problem  *Problem
		want     bool
	}{
		"the turn was cut":        {observed: ObservedState{HistoryRead: true}, page: cut, want: true},
		"the turn ended":          {observed: ObservedState{HistoryRead: true}, page: ended},
		"not read to the end yet": {page: cut},
		"the agent still runs":    {observed: ObservedState{HistoryRead: true, AgentRunning: true}, page: cut},
		"the turn failed":         {observed: ObservedState{AgentRunning: true}, page: ended, problem: &Problem{Kind: ProblemBusy}, want: true},
		"the setup failed":        {page: ended, problem: &Problem{Kind: ProblemSetup}},
		"nothing to go on with":   {problem: &Problem{Kind: ProblemBusy}},
		"a turn runs":             {observed: ObservedState{TurnRunning: true}, page: ended, problem: &Problem{Kind: ProblemBusy}},
		"a message is on its way": {observed: ObservedState{Sent: "m"}, page: ended, problem: &Problem{Kind: ProblemBusy}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.want, canContinue(test.observed, test.page, test.problem))
		})
	}
}
