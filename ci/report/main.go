// SPDX-License-Identifier: Apache-2.0

// Fail closed on missing fields or a change to the pinned AnTT trust model.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
)

type report struct {
	Verdict    string
	ExitStatus *int `json:"exit_status"`
	Caught     []json.RawMessage
	Declared   map[string][]string
	Sums       map[string]int
	Trust      map[string]json.RawMessage
}

func check(reader io.Reader) error {
	var r report
	d := json.NewDecoder(reader)
	if err := d.Decode(&r); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF || r.Verdict != "accepted" || r.ExitStatus == nil ||
		*r.ExitStatus != 0 || r.Caught == nil || len(r.Caught) != 0 {
		return fmt.Errorf("incomplete or rejected AnTT check")
	}
	if len(r.Sums) != 12 || r.Sums["admitted"] != 3618 || r.Sums["modules"] != 122 || r.Sums["libraries"] != 3 {
		return fmt.Errorf("unexpected declaration or module counts %v", r.Sums)
	}
	for key, count := range r.Sums {
		switch key {
		case "admitted", "modules", "libraries":
		default:
			if count != 0 {
				return fmt.Errorf("AnTT reports %d for %s", count, key)
			}
		}
	}
	for _, key := range []string{"assumed", "cached_with_natives", "native_warnings", "on_trust_by_module",
		"native_extensions", "native_extensions_by_the_project_file"} {
		var list []string
		want := []string{}
		if key == "native_extensions" || key == "native_extensions_by_the_project_file" {
			want = []string{"nat"}
		}
		if json.Unmarshal(r.Trust[key], &list) != nil || list == nil || !slices.Equal(list, want) {
			return fmt.Errorf("unexpected AnTT trust field %s", key)
		}
	}
	for _, name := range []string{"no-reflection", "isolation", "forwarding", "invalid-config", "stale", "progress", "trace-progress"} {
		if !slices.Contains(r.Declared["SwitchLaw"], name) {
			return fmt.Errorf("missing declaration SwitchLaw.%s", name)
		}
	}
	return nil
}

func main() {
	if err := check(os.Stdin); err != nil {
		log.Fatal(err)
	}
	fmt.Println("SwitchLaw checked with native naturals")
}
