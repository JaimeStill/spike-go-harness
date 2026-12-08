//go:build integration

package integration_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

func TestSummary(t *testing.T) {
	records, err := requests.Records()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) == 0 {
		t.Skip("no live request is recorded yet: run a scenario first")
	}
	counts := map[string]int{}
	for _, r := range records {
		counts[fmt.Sprintf("%s %s %s", r.Alias, r.Scenario, r.Format)]++
	}
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		t.Logf("%s: %d requests", name, counts[name])
	}
	for _, s := range live.Summarize(records) {
		t.Log(s)
	}
	spent, err := requests.FrontierRequests()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("frontier has had %d of its %d requests", spent, live.MaxFrontierRequests)
}
