package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	var req Request
	if err := json.Unmarshal([]byte(`{"version":"1.0","session":{"new":true},"request":{"command":"","original_utterance":"запусти навык голос"}}`), &req); err != nil {
		t.Fatal(err)
	}
	resp, err := Handler(context.Background(), &req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(resp)
	s := string(b)
	for _, want := range []string{`"version":"1.0"`, `"end_session":true`, `"text":"Иван`, `alice-sounds-game-win-1.opus`, `sil \u003c[500]\u003e`} {
		if !strings.Contains(s, want) {
			t.Errorf("нет %q в %s", want, s)
		}
	}
	if strings.ContainsAny(resp.Response.Text, "+<>") {
		t.Errorf("в text есть разметка: %q", resp.Response.Text)
	}
}
