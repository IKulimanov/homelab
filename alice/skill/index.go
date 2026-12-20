// Навык Алисы «Голос»: на любой запрос отдаёт фразу и завершает сессию.
// Этап 1: фраза зашита в код. Дальше она будет читаться из YDB.
package main

import "context"

type Request struct {
	Version string `json:"version"`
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
	phraseText = "Иван, плита скучает. Это навык-попугай, связь работает."
	phraseTTS  = `<speaker audio="alice-sounds-game-win-1.opus"> Ив+ан, sil <[500]> плит+а скуч+ает. sil <[700]> Это н+авык-поп+угай, связь раб+отает.`
)

func Handler(ctx context.Context, req *Request) (*Response, error) {
	v := "1.0"
	if req != nil && req.Version != "" {
		v = req.Version
	}
	return &Response{
		Version:  v,
		Response: Reply{Text: phraseText, TTS: phraseTTS, EndSession: true},
	}, nil
}
