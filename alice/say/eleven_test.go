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

func TestParsePhraseEleven(t *testing.T) {
	p, err := parsePhrase([]string{"--voice", "eleven", "--preview", "[sighs] Опять все опоздали [sarcastic] к ужину [laughs]."})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Опять все опоздали к ужину."; p.Text != want {
		t.Errorf("text = %q, нужно %q", p.Text, want)
	}
	if want := "[sighs] Опять все опоздали [sarcastic] к ужину [laughs]."; p.Speech != want {
		t.Errorf("для озвучки %q, нужно %q", p.Speech, want)
	}
	if p.Voice != "eleven" || p.Persona != "chef" || !p.Preview {
		t.Errorf("voice %q, persona %q, preview %v", p.Voice, p.Persona, p.Preview)
	}
}

func TestParsePhraseElevenRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"эффект Алисы":          {[]string{"--voice", "eleven", "--effect", "hamster", "привет"}, "--effect"},
		"звук Алисы":            {[]string{"--voice", "eleven", "--sound", "game-win-1", "привет"}, "--sound"},
		"разметка Алисы":        {[]string{"--voice", "eleven", "--raw", "привет"}, "--raw"},
		"preview с Алисой":      {[]string{"--preview", "привет"}, "--preview"},
		"неизвестный голос":     {[]string{"--voice", "elven", "привет"}, "elven"},
		"только пометки голоса": {[]string{"--voice", "eleven", "[sighs]"}, "пустой"},
		"ударение Алисы":        {[]string{"--voice", "eleven", "прив+ет"}, "ElevenLabs"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parsePhrase(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ошибка %v, нужно упоминание %q", err, tc.want)
			}
		})
	}
}

func TestSpeechIsCached(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if got := r.URL.String(); got != "/v1/text-to-speech/voice1?output_format=mp3_44100_128" {
			t.Errorf("адрес %q", got)
		}
		if got := r.Header.Get("xi-api-key"); got != "test-key" {
			t.Errorf("xi-api-key = %q", got)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["text"] != "[sighs] привет" || body["language_code"] != "ru" {
			t.Errorf("тело %v", body)
		}
		_, _ = w.Write([]byte("mp3 " + body["model_id"]))
	}))
	defer srv.Close()
	e := &eleven{baseURL: srv.URL, key: "test-key", cacheDir: filepath.Join(t.TempDir(), "cache"), client: srv.Client()}

	say := func(model string) string {
		t.Helper()
		path, err := e.speech(context.Background(), persona{VoiceID: "voice1", Model: model}, "[sighs] привет")
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	first, second := say("m1"), say("m1")
	if calls != 1 || first != second {
		t.Errorf("запросов %d, пути %q и %q: повтор должен браться из кэша", calls, first, second)
	}
	if data, err := os.ReadFile(first); err != nil || string(data) != "mp3 m1" {
		t.Errorf("в кэше %q, %v", data, err)
	}
	if other := say("m2"); calls != 2 || other == first {
		t.Errorf("запросов %d: другая модель - другой звук", calls)
	}
}

func TestSpeechErrorsLeaveNoCache(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"ключ не принят":       {http.StatusUnauthorized, `{"detail":"invalid"}`, "401"},
		"звук длиннее 120 с":   {http.StatusOK, strings.Repeat("a", maxAudioBytes+1), "120"},
		"пустой звук в ответе": {http.StatusOK, "", "пустой"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			dir := t.TempDir()
			e := &eleven{baseURL: srv.URL, key: "test-key", cacheDir: dir, client: srv.Client()}
			_, err := e.speech(context.Background(), persona{VoiceID: "v", Model: "m"}, "привет")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ошибка %v, нужно упоминание %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "test-key") {
				t.Errorf("ключ попал в ошибку: %v", err)
			}
			if files, _ := os.ReadDir(dir); len(files) != 0 {
				t.Errorf("в кэше осталось %d файлов", len(files))
			}
		})
	}
}

func TestLoadPersona(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"chef":  "---\r\nvoice_id: abc123\r\nmodel: eleven_v4\r\ntext_model: gemini-3.5-flash-lite\r\n---\r\nВорчливый: но добрый.\r\n",
		"empty": "---\nvoice_id:\nmodel: eleven_v4\n---\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := loadPersona(dir, "chef")
	if err != nil || p != (persona{
		VoiceID: "abc123", Model: "eleven_v4", TextModel: "gemini-3.5-flash-lite", Character: "Ворчливый: но добрый.",
	}) {
		t.Errorf("персонаж %+v, %v", p, err)
	}
	for name, want := range map[string]string{"empty": "voice_id", "nobody": "nobody", "../chef": "имя персонажа"} {
		if _, err := loadPersona(dir, name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: ошибка %v, нужно упоминание %q", name, err, want)
		}
	}
}

func TestPreviewSendsNothing(t *testing.T) {
	var played string
	a := app{
		open: func(context.Context) (*docStore, error) {
			t.Error("дошло до базы")
			return nil, nil
		},
		speak: func(_ context.Context, persona, text string) (string, error) {
			return persona + "/" + text + ".mp3", nil
		},
		play: func(path string) error { played = path; return nil },
		now:  time.Now,
		out:  io.Discard,
	}
	if err := a.run(context.Background(), []string{"--voice", "eleven", "--preview", "привет"}); err != nil {
		t.Fatal(err)
	}
	if played != "chef/привет.mp3" {
		t.Errorf("проигран %q", played)
	}
}
