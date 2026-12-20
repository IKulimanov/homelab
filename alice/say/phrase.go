package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Лимит Диалогов на response.text и response.tts.
const maxRunes = 1024

// Эффекты из документации Диалогов. Psychodelic там написан именно так.
var effects = []string{"behind_the_wall", "hamster", "megaphone", "pitch_down", "psychodelic", "pulse", "train_announce"}

var usage = `say [флаги] "текст"
  --effect <имя>   эффект на всю фразу: ` + strings.Join(effects, ", ") + `
  --sound <имя>    звук перед фразой: game-win-1, music-piano-c-1
                   список: https://yandex.ru/dev/dialogs/alice/doc/ru/sounds
  --raw            в тексте уже есть разметка tts: ударения, паузы, теги`

var (
	soundName = regexp.MustCompile(`^[a-z0-9-]+$`)
	audioTag  = regexp.MustCompile(`<speaker\s+audio=[^>]*>`)

	pauseMark  = regexp.MustCompile(`(?:^|\s)sil\s*<\[[^\]]*\]>`)
	tagMark    = regexp.MustCompile(`<speaker\s[^<>]*>|\s*<\[[^\]]*\]>`)
	stressMark = regexp.MustCompile(`\+([аеёиоуыэюяАЕЁИОУЫЭЮЯ])`)

	spaces           = regexp.MustCompile(`\s+`)
	spaceBeforePunct = regexp.MustCompile(`\s+([,.!?:;])`)
)

// parsePhrase разбирает аргументы say и собирает фразу: text для экрана без разметки и tts для голоса.
func parsePhrase(args []string) (phrase, error) {
	fs := flag.NewFlagSet("say", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	effect := fs.String("effect", "", "")
	sound := fs.String("sound", "", "")
	raw := fs.Bool("raw", false, "")
	if err := fs.Parse(args); err != nil {
		return phrase{}, fmt.Errorf("флаги: %w", err)
	}
	if fs.NArg() != 1 {
		return phrase{}, errors.New(`нужен один текст в кавычках, флаги стоят перед текстом: say --effect megaphone "Ужин готов"`)
	}

	tts := strings.TrimSpace(fs.Arg(0))
	text := tts
	if *raw {
		text = stripMarkup(tts)
		if strings.ContainsAny(text, "<>") {
			return phrase{}, fmt.Errorf("не разобрал разметку, остались угловые скобки: %s", text)
		}
	} else if strings.ContainsAny(tts, "<>") || stressMark.MatchString(tts) {
		return phrase{}, errors.New("в тексте есть разметка (угловые скобки или + перед гласной): добавь --raw")
	}
	if text == "" {
		return phrase{}, errors.New("текст пустой")
	}
	if n := utf8.RuneCountInString(text); n > maxRunes {
		return phrase{}, fmt.Errorf("текст длиннее %d символов: %d", maxRunes, n)
	}

	if *effect != "" {
		if !slices.Contains(effects, *effect) {
			return phrase{}, fmt.Errorf("нет эффекта %q, есть: %s", *effect, strings.Join(effects, ", "))
		}
		tts = `<speaker effect="` + *effect + `">` + tts + `<speaker effect="-">`
	}
	if *sound != "" {
		name, err := fullSoundName(*sound)
		if err != nil {
			return phrase{}, err
		}
		tts = `<speaker audio="` + name + `.opus"> ` + tts
	}
	// Теги звуков Диалоги в лимит не считают, про теги эффектов такой оговорки нет.
	if n := utf8.RuneCountInString(strings.TrimSpace(audioTag.ReplaceAllString(tts, ""))); n > maxRunes {
		return phrase{}, fmt.Errorf("текст вместе с разметкой длиннее %d символов: %d", maxRunes, n)
	}
	return phrase{Text: text, TTS: tts, Voice: "alice"}, nil
}

// fullSoundName дополняет короткое имя: в библиотеке только префиксы alice-sounds- и alice-music-.
// Есть ли такой звук, не проверяется: список есть только на страницах документации.
func fullSoundName(name string) (string, error) {
	name = strings.TrimSuffix(name, ".opus")
	if !soundName.MatchString(name) {
		return "", fmt.Errorf("имя звука %q: нужны латинские буквы, цифры и дефис, например game-win-1", name)
	}
	switch {
	case strings.HasPrefix(name, "alice-"):
		return name, nil
	case strings.HasPrefix(name, "music-"):
		return "alice-" + name, nil
	default:
		return "alice-sounds-" + name, nil
	}
}

func stripMarkup(s string) string {
	s = pauseMark.ReplaceAllString(s, " ")
	s = tagMark.ReplaceAllString(s, "")
	s = stressMark.ReplaceAllString(s, "$1")
	s = spaces.ReplaceAllString(s, " ")
	s = spaceBeforePunct.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}
