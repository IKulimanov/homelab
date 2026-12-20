package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGenerateRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"вместе с текстом": {[]string{"--generate", "позови ужинать", "привет"}, "текст не нужен"},
		"вместе с --raw":   {[]string{"--generate", "позови ужинать", "--raw"}, "--raw"},
		"пустое задание":   {[]string{"--generate", " "}, "текст в кавычках"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseOptions(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ошибка %v, нужно упоминание %q", err, tc.want)
			}
		})
	}
}

// writeLines отдаёт заготовленные ответы Gemini по одному.
func writeLines(t *testing.T, lines ...string) func(context.Context, string, string, string) (string, error) {
	return func(_ context.Context, persona, _, task string) (string, error) {
		if persona != "chef" || task != "позови ужинать" {
			t.Errorf("персонаж %q, задание %q", persona, task)
		}
		if len(lines) == 0 {
			return "", errors.New("лишний запрос")
		}
		line := lines[0]
		lines = lines[1:]
		return line, nil
	}
}

func TestGenerateEleven(t *testing.T) {
	var spoken string
	var out bytes.Buffer
	a := app{
		write: writeLines(t, "[sighs] Суп 'дня' готов,\nидите."),
		speak: func(_ context.Context, _, text string) (string, error) { spoken = text; return "a.mp3", nil },
		play:  func(string) error { return nil },
		out:   &out,
	}
	if err := a.run(context.Background(), []string{"--voice", "eleven", "--preview", "--generate", "позови ужинать"}); err != nil {
		t.Fatal(err)
	}
	if want := "[sighs] Суп 'дня' готов, идите."; spoken != want {
		t.Errorf("озвучено %q, нужно %q", spoken, want)
	}
	// Команда для отправки именно этой реплики: апостроф в PowerShell удваивается.
	if want := `--voice eleven --persona chef '[sighs] Суп ''дня'' готов, идите.'`; !strings.Contains(out.String(), want) {
		t.Errorf("в выводе нет %q:\n%s", want, out.String())
	}
}

func TestGenerateRetriesOnce(t *testing.T) {
	good := `<speaker audio="alice-sounds-game-win-1.opus"> Уж+ин готов, sil <[400]> идите`
	for name, tc := range map[string]struct {
		lines []string
		want  string // пусто - фраза должна записаться
	}{
		"первый ответ длинный":     {[]string{strings.Repeat("ё", maxGenerated+1), good}, ""},
		"первый с чужим звуком":    {[]string{`<speaker audio="alice-sounds-pan-9.opus"> Ужин`, good}, ""},
		"первый с эмодзи":          {[]string{"Ужин \U0001F372", good}, ""},
		"оба с битой разметкой":    {[]string{"Ужин <готов", "Ужин <готов"}, "Gemini"},
		"второй тоже слишком длин": {[]string{"", strings.Repeat("ё", maxGenerated+1)}, "300"},
	} {
		t.Run(name, func(t *testing.T) {
			var body struct {
				Item map[string]map[string]string
			}
			db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(w, `{}`)
			}))
			defer db.Close()
			a := app{
				open:  func(context.Context) (*docStore, error) { return &docStore{endpoint: db.URL, client: db.Client()}, nil },
				write: writeLines(t, tc.lines...),
				now:   time.Now,
				out:   io.Discard,
			}
			err := a.run(context.Background(), []string{"--generate", "позови ужинать"})
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("ошибка %v, нужно упоминание %q", err, tc.want)
				}
				if body.Item != nil {
					t.Errorf("в базу записано %v", body.Item)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := body.Item["tts"]["S"]; got != good {
				t.Errorf("tts = %q", got)
			}
			if got := body.Item["text"]["S"]; got != "Ужин готов, идите" {
				t.Errorf("text = %q", got)
			}
		})
	}
}

func TestGeminiLine(t *testing.T) {
	ok := func(text string) string {
		data, _ := json.Marshal(text)
		return `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"мысли","thought":true},{"text":` + string(data) + `}]}}]}`
	}
	for name, tc := range map[string]struct {
		status      int
		reply, want string
		fail        string
	}{
		"реплика":           {http.StatusOK, ok(`{"line":"Ужин готов"}`), "Ужин готов", ""},
		"лимит запросов":    {http.StatusTooManyRequests, `{"error":{"message":"quota"}}`, "", "429"},
		"запрос отклонён":   {http.StatusOK, `{"promptFeedback":{"blockReason":"SAFETY"}}`, "", "SAFETY"},
		"ответ оборван":     {http.StatusOK, `{"candidates":[{"finishReason":"MAX_TOKENS"}]}`, "", "MAX_TOKENS"},
		"ответ не по схеме": {http.StatusOK, ok("Ужин готов"), "", "не разобран"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.String(); got != "/v1beta/models/gemini-test:generateContent" {
					t.Errorf("адрес %q", got)
				}
				if got := r.Header.Get("x-goog-api-key"); got != "test-key" {
					t.Errorf("x-goog-api-key = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				for _, want := range []string{"Ворчливый шеф", "позови ужинать", "[sighs]"} {
					if !bytes.Contains(body, []byte(want)) {
						t.Errorf("в запросе нет %q", want)
					}
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.reply)
			}))
			defer srv.Close()
			g := &gemini{baseURL: srv.URL, key: "test-key", client: srv.Client()}
			p := persona{TextModel: "gemini-test", Character: "Ворчливый шеф"}
			line, err := g.line(context.Background(), p, voiceEleven, "позови ужинать")
			if tc.fail == "" {
				if err != nil || line != tc.want {
					t.Errorf("реплика %q, %v", line, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.fail) || strings.Contains(err.Error(), "test-key") {
				t.Errorf("ошибка %v, нужно упоминание %q без ключа", err, tc.fail)
			}
		})
	}
}
