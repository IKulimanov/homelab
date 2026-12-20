package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	elevenURL = "https://api.elevenlabs.io"

	// Постоянный битрейт 128 кбит/с, то есть 16 000 байт в секунду: длина видна по размеру файла.
	audioFormat    = "mp3_44100_128"
	bytesPerSecond = 16_000
	// Диалоги обрезают звук на 120-й секунде.
	maxSeconds    = 120
	maxAudioBytes = maxSeconds * bytesPerSecond
)

// eleven озвучивает текст и хранит готовые mp3: повтор той же фразы не тратит кредиты.
type eleven struct {
	baseURL  string
	key      string
	cacheDir string
	client   *http.Client
}

// speech возвращает путь к mp3 из кэша или от ElevenLabs.
func (e *eleven) speech(ctx context.Context, p persona, text string) (string, error) {
	sum := sha256.Sum256([]byte(strings.Join([]string{p.VoiceID, p.Model, audioFormat, text}, "\x00")))
	path := filepath.Join(e.cacheDir, hex.EncodeToString(sum[:16])+".mp3")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("кэш звуков: %w", err)
	}

	audio, err := e.request(ctx, p, text)
	if err != nil {
		return "", fmt.Errorf("озвучка ElevenLabs: %w", err)
	}
	if err := saveAudio(path, audio); err != nil {
		return "", fmt.Errorf("кэш звуков: %w", err)
	}
	return path, nil
}

func (e *eleven) request(ctx context.Context, p persona, text string) ([]byte, error) {
	body, err := json.Marshal(map[string]string{"text": text, "model_id": p.Model, "language_code": "ru"})
	if err != nil {
		return nil, err
	}
	url := e.baseURL + "/v1/text-to-speech/" + p.VoiceID + "?output_format=" + audioFormat
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("xi-api-key", e.key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return nil, fmt.Errorf("код %d: %s", resp.StatusCode, msg)
	}
	audio, err := io.ReadAll(io.LimitReader(resp.Body, maxAudioBytes+1))
	if err != nil {
		return nil, err
	}
	if len(audio) == 0 {
		return nil, errors.New("пустой звук в ответе")
	}
	if len(audio) > maxAudioBytes {
		return nil, fmt.Errorf("звук длиннее %d секунд, сократи текст", maxSeconds)
	}
	return audio, nil
}

// saveAudio пишет через временный файл: оборванная запись не должна остаться в кэше как готовый звук.
func saveAudio(path string, audio []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(audio); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
