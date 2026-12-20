package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

const metadataTokenURL = "http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token"

// Фразы одной ленты лежат в одном разделе таблицы, id — время записи в UTC постоянной длины.
// Поэтому последняя фраза — первая в обратном порядке, одно чтение без индексов.
const lastPhraseQuery = `{
	"TableName": "phrases",
	"KeyConditionExpression": "feed = :feed",
	"ExpressionAttributeValues": {":feed": {"S": "station"}},
	"ScanIndexForward": false,
	"Limit": 1,
	"ConsistentRead": true
}`

type Phrase struct {
	Text string
	TTS  string
}

// docStore читает фразы через Document API. SDK YDB не используется: новые версии требуют Go 1.24,
// а среда функции — Go 1.23.
type docStore struct {
	endpoint string
	tokenURL string
	client   *http.Client
}

// Last возвращает последнюю фразу или nil, если фраз ещё нет.
func (s *docStore) Last(ctx context.Context) (*Phrase, error) {
	token, err := s.token(ctx)
	if err != nil {
		return nil, fmt.Errorf("токен сервисного аккаунта: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader([]byte(lastPhraseQuery)))
	if err != nil {
		return nil, fmt.Errorf("запрос к базе: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Amz-Target", "DynamoDB_20120810.Query")

	type attr struct {
		S string `json:"S"`
	}
	var out struct {
		Items []struct {
			Text attr `json:"text"`
			TTS  attr `json:"tts"`
		} `json:"Items"`
	}
	if err := s.do(req, &out); err != nil {
		return nil, fmt.Errorf("чтение фразы: %w", err)
	}
	if len(out.Items) == 0 {
		return nil, nil
	}
	return &Phrase{Text: out.Items[0].Text.S, TTS: out.Items[0].TTS.S}, nil
}

func (s *docStore) token(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.tokenURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := s.do(req, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("пустой токен: у версии функции не указан сервисный аккаунт?")
	}
	return out.AccessToken, nil
}

func (s *docStore) do(req *http.Request, out interface{}) error {
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		// Тело ответа с токеном сюда не попадает: оно приходит только с кодом 200.
		return fmt.Errorf("код %d: %.200s", resp.StatusCode, body)
	}
	return json.Unmarshal(body, out)
}
