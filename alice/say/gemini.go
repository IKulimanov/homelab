package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	geminiURL = "https://generativelanguage.googleapis.com"

	// Реплика длиннее звучит дольше полминуты, шутка столько не живёт.
	maxGenerated = 300
)

// Звуки, из которых Gemini выбирает для голоса alice. Имена придумывать нельзя: Станция такой звук не сыграет.
var generatedSounds = []string{
	`<speaker audio="alice-sounds-game-win-1.opus">`,
	`<speaker audio="alice-sounds-game-loss-1.opus">`,
	`<speaker audio="alice-sounds-human-laugh-1.opus">`,
	`<speaker audio="alice-sounds-things-explosion-1.opus">`,
	`<speaker audio="alice-sounds-animals-dog-1.opus">`,
	`<speaker audio="alice-sounds-transport-ship-horn-1.opus">`,
}

const commonRules = `Ты пишешь одну реплику. Её произнесёт умная колонка, слушатели стоят рядом.
- Пиши по-русски, от лица персонажа: от одной до трёх коротких фраз, всего до 250 символов.
- Смысл задания должен быть понятен на слух с первого раза.
- Числа пиши словами. Без эмодзи, ремарок, кавычек вокруг реплики и имени говорящего.
`

// voiceRules - какая разметка разрешена: у голосов она разная.
func voiceRules(voice string) string {
	if voice == voiceEleven {
		return `- Интонацию задавай одной или двумя пометками перед фразой: [sighs], [sarcastic], [laughs], [whispers], [excited].
- Другой разметки не используй.`
	}
	return `- Знак + ставь перед ударной гласной, только если слово легко прочитать неверно: з+амок.
- Пауза: sil <[400]>, число - миллисекунды, не больше двух пауз.
- Можно добавить один или два звука, только из этого списка и без изменений:
` + strings.Join(generatedSounds, "\n") + `
- Другой разметки не используй.`
}

// checkGenerated ловит то, что Gemini делает вопреки правилам. Остальную разметку проверит options.request.
func checkGenerated(req request) error {
	if n := utf8.RuneCountInString(req.Text); n > maxGenerated {
		return fmt.Errorf("реплика длиннее %d символов: %d", maxGenerated, n)
	}
	if strings.ContainsFunc(req.Text, func(r rune) bool { return unicode.Is(unicode.So, r) }) {
		return errors.New("в реплике есть эмодзи")
	}
	return nil
}

func checkGeneratedSounds(line string) error {
	for _, tag := range audioTag.FindAllString(line, -1) {
		if !slices.Contains(generatedSounds, tag) {
			return fmt.Errorf("звука нет в списке: %s", tag)
		}
	}
	return nil
}

type gemini struct {
	baseURL string
	key     string
	client  *http.Client
}

type geminiPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

// line просит одну реплику в роли персонажа, с разметкой для голоса voice.
func (g *gemini) line(ctx context.Context, p persona, voice, task string) (string, error) {
	line, err := g.request(ctx, p, voice, task)
	if err != nil {
		return "", fmt.Errorf("реплика от Gemini: %w", err)
	}
	return line, nil
}

func (g *gemini) request(ctx context.Context, p persona, voice, task string) (string, error) {
	system := "Персонаж:\n" + p.Character + "\n\n" + commonRules + voiceRules(voice)
	body, err := json.Marshal(map[string]any{
		"systemInstruction": geminiContent{Parts: []geminiPart{{Text: system}}},
		"contents":          []geminiContent{{Role: "user", Parts: []geminiPart{{Text: "Задание: " + task}}}},
		"generationConfig": map[string]any{
			// С запасом: размышления модели могут входить в этот же лимит.
			"maxOutputTokens":  4096,
			"responseMimeType": "application/json",
			"responseJsonSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"line": map[string]string{"type": "string"}},
				"required":   []string{"line"},
			},
		},
	})
	if err != nil {
		return "", err
	}
	url := g.baseURL + "/v1beta/models/" + p.TextModel + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-goog-api-key", g.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return "", fmt.Errorf("код %d: %s", resp.StatusCode, msg)
	}

	var reply struct {
		Candidates []struct {
			FinishReason string        `json:"finishReason"`
			Content      geminiContent `json:"content"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return "", fmt.Errorf("ответ не разобран: %w", err)
	}
	if len(reply.Candidates) == 0 {
		return "", fmt.Errorf("запрос отклонён, причина: %q", reply.PromptFeedback.BlockReason)
	}
	c := reply.Candidates[0]
	if c.FinishReason != "STOP" {
		return "", fmt.Errorf("ответ не закончен, причина: %s", c.FinishReason)
	}
	var text strings.Builder
	for _, part := range c.Content.Parts {
		if !part.Thought {
			text.WriteString(part.Text)
		}
	}
	var out struct {
		Line string `json:"line"`
	}
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil {
		return "", fmt.Errorf("ответ не разобран: %w", err)
	}
	return out.Line, nil
}
