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
	err := app{open: openStore, speak: speak, upload: upload, play: play, now: time.Now, out: os.Stdout}.run(ctx, os.Args[1:])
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
	speak  func(ctx context.Context, persona, text string) (path string, err error)
	upload func(ctx context.Context, path string) (sound, error)
	play   func(path string) error
	now    func() time.Time
	out    io.Writer
}

// run открывает хранилище только после проверки текста: на неверный ввод не нужны ни сеть, ни yc.
func (a app) run(ctx context.Context, args []string) error {
	req, err := parsePhrase(args)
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
	home, err := aliceDir()
	if err != nil {
		return sound{}, err
	}
	token, err := setting(home, "DIALOGS_OAUTH_TOKEN")
	if err != nil {
		return sound{}, err
	}
	skillID, err := setting(home, "SKILL_ID")
	if err != nil {
		return sound{}, err
	}
	d := &dialogs{baseURL: dialogsURL, token: token, skillID: skillID, client: http.DefaultClient, pause: time.Second}
	return d.sound(ctx, path)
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
