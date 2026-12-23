package main

import (
	rsubscription "github.com/AceAsket/RuOpenRay/internal/subscription"
	"testing"
)

func TestPreserveSubscriptionActiveSharedIngress(t *testing.T) {
	node := func(tag string) map[string]any {
		return subscriptionTestOutbound(tag, "shared.example", 443)
	}
	nodes := []map[string]any{node("entry"), node("north"), node("west")}
	old := rsubscription.Pool{Candidates: nodes, Active: 2}
	for _, tc := range []struct {
		name   string
		before rsubscription.Pool
		next   []map[string]any
		want   int
	}{
		{"same feed", old, nodes, 2},
		{"reordered", old, []map[string]any{node("north"), node("west"), node("entry")}, 1},
		{"moved", old, []map[string]any{node("entry"), subscriptionTestOutbound("west", "new.example", 443)}, 1},
		{"removed from shared endpoint", old, []map[string]any{node("north")}, -1},
		{"duplicate tags", old, []map[string]any{node("west"), node("west")}, -1},
		{"unique rename", rsubscription.Pool{Candidates: []map[string]any{node("a")}}, []map[string]any{node("b")}, 0},
		{"ambiguous rename", rsubscription.Pool{Candidates: []map[string]any{node("a")}}, nodes, -1},
		{"still missing", rsubscription.Pool{Active: -1, ActiveMissing: true, MissingCandidate: node("west")}, []map[string]any{node("north")}, -1},
		{"returned", rsubscription.Pool{Active: -1, ActiveMissing: true, MissingCandidate: node("west")}, nodes, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := preserveSubscriptionActive(tc.before, tc.next)
			if got.active != tc.want || got.preserved != (tc.want >= 0) || (got.missingCandidate != nil) != (tc.want < 0) {
				t.Fatalf("got index %d, preserved %v, want %d", got.active, got.preserved, tc.want)
			}
		})
	}
}
