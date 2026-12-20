package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	dialogsURL = "https://dialogs.yandex.net"

	// Столько новых звуков оставляет say gc.
	keepSounds = 20
)

// Имена, под которыми загружает say: хэш фразы. Звуки, загруженные руками, say gc не трогает.
var ownSound = regexp.MustCompile(`^[0-9a-f]{32}\.mp3$`)

// sound - звук, загруженный в Диалоги, и тег, которым навык его проигрывает.
type sound struct {
	ID  string
	TTS string
}

// dialogs загружает звуки в навык. Токен должен принадлежать автору навыка.
type dialogs struct {
	baseURL string
	token   string
	skillID string
	client  *http.Client
	pause   time.Duration // между проверками готовности
}

type soundInfo struct {
	ID           string  `json:"id"`
	OriginalName string  `json:"originalName"`
	CreatedAt    string  `json:"createdAt"`
	IsProcessed  bool    `json:"isProcessed"`
	Error        *string `json:"error"`
}

func (d *dialogs) sound(ctx context.Context, path string) (sound, error) {
	id, err := d.upload(ctx, path)
	if err != nil {
		return sound{}, fmt.Errorf("загрузка звука в Диалоги: %w", err)
	}
	return sound{ID: id, TTS: `<speaker audio="dialogs-upload/` + d.skillID + `/` + id + `.opus">`}, nil
}

// upload возвращает id готового звука. Имя файла - хэш фразы, поэтому загруженный раньше звук находится по имени.
func (d *dialogs) upload(ctx context.Context, path string) (string, error) {
	info, err := d.find(ctx, filepath.Base(path))
	if err != nil {
		return "", err
	}
	if info == nil {
		if info, err = d.send(ctx, path); err != nil {
			return "", err
		}
	}
	for !info.IsProcessed && info.Error == nil {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("звук %s не обработали вовремя, повтори команду: %w", info.ID, ctx.Err())
		case <-time.After(d.pause):
		}
		next, err := d.get(ctx, info.ID)
		if ctx.Err() != nil {
			continue
		}
		if err != nil {
			return "", err
		}
		info = next
	}
	if info.Error != nil {
		return "", fmt.Errorf("звук %s не принят: %s", info.ID, *info.Error)
	}
	return info.ID, nil
}

func (d *dialogs) list(ctx context.Context) ([]soundInfo, error) {
	var reply struct {
		Sounds []soundInfo `json:"sounds"`
	}
	err := d.call(ctx, http.MethodGet, "", nil, "", &reply)
	return reply.Sounds, err
}

func (d *dialogs) find(ctx context.Context, name string) (*soundInfo, error) {
	sounds, err := d.list(ctx)
	if err != nil {
		return nil, err
	}
	for i, s := range sounds {
		if s.OriginalName == name && s.Error == nil {
			return &sounds[i], nil
		}
	}
	return nil, nil
}

// clean удаляет звуки say, кроме keepSounds самых новых и звука inUse, который нужен последней фразе.
func (d *dialogs) clean(ctx context.Context, inUse string) (own, deleted int, err error) {
	sounds, err := d.list(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("список звуков: %w", err)
	}
	type dated struct {
		id string
		at time.Time
	}
	var mine []dated
	for _, s := range sounds {
		if !ownSound.MatchString(s.OriginalName) {
			continue
		}
		at, err := time.Parse(time.RFC3339, s.CreatedAt)
		if err != nil {
			return 0, 0, fmt.Errorf("дата звука %s, ничего не удалено: %w", s.ID, err)
		}
		mine = append(mine, dated{s.ID, at})
	}
	slices.SortFunc(mine, func(a, b dated) int { return b.at.Compare(a.at) })
	for _, s := range mine[min(keepSounds, len(mine)):] {
		if s.id == inUse {
			continue
		}
		var reply struct {
			Result string `json:"result"`
		}
		if err := d.call(ctx, http.MethodDelete, "/"+url.PathEscape(s.id), nil, "", &reply); err != nil {
			return len(mine), deleted, fmt.Errorf("удаление звука %s, до него удалено %d: %w", s.id, deleted, err)
		}
		if reply.Result != "ok" {
			return len(mine), deleted, fmt.Errorf("удаление звука %s: ответ %q", s.id, reply.Result)
		}
		deleted++
	}
	return len(mine), deleted, nil
}

func (d *dialogs) get(ctx context.Context, id string) (*soundInfo, error) {
	var reply struct {
		Sound soundInfo `json:"sound"`
	}
	err := d.call(ctx, http.MethodGet, "/"+url.PathEscape(id), nil, "", &reply)
	return &reply.Sound, err
}

func (d *dialogs) send(ctx context.Context, path string) (*soundInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := form.Close(); err != nil {
		return nil, err
	}
	var reply struct {
		Sound soundInfo `json:"sound"`
	}
	if err := d.call(ctx, http.MethodPost, "", &body, form.FormDataContentType(), &reply); err != nil {
		return nil, err
	}
	if reply.Sound.ID == "" {
		return nil, fmt.Errorf("в ответе на загрузку нет id")
	}
	return &reply.Sound, nil
}

func (d *dialogs) call(ctx context.Context, method, suffix string, body io.Reader, contentType string, reply any) error {
	address := d.baseURL + "/api/v1/skills/" + url.PathEscape(d.skillID) + "/sounds" + suffix
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "OAuth "+d.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return fmt.Errorf("код %d: %s", resp.StatusCode, msg)
	}
	if err := json.NewDecoder(resp.Body).Decode(reply); err != nil {
		return fmt.Errorf("ответ не разобран: %w", err)
	}
	return nil
}
