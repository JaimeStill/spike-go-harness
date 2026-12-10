package storetest_test

import (
	"slices"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

func TestSessionAppendsIsAHeaderThenSixAppendsATurn(t *testing.T) {
	turn := []string{
		"session/item",
		"session/item session/item session/response",
		"session/tool_start",
		"session/item",
		"session/tool_start",
		"session/item",
	}
	want := []string{"session/header"}
	for range 3 {
		want = append(want, turn...)
	}
	var got []string
	payload := 0
	for _, records := range storetest.SessionAppends(3) {
		kinds := ""
		for i, r := range records {
			if err := r.Validate(); err != nil {
				t.Error(err)
			}
			if i > 0 {
				kinds += " "
			}
			kinds += r.Kind
			payload += len(r.Payload)
		}
		got = append(got, kinds)
	}
	if !slices.Equal(got, want) {
		t.Errorf("SessionAppends(3) has kinds\n%q\nwant\n%q", got, want)
	}
	if want := 2 + 3*2151; payload != want {
		t.Errorf("SessionAppends(3) has %d bytes of payload, want %d", payload, want)
	}
}

func TestSessionAppendsOwnsNoCallersBytes(t *testing.T) {
	first := storetest.SessionAppends(1)
	first[1][0] = store.Record{Kind: "changed", Version: 1, Payload: []byte("1")}
	first[2][0].Payload[0] = '['
	first[0] = nil
	again := storetest.SessionAppends(1)
	if len(again[0]) != 1 || again[1][0].Kind != "session/item" || again[2][0].Payload[0] != '{' {
		t.Errorf("SessionAppends(1) after changing an earlier result = %v", again)
	}
}
