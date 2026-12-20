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
  --voice <голос>       alice (по умолчанию) или eleven - голос персонажа из ElevenLabs
  --generate <задание>  вместо текста: реплику напишет Gemini в роли персонажа
  --persona <имя>       персонаж из alice/personas, по умолчанию chef

Только с --voice alice:
  --effect <имя>   эффект на всю фразу: ` + strings.Join(effects, ", ") + `
  --sound <имя>    звук перед фразой: game-win-1, music-piano-c-1
                   список: https://yandex.ru/dev/dialogs/alice/doc/ru/sounds
  --raw            в тексте уже есть разметка tts: ударения, паузы, теги

Только с --voice eleven, в тексте можно писать пометки [sighs], [sarcastic]:
  --preview        проиграть звук на компьютере и ничего не отправлять

say gc             удалить из Диалогов старые звуки eleven, кроме 20 последних`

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

// options - разобранная команда: либо text, либо задание generate.
type options struct {
	voice    string
	effect   string
	sound    string // полное имя из библиотеки Диалогов
	raw      bool
	persona  string
	preview  bool
	generate string
	text     string
}

// request - фраза, готовая к отправке. Для eleven TTS пуст: тег со звуком появится после загрузки в Диалоги.
type request struct {
	phrase
	Speech  string // текст для ElevenLabs вместе с пометками
	Persona string
	Preview bool
}

// parseOptions проверяет всё, что можно проверить без сети.
func parseOptions(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("say", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.voice, "voice", voiceAlice, "")
	fs.StringVar(&o.effect, "effect", "", "")
	fs.StringVar(&o.sound, "sound", "", "")
	fs.BoolVar(&o.raw, "raw", false, "")
	fs.StringVar(&o.persona, "persona", "chef", "")
	fs.BoolVar(&o.preview, "preview", false, "")
	fs.StringVar(&o.generate, "generate", "", "")
	if err := fs.Parse(args); err != nil {
		return options{}, fmt.Errorf("флаги: %w", err)
	}

	o.generate = strings.TrimSpace(o.generate)
	switch {
	case o.generate != "" && fs.NArg() > 0:
		return options{}, errors.New("с --generate текст не нужен: его напишет Gemini")
	case o.generate != "" && o.raw:
		return options{}, errors.New("--raw не сочетается с --generate: разметку расставит Gemini")
	case o.generate == "" && fs.NArg() != 1:
		return options{}, errors.New(`нужен один текст в кавычках, флаги стоят перед текстом: say --effect megaphone "Ужин готов"`)
	}
	o.text = fs.Arg(0)

	switch o.voice {
	case voiceAlice:
		if o.preview {
			return options{}, errors.New("--preview работает только с --voice eleven")
		}
	case voiceEleven:
		if o.effect != "" || o.sound != "" || o.raw {
			return options{}, errors.New("--effect, --sound и --raw работают только с --voice alice")
		}
	default:
		return options{}, fmt.Errorf("нет голоса %q, есть: %s, %s", o.voice, voiceAlice, voiceEleven)
	}
	if o.effect != "" && !slices.Contains(effects, o.effect) {
		return options{}, fmt.Errorf("нет эффекта %q, есть: %s", o.effect, strings.Join(effects, ", "))
	}
	if o.sound != "" {
		name, err := fullSoundName(o.sound)
		if err != nil {
			return options{}, err
		}
		o.sound = name
	}
	return o, nil
}

// request собирает фразу: text для экрана без разметки и то, что прозвучит.
func (o options) request(input string) (request, error) {
	if o.voice == voiceAlice {
		p, err := alicePhrase(input, o.effect, o.sound, o.raw)
		return request{phrase: p}, err
	}
	speech := strings.TrimSpace(input)
	text, err := elevenText(speech)
	if err != nil {
		return request{}, err
	}
	return request{
		phrase: phrase{Text: text, Voice: voiceEleven}, Speech: speech, Persona: o.persona, Preview: o.preview,
	}, nil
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
		tts = `<speaker effect="` + effect + `">` + tts + `<speaker effect="-">`
	}
	if sound != "" {
		tts = `<speaker audio="` + sound + `.opus"> ` + tts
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
