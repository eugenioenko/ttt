package fileicons

import "strings"

var (
	defaultDir     = Icon{Glyph: "\ue5ff", Color: ColorDefault}
	defaultDirOpen = Icon{Glyph: "\ue5fe", Color: ColorDefault}
)

var byDirname = map[string]Icon{
	".git":         {Glyph: "\ue5fb", Color: ColorRed},
	".github":      {Glyph: "\ue5fd", Color: ColorDefault},
	"node_modules": {Glyph: "\ue5fa", Color: ColorGreen},
	".config":      {Glyph: "\ue5fc", Color: ColorBlue},
	".idea":        {Glyph: "\ue5fc", Color: ColorBlue},
	".vscode":      {Glyph: "\ue5fc", Color: ColorBlue},
	"config":       {Glyph: "\ue5fc", Color: ColorBlue},
	"configs":      {Glyph: "\ue5fc", Color: ColorBlue},
	"doc":          {Glyph: "\U000f0c82", Color: ColorBlue},
	"docs":         {Glyph: "\U000f0c82", Color: ColorBlue},
	"assets":       {Glyph: "\U000f024f", Color: ColorMagenta},
	"images":       {Glyph: "\U000f024f", Color: ColorMagenta},
	"img":          {Glyph: "\U000f024f", Color: ColorMagenta},
	"media":        {Glyph: "\U000f024f", Color: ColorMagenta},
	"public":       {Glyph: "\U000f024f", Color: ColorMagenta},
	"static":       {Glyph: "\U000f024f", Color: ColorMagenta},
	"bin":          {Glyph: "\U000f107f", Color: ColorYellow},
	"scripts":      {Glyph: "\U000f107f", Color: ColorYellow},
	"tools":        {Glyph: "\U000f107f", Color: ColorYellow},
	"build":        {Glyph: "\U000f06eb", Color: ColorYellow},
	"dist":         {Glyph: "\U000f06eb", Color: ColorYellow},
	"out":          {Glyph: "\U000f06eb", Color: ColorYellow},
	"target":       {Glyph: "\U000f06eb", Color: ColorYellow},
	"data":         {Glyph: "\U000f12e3", Color: ColorGreen},
	"datasets":     {Glyph: "\U000f12e3", Color: ColorGreen},
	"lib":          {Glyph: "\U000f0253", Color: ColorCyan},
	"libs":         {Glyph: "\U000f0253", Color: ColorCyan},
	"packages":     {Glyph: "\U000f0253", Color: ColorCyan},
	"vendor":       {Glyph: "\U000f0253", Color: ColorCyan},
	".ssh":         {Glyph: "\U000f08ac", Color: ColorRed},
	"secrets":      {Glyph: "\U000f08ac", Color: ColorRed},
	"spec":         {Glyph: "\U000f0968", Color: ColorGreen},
	"test":         {Glyph: "\U000f0968", Color: ColorGreen},
	"tests":        {Glyph: "\U000f0968", Color: ColorGreen},
	"__tests__":    {Glyph: "\U000f0968", Color: ColorGreen},
}

// ForDir takes a base name. A known name has one glyph for both states; any
// other directory gets the plain folder, drawn open when expanded.
func ForDir(name string, open bool) Icon {
	if icon, ok := byDirname[strings.ToLower(name)]; ok {
		return icon
	}
	if open {
		return defaultDirOpen
	}
	return defaultDir
}
