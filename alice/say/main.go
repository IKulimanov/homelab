// Команда say кладёт фразу в YDB. Станция произнесёт её после «Алиса, запусти навык Говорун Фёдор».
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"homelab/internal/envfile"
)

// Озвучка длинной фразы идёт десятки секунд.
const timeout = 2 * time.Minute

const settingsFile = ".env"

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := app{open: openStore, write: write, speak: speak, upload: upload, dialogs: openDialogs, play: play, now: time.Now, out: os.Stdout}.run(ctx, os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Println(usage)
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "say:", err)
		os.Exit(1)
	}
}

type app struct {
	open   func(context.Context) (*docStore, error)
	write  func(ctx context.Context, persona, voice, task string) (line string, err error)
	speak  func(ctx context.Context, persona, text string) (path string, err error)
	upload func(ctx context.Context, path string) (sound, error)
	// dialogs нужен только say gc.
	dialogs func() (*dialogs, error)
	play    func(path string) error
	now     func() time.Time
	out     io.Writer
}

// run открывает хранилище только после проверки текста: на неверный ввод не нужны ни сеть, ни yc.
func (a app) run(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "gc" {
		return a.gc(ctx)
	}
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	var req request
	if o.generate != "" {
		req, err = a.generated(ctx, o)
	} else {
		req, err = o.request(o.text)
	}
	if err != nil {
		return err
	}
	if req.Voice == voiceEleven {
		path, err := a.speak(ctx, req.Persona, req.Speech)
		if err != nil {
			return err
		}
		if req.Preview {
			_, _ = fmt.Fprintln(a.out, "Звук:", path)
			if o.generate != "" {
				_, _ = fmt.Fprintf(a.out, "Отправить эту реплику:\n%s\n", sendCommand(req))
			}
			return a.play(path)
		}
		s, err := a.upload(ctx, path)
		if err != nil {
			return err
		}
		req.SoundID, req.TTS = s.ID, s.TTS
	}
	store, err := a.open(ctx)
	if err != nil {
		return err
	}
	if err := store.put(ctx, req.phrase, a.now()); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(a.out, "Готово. Скажи: Алиса, запусти навык Говорун Фёдор")
	return nil
}

// gc удаляет старые звуки из Диалогов. Звук последней фразы остаётся: Станция может попросить её снова.
func (a app) gc(ctx context.Context) error {
	d, err := a.dialogs()
	if err != nil {
		return err
	}
	store, err := a.open(ctx)
	if err != nil {
		return err
	}
	inUse, err := store.lastSound(ctx)
	if err != nil {
		return err
	}
	own, deleted, err := d.clean(ctx, inUse)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "Звуков say в Диалогах: %d. Удалено звуков: %d\n", own, deleted)
	return nil
}

// generated просит реплику у Gemini. Нарушение правил - случайность, поэтому один повтор.
func (a app) generated(ctx context.Context, o options) (request, error) {
	o.raw = o.voice == voiceAlice
	var broken error
	for range 2 {
		line, err := a.write(ctx, o.persona, o.voice, o.generate)
		if err != nil {
			return request{}, err
		}
		line = spaces.ReplaceAllString(line, " ")
		req, err := o.request(line)
		if err == nil {
			err = errors.Join(checkGenerated(req), checkGeneratedSounds(line))
		}
		if err == nil {
			_, _ = fmt.Fprintln(a.out, "Реплика:", strings.TrimSpace(line))
			return req, nil
		}
		broken = err
	}
	return request{}, fmt.Errorf("Gemini дважды нарушил правила, повтори команду: %w", broken)
}

// sendCommand - команда PowerShell с той же репликой: звук возьмётся из кэша.
func sendCommand(req request) string {
	text := "'" + strings.ReplaceAll(req.Speech, "'", "''") + "'"
	if strings.HasPrefix(req.Speech, "-") {
		text = "-- " + text // иначе реплика с дефиса разберётся как флаг
	}
	return fmt.Sprintf("%s --voice eleven --persona %s %s", os.Args[0], req.Persona, text)
}

func write(ctx context.Context, name, voice, task string) (string, error) {
	home, err := aliceDir()
	if err != nil {
		return "", err
	}
	p, err := loadPersona(filepath.Join(home, "personas"), name)
	if err != nil {
		return "", err
	}
	if p.TextModel == "" || p.Character == "" {
		return "", fmt.Errorf("персонажу %s для --generate нужны text_model в шапке и характер под ней", name)
	}
	key, err := setting(home, "GEMINI_API_KEY")
	if err != nil {
		return "", err
	}
	g := &gemini{baseURL: geminiURL, key: key, client: http.DefaultClient}
	return g.line(ctx, p, voice, task)
}

func speak(ctx context.Context, name, text string) (string, error) {
	home, err := aliceDir()
	if err != nil {
		return "", err
	}
	p, err := loadPersona(filepath.Join(home, "personas"), name)
	if err != nil {
		return "", err
	}
	key, err := setting(home, "ELEVENLABS_API_KEY")
	if err != nil {
		return "", err
	}
	e := &eleven{baseURL: elevenURL, key: key, cacheDir: filepath.Join(home, "cache"), client: http.DefaultClient}
	return e.speech(ctx, p, text)
}

func upload(ctx context.Context, path string) (sound, error) {
	d, err := openDialogs()
	if err != nil {
		return sound{}, err
	}
	return d.sound(ctx, path)
}

func openDialogs() (*dialogs, error) {
	home, err := aliceDir()
	if err != nil {
		return nil, err
	}
	token, err := setting(home, "DIALOGS_OAUTH_TOKEN")
	if err != nil {
		return nil, err
	}
	skillID, err := setting(home, "SKILL_ID")
	if err != nil {
		return nil, err
	}
	return &dialogs{baseURL: dialogsURL, token: token, skillID: skillID, client: http.DefaultClient, pause: time.Second}, nil
}

// play открывает mp3 в проигрывателе, который выбран в Windows, и не ждёт его закрытия.
func play(path string) error {
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Start(); err != nil {
		return fmt.Errorf("проигрыватель: %w", err)
	}
	return nil
}

func openStore(ctx context.Context) (*docStore, error) {
	home, err := aliceDir()
	if err != nil {
		return nil, err
	}
	endpoint, err := setting(home, "DOCAPI_ENDPOINT")
	if err != nil {
		return nil, err
	}
	token, err := exec.CommandContext(ctx, "yc", "iam", "create-token").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("токен yc: %w: %s", err, exit.Stderr)
		}
		return nil, fmt.Errorf("токен yc: %w", err)
	}
	return &docStore{endpoint: endpoint, token: strings.TrimSpace(string(token)), client: http.DefaultClient}, nil
}

// aliceDir - каталог alice: say собирается в alice/bin.
func aliceDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("путь к say: %w", err)
	}
	return filepath.Dir(filepath.Dir(exe)), nil
}

// setting берёт значение из окружения или из alice/.env.
func setting(home, key string) (string, error) {
	if v := os.Getenv(key); v != "" {
		return v, nil
	}
	path := filepath.Join(home, settingsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("настройки say: %w", err)
	}
	// envfile рассчитан на файлы Linux, а Блокнот и PowerShell пишут \r\n.
	v, _ := envfile.Parse(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))).Get(key)
	if v == "" {
		return "", fmt.Errorf("в %s нет %s, откуда его взять - в alice/.env.example", path, key)
	}
	return v, nil
}
