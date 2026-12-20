// Команда say кладёт фразу в YDB. Станция произнесёт её после «Алиса, запусти навык Говорун Фёдор».
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"homelab/internal/envfile"
)

const endpointKey = "DOCAPI_ENDPOINT"

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := run(ctx, os.Args[1:], openStore, time.Now)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Println(usage)
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "say:", err)
		os.Exit(1)
	}
	fmt.Println("Готово. Скажи: Алиса, запусти навык Говорун Фёдор")
}

// run открывает хранилище только после проверки текста: на неверный ввод не нужны ни сеть, ни yc.
func run(ctx context.Context, args []string, open func(context.Context) (*docStore, error), now func() time.Time) error {
	p, err := parsePhrase(args)
	if err != nil {
		return err
	}
	store, err := open(ctx)
	if err != nil {
		return err
	}
	return store.put(ctx, p, now())
}

func openStore(ctx context.Context) (*docStore, error) {
	endpoint, err := loadEndpoint()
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

// loadEndpoint берёт адрес базы из окружения или из alice/.env: say собирается в alice/bin.
func loadEndpoint() (string, error) {
	if v := os.Getenv(endpointKey); v != "" {
		return v, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("путь к say: %w", err)
	}
	path := filepath.Join(filepath.Dir(exe), "..", ".env")
	f, err := envfile.Read(path)
	if err != nil {
		return "", fmt.Errorf("настройки say: %w", err)
	}
	v, _ := f.Get(endpointKey)
	if v == "" {
		return "", fmt.Errorf("в %s нет %s: его печатает alice/setup-ydb.sh", path, endpointKey)
	}
	return v, nil
}
