// Навык Алисы «Говорун Фёдор»: на любой запрос отдаёт последнюю фразу из YDB и завершает сессию.
// Фразы пишет команда say (alice/say).
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"
)

type Request struct {
	Version string `json:"version"`
	Request struct {
		OriginalUtterance string `json:"original_utterance"`
	} `json:"request"`
}

type Response struct {
	Version  string `json:"version"`
	Response Reply  `json:"response"`
}

type Reply struct {
	Text       string `json:"text"`
	TTS        string `json:"tts"`
	EndSession bool   `json:"end_session"`
}

const (
	emptyText = "Мне пока нечего сказать"
	errorText = "Не получилось прочитать фразу, попробуй ещё раз"
)

// Диалоги ждут ответ 4,5 секунды вместе с сетью и холодным стартом, поэтому на базу отдаём меньше.
const storeTimeout = 2500 * time.Millisecond

type phraseStore interface {
	Last(ctx context.Context) (*Phrase, error)
}

func Handler(ctx context.Context, req *Request) (*Response, error) {
	return handle(ctx, req, &docStore{
		endpoint: os.Getenv("DOCAPI_ENDPOINT"),
		tokenURL: metadataTokenURL,
		client:   http.DefaultClient,
	}), nil
}

func handle(ctx context.Context, req *Request, store phraseStore) *Response {
	version := "1.0"
	if req != nil && req.Version != "" {
		version = req.Version
	}
	reply := func(text, tts string) *Response {
		return &Response{Version: version, Response: Reply{Text: text, TTS: tts, EndSession: true}}
	}

	// Диалоги регулярно проверяют навык запросом ping; тратить на него чтение базы незачем.
	if req != nil && req.Request.OriginalUtterance == "ping" {
		return reply("ok", "ok")
	}

	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	p, err := store.Last(ctx)
	if err != nil {
		log.Printf("ошибка: %v", err)
		return reply(errorText, errorText)
	}
	if p == nil {
		return reply(emptyText, emptyText)
	}
	return reply(p.Text, p.TTS)
}
