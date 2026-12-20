package main

import (
	"strings"
	"testing"
)

func TestParsePhrase(t *testing.T) {
	for name, tc := range map[string]struct {
		args      []string
		text, tts string
	}{
		"звук и эффект": {
			args: []string{"--effect", "megaphone", "--sound", "game-win-1", "Ужин через десять минут"},
			text: "Ужин через десять минут",
			tts: `<speaker audio="alice-sounds-game-win-1.opus"> ` +
				`<speaker effect="megaphone">Ужин через десять минут<speaker effect="-">`,
		},
		"музыка лежит под другим префиксом": {
			args: []string{"--sound", "music-piano-c-1", "привет"},
			text: "привет",
			tts:  `<speaker audio="alice-music-piano-c-1.opus"> привет`,
		},
		"полное имя звука из документации": {
			args: []string{"--sound", "alice-sounds-game-win-1.opus", "привет"},
			text: "привет",
			tts:  `<speaker audio="alice-sounds-game-win-1.opus"> привет`,
		},
		"разметка не попадает в text": {
			args: []string{"--raw", `<speaker audio="alice-sounds-game-win-1.opus">Ив+ан, sil <[500]> плит+а <[p ll i t aa]> скуч+ает sil <[300]>!`},
			text: "Иван, плита скучает!",
			tts:  `<speaker audio="alice-sounds-game-win-1.opus">Ив+ан, sil <[500]> плит+а <[p ll i t aa]> скуч+ает sil <[300]>!`,
		},
		"плюс не перед гласной остаётся": {
			args: []string{"2 + 2 и C++"},
			text: "2 + 2 и C++",
			tts:  "2 + 2 и C++",
		},
		"теги звуков не входят в лимит tts": {
			args: []string{"--sound", "game-win-1", strings.Repeat("ё", maxRunes)},
			text: strings.Repeat("ё", maxRunes),
			tts:  `<speaker audio="alice-sounds-game-win-1.opus"> ` + strings.Repeat("ё", maxRunes),
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := parsePhrase(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if p.Text != tc.text {
				t.Errorf("text = %q, нужно %q", p.Text, tc.text)
			}
			if p.TTS != tc.tts {
				t.Errorf("tts = %q, нужно %q", p.TTS, tc.tts)
			}
		})
	}
}

func TestParsePhraseRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"неизвестный эффект":     {[]string{"--effect", "megafon", "привет"}, "megaphone"},
		"имя звука ломает тег":   {[]string{"--sound", `a"><b`, "привет"}, "звук"},
		"тег без --raw":          {[]string{`<speaker effect="hamster">привет`}, "--raw"},
		"ударение без --raw":     {[]string{"прив+ет"}, "--raw"},
		"незакрытый тег":         {[]string{"--raw", `<speaker effect="hamster" привет`}, "разметк"},
		"только разметка":        {[]string{"--raw", "sil <[500]>"}, "пустой"},
		"флаг после текста":      {[]string{"привет", "--effect", "hamster"}, "перед текстом"},
		"эффект не влез в лимит": {[]string{"--effect", "hamster", strings.Repeat("ё", maxRunes)}, "1024"},
		"неизвестный флаг":       {[]string{"--efect", "hamster", "привет"}, "efect"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parsePhrase(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ошибка %v, нужно упоминание %q", err, tc.want)
			}
		})
	}
}

func parsePhrase(args []string) (request, error) {
	o, err := parseOptions(args)
	if err != nil {
		return request{}, err
	}
	return o.request(o.text)
}
