package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeStore struct {
	phrase *Phrase
	err    error
	calls  int
}

func (s *fakeStore) Last(context.Context) (*Phrase, error) {
	s.calls++
	return s.phrase, s.err
}

func request(t *testing.T, utterance string) *Request {
	t.Helper()
	var req Request
	body := `{"version":"1.0","session":{"new":true},"request":{"command":"","original_utterance":"` + utterance + `"}}`
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	return &req
}

func TestHandlerReturnsPhrase(t *testing.T) {
	store := &fakeStore{phrase: &Phrase{
		Text: "Иван, плита скучает",
		TTS:  `<speaker audio="alice-sounds-game-win-1.opus"> Ив+ан, sil <[500]> плит+а скуч+ает`,
	}}
	resp := handle(context.Background(), request(t, "запусти навык говорун фёдор"), store)
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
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

func TestHandlerWithoutPhrase(t *testing.T) {
	for name, tc := range map[string]struct {
		store *fakeStore
		want  string
	}{
		"фраз ещё нет":        {&fakeStore{}, emptyText},
		"база вернула ошибку": {&fakeStore{err: errors.New("код 500")}, errorText},
	} {
		t.Run(name, func(t *testing.T) {
			got := handle(context.Background(), request(t, "привет"), tc.store).Response
			want := Reply{Text: tc.want, TTS: tc.want, EndSession: true}
			if got != want {
				t.Errorf("ответ %+v, нужен %+v", got, want)
			}
		})
	}
}

func TestHandlerPingSkipsStore(t *testing.T) {
	store := &fakeStore{err: errors.New("к базе обращаться нельзя")}
	resp := handle(context.Background(), request(t, "ping"), store)
	if store.calls != 0 {
		t.Errorf("обращений к базе: %d", store.calls)
	}
	if resp.Response.Text == "" || resp.Response.Text == errorText {
		t.Errorf("text = %q", resp.Response.Text)
	}
}
