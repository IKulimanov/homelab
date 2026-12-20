package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// soundList - n звуков say от нового к старому (id s0, s1, ...) и один, загруженный руками раньше всех.
func soundList(n int, date func(i int) string) string {
	items := []string{`{"id":"manual","originalName":"dog.mp3","createdAt":"2020-01-01T00:00:00Z","isProcessed":true,"error":null}`}
	for i := range n {
		items = append(items, fmt.Sprintf(
			`{"id":"s%d","originalName":"%032x.mp3","createdAt":%q,"isProcessed":true,"error":null}`, i, i, date(i)))
	}
	return `{"sounds":[` + strings.Join(items, ",") + `]}`
}

func runGC(t *testing.T, list, lastPhrase string) (deleted []string, out string, err error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, one := strings.CutPrefix(r.URL.Path, "/api/v1/skills/skill1/sounds/")
		switch {
		case r.Method == http.MethodGet && !one:
			_, _ = io.WriteString(w, list)
		case r.Method == http.MethodDelete && one:
			deleted = append(deleted, id)
			_, _ = io.WriteString(w, `{"result":"ok"}`)
		default:
			t.Errorf("лишний запрос %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Amz-Target"); got != "DynamoDB_20120810.Query" {
			t.Errorf("X-Amz-Target = %q", got)
		}
		var body struct {
			ScanIndexForward *bool
			Limit            int
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ScanIndexForward == nil || *body.ScanIndexForward || body.Limit != 1 {
			t.Errorf("запрос не за последней фразой: %+v, %v", body, err)
		}
		_, _ = io.WriteString(w, lastPhrase)
	}))
	defer db.Close()
	var buf bytes.Buffer
	a := app{
		open: func(context.Context) (*docStore, error) { return &docStore{endpoint: db.URL, client: db.Client()}, nil },
		dialogs: func() (*dialogs, error) {
			return &dialogs{baseURL: srv.URL, token: "t", skillID: "skill1", client: srv.Client()}, nil
		},
		out: &buf,
	}
	err = a.run(context.Background(), []string{"gc"})
	return deleted, buf.String(), err
}

func dayOld(i int) string {
	return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC).AddDate(0, 0, -i).Format("2006-01-02T15:04:05.000Z")
}

func TestGCDeletesOldSounds(t *testing.T) {
	// Последняя фраза использует старый звук: его удалять нельзя, иначе Станция замолчит.
	last := fmt.Sprintf(`{"Items":[{"sound_id":{"S":"s%d"}}]}`, keepSounds+1)
	deleted, out, err := runGC(t, soundList(keepSounds+3, dayOld), last)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{fmt.Sprintf("s%d", keepSounds), fmt.Sprintf("s%d", keepSounds+2)}
	if !slices.Equal(deleted, want) {
		t.Errorf("удалены %v, нужно %v", deleted, want)
	}
	if !strings.Contains(out, "Удалено звуков: 2") {
		t.Errorf("вывод %q", out)
	}
}

func TestGCKeepsFewSounds(t *testing.T) {
	deleted, _, err := runGC(t, soundList(keepSounds, dayOld), `{"Items":[]}`)
	if err != nil || len(deleted) != 0 {
		t.Errorf("удалены %v, %v", deleted, err)
	}
}

func TestGCStopsOnUnknownDate(t *testing.T) {
	deleted, _, err := runGC(t, soundList(keepSounds+3, func(int) string { return "yesterday" }), `{"Items":[]}`)
	if err == nil || !strings.Contains(err.Error(), "yesterday") || len(deleted) != 0 {
		t.Errorf("удалены %v, ошибка %v: без даты удалять нельзя", deleted, err)
	}
}
