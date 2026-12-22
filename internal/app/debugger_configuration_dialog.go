package app

import (
	"github.com/eugenioenko/ttt/v2/internal/dap"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

const consoleDefaultID = "default"

type debugConfigDialog struct {
	a              *App
	folder, source string
	labels         map[string]string
	adapter        string
	form           dap.LaunchForm
	loaded         bool
	touched        map[widgets.Widget]bool
	prefilling     bool

	adapterMenu                        *widgets.DropdownWidget
	name, program, args, cwd, env      *widgets.InputWidget
	processID, host, port              *widgets.InputWidget
	request                            *widgets.TabsWidget
	console                            *widgets.DropdownWidget
	consoleValue                       string
	stopOnEntry                        *widgets.CheckboxWidget
	errorLabel                         *widgets.LabelWidget
	fields, content                    *widgets.VStackWidget
	commonRows, launchRows, attachRows []widgets.Widget
	view                               *ui.WidgetAdapter
}

func (a *App) showDebugConfigurationDialog(folder, source string, names []string, detected int) {
	d := &debugConfigDialog{a: a, folder: folder, source: source, labels: map[string]string{}, touched: map[widgets.Widget]bool{}}
	entries := make([]widgets.MenuEntry, len(names))
	for i, name := range names {
		d.labels[name] = name
		if i < detected {
			d.labels[name] = i18n.Format("debug.adapterDetected", i18n.Args{"adapter": name})
		}
		entries[i] = widgets.MenuEntry{Label: d.labels[name], Command: name}
	}
	d.adapterMenu = widgets.NewDropdownWidget(widgets.DropdownConfig{
		Entries: entries,
		Box:     &widgets.BoxModel{PaddingLeft: 1, PaddingRight: 1},
		OnMenu: func(entries []widgets.MenuEntry, x, y int) {
			a.showWidgetMenu(entries, x, y, d.selectAdapter)
		},
	})
	d.name = d.input("")
	d.program = d.input("")
	d.args = d.input("--flag value")
	d.cwd = d.input("")
	d.env = d.input("KEY=value KEY2=\"a b\"")
	d.processID = d.input("")
	d.host = d.input("")
	d.port = d.input("")
	d.request = widgets.NewTabsWidget(widgets.TabsConfig{Items: []widgets.TabItem{
		{ID: "launch", Label: i18n.Text("debug.requestLaunch")},
		{ID: "attach", Label: i18n.Text("debug.requestAttach")},
	}})
	d.request.Config.OnTabClick = d.selectRequest
	d.console = widgets.NewDropdownWidget(widgets.DropdownConfig{
		Box: &widgets.BoxModel{PaddingLeft: 1, PaddingRight: 1},
		OnMenu: func(entries []widgets.MenuEntry, x, y int) {
			a.showWidgetMenu(entries, x, y, d.selectConsole)
		},
	})
	d.stopOnEntry = widgets.NewCheckboxWidget(widgets.CheckboxConfig{Label: i18n.Text("debug.formStopOnEntry"), OnChange: func(bool) {
		d.touched[d.stopOnEntry] = true
	}})
	d.errorLabel = widgets.NewLabelWidget(widgets.LabelConfig{Style: term.StyleDanger})

	var labels []*widgets.LabelWidget
	row := func(text string, w widgets.Widget) widgets.Widget {
		label := widgets.NewLabelWidget(widgets.LabelConfig{Text: text})
		labels = append(labels, label)
		r := widgets.NewHStackWidget(label, w)
		r.FixedHeight = 1
		return r
	}
	d.commonRows = []widgets.Widget{
		row(i18n.Text("debug.formAdapter"), d.adapterMenu), row(i18n.Text("debug.formName"), d.name), row(i18n.Text("debug.formRequest"), d.request),
	}
	d.launchRows = []widgets.Widget{
		row(i18n.Text("debug.formProgram"), d.program), row(i18n.Text("debug.formArgs"), d.args), row(i18n.Text("debug.formCwd"), d.cwd),
		row(i18n.Text("debug.formEnv"), d.env), row(i18n.Text("debug.formConsole"), d.console), row("", d.stopOnEntry),
	}
	d.attachRows = []widgets.Widget{row(i18n.Text("debug.formProcessId"), d.processID), row(i18n.Text("debug.formHost"), d.host), row(i18n.Text("debug.formPort"), d.port)}
	labelW := 0
	for _, label := range labels {
		labelW = max(labelW, textwidth.String(label.Config.Text))
	}
	for _, label := range labels {
		label.FixedWidth = labelW + 2
	}
	d.fields = widgets.NewVStackWidget()
	hint := widgets.NewParagraphWidget(i18n.Text("debug.formHint"))
	hint.Style = term.StyleMuted
	d.content = widgets.NewVStackWidget(d.fields, hint)
	d.content.Gap = 1

	dialog := widgets.NewDialogWidget(72)
	dialog.Title = i18n.Text("debug.chooseAdapter")
	dialog.Borders = *a.Borders
	dialog.SetContent(d.content)
	dialog.OnDismiss = a.DismissDialog
	dialog.Buttons = []widgets.DialogButton{
		{Label: i18n.Text("general.cancelButton"), Handler: a.DismissDialog},
		{Label: "&" + i18n.Text("general.create"), Handler: d.create},
	}
	dialog.Build()
	d.adapter = names[0]
	d.reload()
	d.view = ui.NewWidgetAdapter(dialog)
	a.ShowDialog(d.view)
}

func (d *debugConfigDialog) input(placeholder string) *widgets.InputWidget {
	var in *widgets.InputWidget
	in = widgets.NewInputWidget(widgets.InputConfig{
		Placeholder: placeholder,
		OnChange: func(string) {
			if !d.prefilling {
				d.touched[in] = true
			}
		},
		OnSubmit: func(string) { d.create() },
	})
	return in
}

func (d *debugConfigDialog) selectAdapter(name string) {
	d.adapter = name
	d.reload()
}

func (d *debugConfigDialog) selectRequest(index int) {
	d.touched[d.request] = true
	d.request.SetActive(d.request.Config.Items[index].ID)
	d.reload()
}

func (d *debugConfigDialog) selectConsole(id string) {
	d.touched[d.console] = true
	d.setConsole(id)
}

func (d *debugConfigDialog) setConsole(id string) {
	d.consoleValue = id
	label := id
	for _, entry := range d.console.Config.Entries {
		if entry.Command == id {
			label = entry.Label
		}
	}
	d.dropdownLabel(d.console, label)
}

func (d *debugConfigDialog) dropdownLabel(dd *widgets.DropdownWidget, label string) {
	config := dd.Config
	config.Label = label + " " + icons.Get(d.a.Settings.Appearance.Icons, icons.ChevronDown)
	dd.UpdateConfig(config)
}

func (d *debugConfigDialog) setError(text string) {
	d.errorLabel.Config.Text = text
	d.content.Children = d.content.Children[:2]
	if text != "" {
		d.content.Children = append(d.content.Children, d.errorLabel)
	}
}

// reload prefills every field the user has not changed from the adapter's
// defaults for the current request.
func (d *debugConfigDialog) reload() {
	request := ""
	if d.touched[d.request] {
		request = d.request.ActiveID()
	}
	settings := dap.Adapter(d.a.Settings.Debug.Adapters[d.adapter])
	form, err := dap.NewLaunchForm(d.folder, d.source, d.adapter, settings, request)
	d.dropdownLabel(d.adapterMenu, d.labels[d.adapter])
	d.loaded = err == nil
	if err != nil {
		d.setError(err.Error())
		if d.request.ActiveID() == "" {
			d.request.SetActive("launch")
		}
		d.setRows(d.commonRows)
		return
	}
	d.form = form
	d.setError("")
	d.request.SetActive(form.Request)
	d.prefilling = true
	for in, value := range map[*widgets.InputWidget]string{
		d.name: form.Name, d.program: form.Program, d.args: form.Args, d.cwd: form.Cwd, d.env: form.Env,
		d.processID: form.ProcessID, d.host: form.Host, d.port: form.Port,
	} {
		if !d.touched[in] {
			in.SetText(value)
		}
	}
	d.prefilling = false
	if !d.touched[d.stopOnEntry] {
		d.stopOnEntry.Config.Checked = form.StopOnEntry
	}
	if form.Request == "launch" {
		d.setConsoleOptions(form)
	}
	rows := append([]widgets.Widget{}, d.commonRows...)
	if form.Request == "launch" {
		rows = append(rows, d.launchRows...)
	} else {
		rows = append(rows, d.attachRows...)
	}
	d.setRows(rows)
}

func (d *debugConfigDialog) setRows(rows []widgets.Widget) {
	d.fields.Children = rows
	if d.view != nil {
		d.view.RebuildFocus()
	}
}

func (d *debugConfigDialog) setConsoleOptions(form dap.LaunchForm) {
	selected := consoleID(form.Console)
	if d.touched[d.console] {
		selected = d.consoleValue
	}
	options := form.ConsoleOptions()
	entries := make([]widgets.MenuEntry, len(options))
	found := false
	for i, option := range options {
		entries[i] = widgets.MenuEntry{Label: consoleLabel(option), Command: consoleID(option)}
		found = found || entries[i].Command == selected
	}
	if !found {
		selected = consoleDefaultID
	}
	d.console.Config.Entries = entries
	d.setConsole(selected)
}

func consoleID(value string) string {
	if value == dap.ConsoleDefault {
		return consoleDefaultID
	}
	return value
}

func consoleLabel(value string) string {
	switch value {
	case dap.ConsoleDefault:
		return i18n.Text("debug.consoleDefault")
	case dap.ConsoleInternal:
		return i18n.Text("debug.consoleInternal")
	case dap.ConsoleIntegrated:
		return i18n.Text("debug.consoleIntegrated")
	case dap.ConsoleExternal:
		return i18n.Text("debug.consoleExternal")
	}
	return value
}

func (d *debugConfigDialog) create() {
	if !d.loaded {
		return
	}
	f := d.form
	f.Name, f.Program, f.Args, f.Cwd, f.Env = d.name.Text(), d.program.Text(), d.args.Text(), d.cwd.Text(), d.env.Text()
	f.ProcessID, f.Host, f.Port = d.processID.Text(), d.host.Text(), d.port.Text()
	f.StopOnEntry = d.stopOnEntry.Config.Checked
	f.ArgsEdited, f.EnvEdited = d.touched[d.args], d.touched[d.env]
	f.Console = d.consoleValue
	if f.Console == consoleDefaultID {
		f.Console = dap.ConsoleDefault
	}
	configs, err := f.Configurations()
	if err != nil {
		d.setError(err.Error())
		return
	}
	path, err := dap.WriteLaunchFile(d.folder, configs)
	if err != nil {
		d.setError(err.Error())
		return
	}
	d.a.DismissDialog()
	d.a.openDebugConfiguration(path)
}
