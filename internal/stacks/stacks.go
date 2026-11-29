// Package stacks - общий признак стека для панели и ops-bot: категория и то, собираем ли мы его образы.
package stacks

// Kinds - категории стеков в порядке вывода.
var Kinds = []string{"служебные", "свои", "внешние"}

// Kind возвращает категорию стека: служебные - platform, свои - apps, всё остальное - внешние.
func Kind(name string) string {
	switch name {
	case "platform":
		return "служебные"
	case "apps":
		return "свои"
	default:
		return "внешние"
	}
}

// Built - стеки, где версии собираем мы и откат через тег имеет смысл.
func Built(name string) bool {
	return name == "platform" || name == "apps"
}
