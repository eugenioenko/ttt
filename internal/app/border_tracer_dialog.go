package app

import (
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

const (
	borderTracerDefaultDelay  = 25
	borderTracerDefaultLength = 50
	borderTracerMinDelay      = 5
	borderTracerMaxDelay      = 1000
	borderTracerMinLength     = 1
	borderTracerMaxLength     = 500
)

func (a *App) ShowBorderAnimation() {
	if a.Root.HasModalOverlay() {
		return
	}
	opts := a.borderTracerOptions
	if opts.delayMS == 0 {
		opts = borderTracerOptions{delayMS: borderTracerDefaultDelay, length: borderTracerDefaultLength, rgb: true}
	}

	errorLabel := widgets.NewLabelWidget(widgets.LabelConfig{Style: term.StyleDanger})
	delay := widgets.NewInputWidget(widgets.InputConfig{})
	delay.SetText(strconv.Itoa(opts.delayMS))
	length := widgets.NewInputWidget(widgets.InputConfig{})
	length.SetText(strconv.Itoa(opts.length))
	rgb := widgets.NewCheckboxWidget(widgets.CheckboxConfig{Label: i18n.Text("borderAnimation.rgb"), Checked: opts.rgb})
	text := widgets.NewCheckboxWidget(widgets.CheckboxConfig{Label: i18n.Text("borderAnimation.text"), Checked: opts.text})

	parse := func(input *widgets.InputWidget, field string, low, high int) (int, bool) {
		value, err := strconv.Atoi(strings.TrimSpace(input.Text()))
		if err != nil || value < low || value > high {
			errorLabel.Config.Text = i18n.Format("borderAnimation.invalidNumber", i18n.Args{"field": field, "min": low, "max": high})
			return 0, false
		}
		return value, true
	}
	start := func() {
		delayMS, ok := parse(delay, i18n.Text("borderAnimation.delay"), borderTracerMinDelay, borderTracerMaxDelay)
		if !ok {
			return
		}
		cells, ok := parse(length, i18n.Text("borderAnimation.length"), borderTracerMinLength, borderTracerMaxLength)
		if !ok {
			return
		}
		a.DismissDialog()
		a.startBorderTracer(borderTracerOptions{delayMS: delayMS, length: cells, rgb: rgb.Config.Checked, text: text.Config.Checked})
	}
	delay.Config.OnSubmit = func(string) { start() }
	length.Config.OnSubmit = func(string) { start() }

	row := func(caption string, input *widgets.InputWidget) widgets.Widget {
		label := widgets.NewLabelWidget(widgets.LabelConfig{Text: caption})
		label.FixedWidth = 14
		r := widgets.NewHStackWidget(label, input)
		r.FixedHeight = 1
		return r
	}

	fields := widgets.NewVStackWidget(
		row(i18n.Text("borderAnimation.delay"), delay),
		row(i18n.Text("borderAnimation.length"), length),
		rgb, text,
	)
	fields.Gap = 1

	dialog := widgets.NewDialogWidget(50)
	dialog.Title = i18n.Text("general.borderAnimation")
	dialog.Borders = *a.Borders
	dialog.SetContent(widgets.NewVStackWidget(fields, errorLabel))
	dialog.OnDismiss = a.DismissDialog
	dialog.Buttons = []widgets.DialogButton{{Label: i18n.Text("general.cancelButton"), Handler: a.DismissDialog}}
	if a.borderTracer != nil {
		dialog.Buttons = append(dialog.Buttons, widgets.DialogButton{Label: i18n.Text("borderAnimation.turnOff"), Handler: func() {
			a.DismissDialog()
			a.stopBorderTracer()
		}})
	}
	dialog.Buttons = append(dialog.Buttons, widgets.DialogButton{Label: i18n.Text("borderAnimation.start"), Handler: start})
	dialog.Build()
	a.ShowDialog(ui.NewWidgetAdapter(dialog))
}
