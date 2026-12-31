package app

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

//go:embed contributors.json
var contributorsJSON []byte

const (
	aboutCreditsMaxHeight = 15
	aboutCreditsMinHeight = 3
	// Screen rows needed besides the credits list: the dialog's top offset, borders,
	// title, info rows, divider, heading, "Thank you!", Close button and gaps, plus the editor border and status bar.
	aboutDialogChromeRows = 21
)

type aboutCredits struct {
	Contributors []string `json:"contributors"`
	Reporters    []string `json:"reporters"`
}

func creditNames() []string {
	var c aboutCredits
	if err := json.Unmarshal(contributorsJSON, &c); err != nil {
		return nil
	}
	return append(c.Contributors, c.Reporters...)
}

func (a *App) ShowAbout() {
	if a.Root.HasModalOverlay() {
		return
	}
	info := widgets.NewKeyValueListWidget([]widgets.KeyValueEntry{
		{Key: i18n.Text("about.version"), Value: a.Version},
		{Key: i18n.Text("about.website"), Value: "https://tttedit.dev"},
		{Key: i18n.Text("about.gitHub"), Value: "https://github.com/eugenioenko/ttt"},
	})
	info.InvertStyles = true

	divider := widgets.NewDividerWidget(widgets.DividerConfig{})
	divider.Box.MarginTop = 1

	heading := widgets.NewParagraphWidget(i18n.Text("about.credits"))
	heading.Box.MarginTop = 1
	heading.Box.MarginBottom = 1

	// wrapText only breaks at ' ', so the no-break space keeps each "·" on its name's line.
	names := widgets.NewParagraphWidget(strings.Join(creditNames(), " · "))
	names.Style = term.StyleMuted
	list := widgets.NewVStackWidget(names)
	list.MeasureGrow = true
	scroll := widgets.NewScrollViewWidget(list)
	scroll.KeyScroll = true
	scroll.WheelStep = 1
	credits := widgets.NewBoxWidget(widgets.BoxModel{})
	credits.Child = scroll
	credits.FixedHeight = aboutCreditsMaxHeight
	if a.Screen != nil {
		_, sh := a.Screen.Size()
		credits.FixedHeight = max(aboutCreditsMinHeight, min(aboutCreditsMaxHeight, sh-aboutDialogChromeRows))
	}

	thanks := widgets.NewParagraphWidget(i18n.Text("about.thankYou"))
	thanks.Box.MarginTop = 1

	dialog := widgets.NewDialogWidget(60)
	dialog.Title = i18n.Text("about.aboutTTTEditor")
	dialog.Borders = *a.Borders
	dialog.SetContent(widgets.NewVStackWidget(info, divider, heading, credits, thanks))
	dialog.Buttons = []widgets.DialogButton{
		{Label: i18n.Text("general.closeButton"), Handler: func() { a.DismissDialog() }},
	}
	dialog.OnDismiss = func() { a.DismissDialog() }
	dialog.Build()
	a.ShowDialog(ui.NewWidgetAdapter(dialog))
}
