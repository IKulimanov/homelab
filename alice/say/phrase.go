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
  --voice <голос>  alice (по умолчанию) или eleven - голос персонажа из ElevenLabs

Только с --voice alice:
  --effect <имя>   эффект на всю фразу: ` + strings.Join(effects, ", ") + `
  --sound <имя>    звук перед фразой: game-win-1, music-piano-c-1
                   список: https://yandex.ru/dev/dialogs/alice/doc/ru/sounds
  --raw            в тексте уже есть разметка tts: ударения, паузы, теги

Только с --voice eleven, в тексте можно писать пометки [sighs], [sarcastic]:
  --persona <имя>  персонаж из alice/personas, по умолчанию chef
  --preview        проиграть звук на компьютере и ничего не отправлять`

const (
	voiceAlice  = "alice"
	voiceEleven = "eleven"
)

var (
	soundName = regexp.MustCompile(`^[a-z0-9-]+$`)
	audioTag  = regexp.MustCompile(`<speaker\s+audio=[^>]*>`)

	pauseMark  = regexp.MustCompile(`(?:^|\s)sil\s*<\[[^\]]*\]>`)
	tagMark    = regexp.MustCompile(`<speaker\s[^<>]*>|\s*<\[[^\]]*\]>`)
	stressMark = regexp.MustCompile(`\+([аеёиоуыэюяАЕЁИОУЫЭЮЯ])`)

	// Пометки ElevenLabs: [sighs], [sarcastic].
	voiceTag = regexp.MustCompile(`\[[^\[\]]*\]`)

	spaces           = regexp.MustCompile(`\s+`)
	spaceBeforePunct = regexp.MustCompile(`\s+([,.!?:;])`)
)

// request - разобранная команда. Для eleven TTS пуст: тег со звуком появится после загрузки в Диалоги.
type request struct {
	phrase
	Speech  string // текст для ElevenLabs вместе с пометками
	Persona string
	Preview bool
}

// parsePhrase разбирает аргументы say и собирает фразу: text для экрана без разметки и tts для голоса.
func parsePhrase(args []string) (request, error) {
	fs := flag.NewFlagSet("say", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	voice := fs.String("voice", voiceAlice, "")
	effect := fs.String("effect", "", "")
	sound := fs.String("sound", "", "")
	raw := fs.Bool("raw", false, "")
	persona := fs.String("persona", "chef", "")
	preview := fs.Bool("preview", false, "")
	if err := fs.Parse(args); err != nil {
		return request{}, fmt.Errorf("флаги: %w", err)
	}
	if fs.NArg() != 1 {
		return request{}, errors.New(`нужен один текст в кавычках, флаги стоят перед текстом: say --effect megaphone "Ужин готов"`)
	}

	switch *voice {
	case voiceAlice:
		if *preview {
			return request{}, errors.New("--preview работает только с --voice eleven")
		}
		p, err := alicePhrase(fs.Arg(0), *effect, *sound, *raw)
		return request{phrase: p}, err
	case voiceEleven:
		if *effect != "" || *sound != "" || *raw {
			return request{}, errors.New("--effect, --sound и --raw работают только с --voice alice")
		}
		speech := strings.TrimSpace(fs.Arg(0))
		text, err := elevenText(speech)
		if err != nil {
			return request{}, err
		}
		return request{
			phrase: phrase{Text: text, Voice: voiceEleven}, Speech: speech, Persona: *persona, Preview: *preview,
		}, nil
	default:
		return request{}, fmt.Errorf("нет голоса %q, есть: %s, %s", *voice, voiceAlice, voiceEleven)
	}
}

// elevenText убирает из текста пометки ElevenLabs: на экране они не нужны.
func elevenText(speech string) (string, error) {
	if strings.ContainsAny(speech, "<>") || stressMark.MatchString(speech) {
		return "", errors.New("разметку Алисы (угловые скобки, + перед гласной) ElevenLabs не понимает")
	}
	text := tidy(voiceTag.ReplaceAllString(speech, " "))
	return text, checkText(text)
}

func checkText(text string) error {
	if text == "" {
		return errors.New("текст пустой")
	}
	if n := utf8.RuneCountInString(text); n > maxRunes {
		return fmt.Errorf("текст длиннее %d символов: %d", maxRunes, n)
	}
	return nil
}

func alicePhrase(input, effect, sound string, raw bool) (phrase, error) {
	tts := strings.TrimSpace(input)
	text := tts
	if raw {
		text = stripMarkup(tts)
		if strings.ContainsAny(text, "<>") {
			return phrase{}, fmt.Errorf("не разобрал разметку, остались угловые скобки: %s", text)
		}
	} else if strings.ContainsAny(tts, "<>") || stressMark.MatchString(tts) {
		return phrase{}, errors.New("в тексте есть разметка (угловые скобки или + перед гласной): добавь --raw")
	}
	if err := checkText(text); err != nil {
		return phrase{}, err
	}

	if effect != "" {
		if !slices.Contains(effects, effect) {
			return phrase{}, fmt.Errorf("нет эффекта %q, есть: %s", effect, strings.Join(effects, ", "))
		}
		tts = `<speaker effect="` + effect + `">` + tts + `<speaker effect="-">`
	}
	if sound != "" {
		name, err := fullSoundName(sound)
		if err != nil {
			return phrase{}, err
		}
		tts = `<speaker audio="` + name + `.opus"> ` + tts
	}
	// Теги звуков Диалоги в лимит не считают, про теги эффектов такой оговорки нет.
	if n := utf8.RuneCountInString(strings.TrimSpace(audioTag.ReplaceAllString(tts, ""))); n > maxRunes {
		return phrase{}, fmt.Errorf("текст вместе с разметкой длиннее %d символов: %d", maxRunes, n)
	}
	return phrase{Text: text, TTS: tts, Voice: voiceAlice}, nil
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
	return tidy(stressMark.ReplaceAllString(s, "$1"))
}

func tidy(s string) string {
	s = spaces.ReplaceAllString(s, " ")
	s = spaceBeforePunct.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}
