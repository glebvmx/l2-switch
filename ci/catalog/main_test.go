// SPDX-License-Identifier: Apache-2.0

package main

import (
	"slices"
	"testing"
)

func TestIndex(t *testing.T) {
	docs := []document{{ID: "rfc1"}, {ID: "rfc2"}, {ID: "rfc3"}, {ID: "rfc4", Title: "UDP"}, {ID: "rfc5"}}
	edges := []edge{
		{"rfc2", "updates", "rfc1"}, {"rfc2", "obsoletes", "rfc3"},
		{"rfc3", "updates", "rfc2"}, {"rfc4", "updates", "rfc5"},
	}
	errata := []correction{{1, "rfc1", "Verified", "Technical"}, {2, "rfc1", "Reported", "Editorial"}}
	rows := index(docs, edges, errata, []topic{{"transport", "1", "udp"}})
	for id, reason := range map[string]string{
		"rfc1": "focus", "rfc2": "adjacent", "rfc3": "linked", "rfc4": "title", "rfc5": "P7-unmapped",
	} {
		if got := rows[id].reason(); got != reason {
			t.Errorf("%s got %s, want %s", id, got, reason)
		}
	}
	if !slices.Equal(rows["rfc3"].related, []string{"transport"}) ||
		!slices.Equal(rows["rfc2"].links, []string{"updates=rfc1", "obsoletes=rfc3"}) ||
		!slices.Equal(rows["rfc1"].incoming, []string{"updates=rfc2"}) ||
		!slices.Equal(rows["rfc1"].verified, []string{"1=Technical"}) ||
		!slices.Equal(rows["rfc1"].other, []string{"2=Editorial=Reported"}) {
		t.Fatal("lost link direction, repeated a topic or mixed errata statuses")
	}
}
