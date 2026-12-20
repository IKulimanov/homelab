package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeDialogs - звуки навыка: список, загрузка, готовность после двух опросов.
type fakeDialogs struct {
	t       *testing.T
	list    string // ответ на GET .../sounds
	status  string // ответ на GET .../sounds/{id} после двух опросов
	uploads int
	polls   int
}

func (f *fakeDialogs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if got := r.Header.Get("Authorization"); got != "OAuth test-token" {
		f.t.Errorf("Authorization = %q", got)
	}
	const sounds = "/api/v1/skills/skill1/sounds"
	switch {
	case r.Method == http.MethodGet && r.URL.Path == sounds:
		_, _ = io.WriteString(w, f.list)
	case r.Method == http.MethodPost && r.URL.Path == sounds:
		f.uploads++
		file, header, err := r.FormFile("file")
		if err != nil {
			f.t.Error(err)
			return
		}
		data, _ := io.ReadAll(file)
		if header.Filename != "hash1.mp3" || string(data) != "mp3" {
			f.t.Errorf("загружен %q: %q", header.Filename, data)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"sound":{"id":"new1","isProcessed":false,"error":null}}`)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, sounds+"/"):
		f.polls++
		if f.polls < 2 {
			_, _ = io.WriteString(w, `{"sound":{"id":"new1","isProcessed":false,"error":null}}`)
			return
		}
		_, _ = io.WriteString(w, f.status)
	default:
		f.t.Errorf("лишний запрос %s %s", r.Method, r.URL)
	}
}

func startDialogs(t *testing.T, f *fakeDialogs) (d *dialogs, mp3 string) {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	mp3 = filepath.Join(t.TempDir(), "hash1.mp3")
	if err := os.WriteFile(mp3, []byte("mp3"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &dialogs{baseURL: srv.URL, token: "test-token", skillID: "skill1", client: srv.Client(), pause: time.Millisecond}, mp3
}

func TestUploadReusesSound(t *testing.T) {
	f := &fakeDialogs{list: `{"sounds":[
		{"id":"bad","originalName":"hash1.mp3","isProcessed":true,"error":"не тот формат"},
		{"id":"other","originalName":"hash2.mp3","isProcessed":true,"error":null},
		{"id":"old1","originalName":"hash1.mp3","isProcessed":true,"error":null}],"total":3}`}
	d, mp3 := startDialogs(t, f)
	id, err := d.upload(context.Background(), mp3)
	if err != nil || id != "old1" {
		t.Errorf("звук %q, %v, нужен old1", id, err)
	}
	if f.uploads != 0 {
		t.Errorf("загрузок %d, звук уже был", f.uploads)
	}
}

func TestUploadFailures(t *testing.T) {
	for name, tc := range map[string]struct{ status, want string }{
		"Диалоги не приняли файл": {`{"sound":{"id":"new1","isProcessed":true,"error":"битый файл"}}`, "битый файл"},
		"обработка не кончается":  {`{"sound":{"id":"new1","isProcessed":false,"error":null}}`, "не обработали"},
	} {
		t.Run(name, func(t *testing.T) {
			d, mp3 := startDialogs(t, &fakeDialogs{list: `{"sounds":[],"total":0}`, status: tc.status})
			a := app{
				open: func(context.Context) (*docStore, error) {
					t.Error("дошло до базы")
					return nil, nil
				},
				speak:  func(context.Context, string, string) (string, error) { return mp3, nil },
				upload: uploadWith(d),
				now:    time.Now,
				out:    io.Discard,
			}
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			err := a.run(ctx, []string{"--voice", "eleven", "привет"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ошибка %v, нужно упоминание %q", err, tc.want)
			}
		})
	}
}

func TestRunWritesElevenPhrase(t *testing.T) {
	f := &fakeDialogs{list: `{"sounds":[],"total":0}`, status: `{"sound":{"id":"new1","isProcessed":true,"error":null}}`}
	d, mp3 := startDialogs(t, f)
	var body struct {
		Item map[string]map[string]string
	}
	db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer db.Close()
	a := app{
		open:   func(context.Context) (*docStore, error) { return &docStore{endpoint: db.URL, client: db.Client()}, nil },
		speak:  func(context.Context, string, string) (string, error) { return mp3, nil },
		upload: uploadWith(d),
		now:    time.Now,
		out:    io.Discard,
	}
	if err := a.run(context.Background(), []string{"--voice", "eleven", "[sighs] привет"}); err != nil {
		t.Fatal(err)
	}
	if f.uploads != 1 {
		t.Errorf("загрузок %d", f.uploads)
	}
	for key, want := range map[string]string{
		"text": "привет", "voice": "eleven", "sound_id": "new1",
		"tts": `<speaker audio="dialogs-upload/skill1/new1.opus">`,
	} {
		if got := body.Item[key]["S"]; got != want {
			t.Errorf("%s = %q, нужно %q", key, got, want)
		}
	}
}

func uploadWith(d *dialogs) func(context.Context, string) (sound, error) {
	return func(ctx context.Context, path string) (sound, error) { return d.sound(ctx, path) }
}
