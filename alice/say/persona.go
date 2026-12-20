package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// persona - файл alice/personas/<имя>.md: в шапке голос и модели, ниже характер для Gemini.
type persona struct {
	VoiceID   string
	Model     string // модель ElevenLabs
	TextModel string // модель Gemini, нужна только для --generate
	Character string
}

var (
	personaName = regexp.MustCompile(`^[a-z0-9-]+$`)
	// Значения уходят в адрес запроса и в JSON, поэтому лишние символы - это опечатка в файле.
	personaValue = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	textModel    = regexp.MustCompile(`^[a-z0-9.-]*$`)
)

func loadPersona(dir, name string) (persona, error) {
	if !personaName.MatchString(name) {
		return persona{}, fmt.Errorf("имя персонажа %q: нужны латинские буквы, цифры и дефис", name)
	}
	path := filepath.Join(dir, name+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return persona{}, fmt.Errorf("персонаж %s: %w", name, err)
	}

	values := map[string]string{}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	header, character, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(text, "---\n") {
		return persona{}, fmt.Errorf("в %s нет шапки между строками ---", path)
	}
	for _, line := range strings.Split(header, "\n") {
		key, value, _ := strings.Cut(line, ":")
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	for _, key := range []string{"voice_id", "model"} {
		if !personaValue.MatchString(values[key]) {
			return persona{}, fmt.Errorf("в шапке %s нужен %s: латинские буквы, цифры и _", path, key)
		}
	}
	if !textModel.MatchString(values["text_model"]) {
		return persona{}, fmt.Errorf("в шапке %s неверный text_model: %q", path, values["text_model"])
	}
	return persona{
		VoiceID: values["voice_id"], Model: values["model"], TextModel: values["text_model"],
		Character: strings.TrimSpace(character),
	}, nil
}
