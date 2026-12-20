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
	"time"
)

const dialogsURL = "https://dialogs.yandex.net"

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

func (d *dialogs) find(ctx context.Context, name string) (*soundInfo, error) {
	var list struct {
		Sounds []soundInfo `json:"sounds"`
	}
	if err := d.call(ctx, http.MethodGet, "", nil, "", &list); err != nil {
		return nil, err
	}
	for i, s := range list.Sounds {
		if s.OriginalName == name && s.Error == nil {
			return &list.Sounds[i], nil
		}
	}
	return nil, nil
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
