package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// testStore поднимает сервер метаданных с токеном и базу с заданным поведением.
func testStore(t *testing.T, db http.HandlerFunc) *docStore {
	t.Helper()
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			t.Error("нет заголовка Metadata-Flavor")
		}
		_, _ = w.Write([]byte(`{"access_token":"test-token","expires_in":43200,"token_type":"Bearer"}`))
	}))
	t.Cleanup(meta.Close)
	srv := httptest.NewServer(db)
	t.Cleanup(srv.Close)
	return &docStore{endpoint: srv.URL, tokenURL: meta.URL, client: srv.Client()}
}

func TestLastReadsNewestPhrase(t *testing.T) {
	store := testStore(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("X-Amz-Target"); got != "DynamoDB_20120810.Query" {
			t.Errorf("X-Amz-Target = %q", got)
		}
		var q struct {
			TableName        string
			ScanIndexForward *bool
			Limit            int
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		if q.TableName != "phrases" || q.ScanIndexForward == nil || *q.ScanIndexForward || q.Limit != 1 {
			t.Errorf("запрос читает не последнюю фразу: %+v", q)
		}
		_, _ = w.Write([]byte(`{"Count":1,"Items":[{"feed":{"S":"station"},"text":{"S":"Привет"},"tts":{"S":"Прив+ет"}}]}`))
	})
	p, err := store.Last(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p == nil || *p != (Phrase{Text: "Привет", TTS: "Прив+ет"}) {
		t.Errorf("фраза %+v", p)
	}
}

func TestLastEmptyTable(t *testing.T) {
	store := testStore(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Count":0,"Items":[],"ScannedCount":0}`))
	})
	p, err := store.Last(context.Background())
	if err != nil || p != nil {
		t.Errorf("фраза %+v, ошибка %v", p, err)
	}
}

func TestLastFails(t *testing.T) {
	for name, db := range map[string]http.HandlerFunc{
		"база отвечает 500": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "сломалось", http.StatusInternalServerError)
		},
		"база молчит дольше таймаута": func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if p, err := testStore(t, db).Last(ctx); err == nil {
				t.Errorf("ошибки нет, фраза %+v", p)
			}
		})
	}
}
