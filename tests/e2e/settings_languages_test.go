package e2e

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/gdamore/tcell/v3"
)

func TestLanguagePickersOpenSettingsAndUseInstalledPack(t *testing.T) {
	for _, entry := range []string{"Settings", "Command", "Overflow"} {
		t.Run(entry, func(t *testing.T) {
			h := newTestHarness(t, 120, 40)
			h.app.Settings.Language.Packs = []config.LanguagePackSetting{{Name: "Español", Locale: "es"}}
			h.exec("settings.openUI")
			tabs := h.app.EditorGroup.TabCount()
			if entry == "Overflow" {
				clickRowControl(t, h, "General", "»")
				h.clickText("Languages")
			} else {
				if entry == "Settings" {
					clickRowControl(t, h, "Display language", "English")
				} else {
					h.exec("language.select")
				}
				h.assertContains("Download more languages…")
				h.pressRune('D')
				h.pressKey(tcell.KeyEnter, tcell.ModNone)
			}
			if h.app.EditorGroup.TabCount() != tabs || !rowHas(h, "Español", "es") {
				t.Fatalf("picker did not open the Languages section in the existing tab:\n%s", h.screenText())
			}
			h.exec("settings.apply")
			if h.app.Settings.Language.Locale != "" {
				t.Fatalf("navigating changed the display language to %q", h.app.Settings.Language.Locale)
			}
			h.clickText("English")
			h.pressRune('E')
			h.pressRune('s')
			h.pressKey(tcell.KeyEnter, tcell.ModNone)
			if config.LoadSettings().Language.Locale != "es" {
				t.Fatal("language selector did not save the installed pack")
			}
			h.assertContains("restart")
		})
	}
}
