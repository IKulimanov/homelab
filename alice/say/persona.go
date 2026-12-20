package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// persona - голос и модель ElevenLabs из шапки файла alice/personas/<имя>.md.
type persona struct {
	VoiceID string
	Model   string
}

var (
	personaName = regexp.MustCompile(`^[a-z0-9-]+$`)
	// Значения уходят в адрес запроса и в JSON, поэтому лишние символы - это опечатка в файле.
	personaValue = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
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
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if lines[0] == "---" {
		for _, line := range lines[1:] {
			if line == "---" {
				break
			}
			key, value, _ := strings.Cut(line, ":")
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	for _, key := range []string{"voice_id", "model"} {
		if !personaValue.MatchString(values[key]) {
			return persona{}, fmt.Errorf("в шапке %s нужен %s: латинские буквы, цифры и _", path, key)
		}
	}
	return persona{VoiceID: values["voice_id"], Model: values["model"]}, nil
}
