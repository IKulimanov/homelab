package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunWritesPhrase(t *testing.T) {
	var body struct {
		TableName string
		Item      map[string]map[string]string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("X-Amz-Target"); got != "DynamoDB_20120810.PutItem" {
			t.Errorf("X-Amz-Target = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	open := func(context.Context) (*docStore, error) {
		return &docStore{endpoint: srv.URL, token: "test-token", client: srv.Client()}, nil
	}
	// Местное время и ноль микросекунд: id всё равно в UTC и той же длины.
	now := func() time.Time {
		return time.Date(2026, 12, 20, 16, 5, 9, 0, time.FixedZone("Bishkek", 6*60*60))
	}

	if err := (app{open: open, now: now, out: io.Discard}).run(context.Background(), []string{"привет"}); err != nil {
		t.Fatal(err)
	}
	if body.TableName != "phrases" {
		t.Errorf("TableName = %q", body.TableName)
	}
	for key, want := range map[string]string{
		"feed": "station", "id": "2026-12-20T10:05:09.000000Z", "text": "привет", "tts": "привет", "voice": "alice",
	} {
		if got := body.Item[key]["S"]; got != want {
			t.Errorf("%s = %q, нужно %q", key, got, want)
		}
	}
}

func TestRunRejectsBadText(t *testing.T) {
	for name, args := range map[string][]string{
		"нет текста":        nil,
		"текст из пробелов": {"  "},
		"1025 символов":     {strings.Repeat("ё", maxRunes+1)},
		"текст без кавычек": {"плита", "скучает"},
	} {
		t.Run(name, func(t *testing.T) {
			open := func(context.Context) (*docStore, error) {
				t.Error("дошло до базы")
				return nil, nil
			}
			if err := (app{open: open, now: time.Now, out: io.Discard}).run(context.Background(), args); err == nil {
				t.Error("ошибки нет")
			}
		})
	}
}

func TestRunReportsStoreError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "нет прав", http.StatusForbidden)
	}))
	defer srv.Close()
	open := func(context.Context) (*docStore, error) {
		return &docStore{endpoint: srv.URL, client: srv.Client()}, nil
	}
	err := app{open: open, now: time.Now, out: io.Discard}.run(context.Background(), []string{"привет"})
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("ошибка %v, нужен код 403", err)
	}
}

// Блокнот и PowerShell сохраняют файл с \r\n: лишний \r ломал заголовок с ключом.
func TestSettingReadsWindowsFile(t *testing.T) {
	home := t.TempDir()
	data := "# настройки\r\nSAY_TEST_A=first\r\nSAY_TEST_B=\"second\"\r\n"
	if err := os.WriteFile(filepath.Join(home, settingsFile), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"SAY_TEST_A": "first", "SAY_TEST_B": "second"} {
		if got, err := setting(home, key); err != nil || got != want {
			t.Errorf("%s = %q, %v, нужно %q", key, got, err, want)
		}
	}
}
