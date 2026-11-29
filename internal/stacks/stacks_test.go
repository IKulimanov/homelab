package stacks

import "testing"

func TestT5_1_PlatformIsServiceAndBuilt(t *testing.T) {
	if got := Kind("platform"); got != "служебные" {
		t.Fatalf("Kind(platform) = %q, want служебные", got)
	}
	if !Built("platform") {
		t.Fatal("Built(platform) = false, want true")
	}
}

func TestT5_2_AppsIsOwnAndBuilt(t *testing.T) {
	if got := Kind("apps"); got != "свои" {
		t.Fatalf("Kind(apps) = %q, want свои", got)
	}
	if !Built("apps") {
		t.Fatal("Built(apps) = false, want true")
	}
}

func TestT5_3_OtherStacksAreExternalAndNotBuilt(t *testing.T) {
	for _, name := range []string{"media-stack", "media", "reader", ""} {
		t.Run(name, func(t *testing.T) {
			if got := Kind(name); got != "внешние" {
				t.Errorf("Kind(%q) = %q, want внешние", name, got)
			}
			if Built(name) {
				t.Errorf("Built(%q) = true, want false", name)
			}
		})
	}
}
