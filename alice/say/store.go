package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// idLayout — время постоянной длины: строки сортируются в порядке записи, и функция навыка
// (alice/skill/store.go) находит последнюю фразу по наибольшему id.
const idLayout = "2006-01-02T15:04:05.000000Z"

type phrase struct {
	Text    string
	TTS     string
	Voice   string
	SoundID string // только у фраз eleven: по нему можно найти и удалить звук в Диалогах
}

// docStore пишет фразы в таблицу phrases через Document API базы YDB.
type docStore struct {
	endpoint string
	token    string
	client   *http.Client
}

func (s *docStore) put(ctx context.Context, p phrase, at time.Time) error {
	type attr struct {
		S string `json:"S"`
	}
	item := map[string]attr{
		"feed":  {"station"},
		"id":    {at.UTC().Format(idLayout)},
		"text":  {p.Text},
		"tts":   {p.TTS},
		"voice": {p.Voice},
	}
	if p.SoundID != "" {
		item["sound_id"] = attr{p.SoundID}
	}
	if err := s.call(ctx, "PutItem", map[string]any{"TableName": "phrases", "Item": item}, nil); err != nil {
		return fmt.Errorf("запись фразы: %w", err)
	}
	return nil
}

// lastSound - sound_id последней фразы или "", если фраз нет или она без загруженного звука.
func (s *docStore) lastSound(ctx context.Context) (string, error) {
	var out struct {
		Items []struct {
			SoundID struct {
				S string `json:"S"`
			} `json:"sound_id"`
		} `json:"Items"`
	}
	err := s.call(ctx, "Query", map[string]any{
		"TableName":                 "phrases",
		"KeyConditionExpression":    "feed = :feed",
		"ExpressionAttributeValues": map[string]any{":feed": map[string]string{"S": "station"}},
		"ScanIndexForward":          false,
		"Limit":                     1,
		"ConsistentRead":            true,
	}, &out)
	if err != nil {
		return "", fmt.Errorf("чтение последней фразы: %w", err)
	}
	if len(out.Items) == 0 {
		return "", nil
	}
	return out.Items[0].SoundID.S, nil
}

func (s *docStore) call(ctx context.Context, action string, input, reply any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Amz-Target", "DynamoDB_20120810."+action)

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("код %d: %s", resp.StatusCode, msg)
	}
	if reply == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(reply); err != nil {
		return fmt.Errorf("ответ не разобран: %w", err)
	}
	return nil
}
