# /// script
# dependencies = [
#   "font-source-sans-pro==0.0.1",
#   "reportlab==4.5.1",
#   "svglib==1.5.1",
# ]
# ///

import json
from collections import defaultdict
from pathlib import Path

import font_source_sans_pro
from reportlab.graphics import renderPDF
from reportlab.lib.pagesizes import landscape, letter
from reportlab.pdfbase import pdfmetrics
from reportlab.pdfbase.ttfonts import TTFont
from reportlab.pdfgen.canvas import Canvas
from svglib.svglib import svg2rlg

ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / "docs-web/public/keyboard-shortcuts.pdf"
SITE = "tttedit.dev"

OMITTED_MENUS = {"menu.file", "menu.edit", "menu.selection", "menu.view", "menu.options"}

COLUMNS = [
    {
        "General": [
            ("command.palette", "Open command palette"),
            ("view.keybindings", "Edit keyboard shortcuts"),
            ("settings.openUI", "Open settings"),
            ("editor.quit", "Quit TTT"),
        ],
        "Files and tabs": [
            ("file.quickOpen", "Quick open file"),
            ("file.new", "New file"),
            ("workspace.openFolder", "Open folder"),
            ("file.save", "Save"),
            ("file.saveAs", "Save as"),
            ("tab.prev tab.next", "Previous / next tab"),
            ("tab.pin", "Pin or unpin tab"),
            ("tab.close", "Close tab"),
        ],
        "Basic editing": [
            ("editor.undo", "Undo"),
            ("editor.redo", "Redo"),
            ("editor.cut", "Cut"),
            ("editor.copy", "Copy"),
            ("editor.paste", "Paste"),
            ("editor.deleteWordLeft", "Delete word to the left"),
            ("editor.deleteWordRight", "Delete word to the right"),
            ("editor.toggleComment", "Toggle line comment"),
            ("editor.insertLineBelow", "Insert line below"),
            ("editor.moveLineUp editor.moveLineDown", "Move line up / down"),
            ("editor.deleteLine", "Delete line"),
            ("editor.joinLines", "Join lines"),
            ("editor.sortLinesAsc", "Sort lines in ascending order"),
        ],
        "Search and replace": [
            ("search.find", "Find"),
            ("search.replace", "Find and replace"),
            ("search.findNext search.findPrev", "Next / previous match"),
            ("sidebar.search", "Search in files"),
            ("sidebar.searchReplace", "Replace in files"),
        ],
    },
    {
        "Navigation": [
            ("editor.goToLine", "Go to line"),
            ("editor.goToMatchingBracket", "Go to matching bracket"),
            ("editor.moveWordLeft editor.moveWordRight", "Move one word left / right"),
            ("editor.goToLineStart editor.goToLineEnd", "Go to start / end of line"),
            ("editor.goToFileStart editor.goToFileEnd", "Go to start / end of file"),
            ("view.scrollLineUp view.scrollLineDown", "Scroll one row up / down"),
        ],
        "Selection": [
            ("editor.selectAll", "Select all"),
            ("editor.selectWordLeft editor.selectWordRight", "Select one word left / right"),
            ("editor.selectToLineStart editor.selectToLineEnd", "Select to start / end of line"),
            ("editor.selectToFileStart editor.selectToFileEnd", "Select to start / end of file"),
        ],
        "Multiple cursors": [
            ("multicursor.selectNext", "Select next occurrence"),
            ("multicursor.selectAll", "Select all occurrences"),
            ("multicursor.undoCursor", "Undo last cursor addition"),
            ("multicursor.addCursorAbove multicursor.addCursorBelow", "Add cursor above / below"),
            ("editor.selectCharLeft editor.selectCharRight", "Select left / right at each cursor"),
            ("editor.splitSelectionToLines", "Add cursor to each selected line"),
            ("Alt+Click", "Add cursor at pointer"),
            ("Esc", "Return to one cursor"),
        ],
        "Code folding": [
            ("fold.toggle", "Toggle fold at cursor"),
            ("fold.collapseAll", "Fold all"),
            ("fold.expandAll", "Unfold all"),
        ],
        "Focus and editor groups": [
            ("focus.nextGroup", "Focus next pane"),
            ("focus.prevGroup", "Focus previous pane"),
            ("focus.editorLeft focus.editorRight", "Focus group to the left / right"),
            ("focus.editorUp focus.editorDown", "Focus group above / below"),
        ],
        "View and panels": [
            ("sidebar.toggle", "Toggle sidebar"),
            ("sidebar.focus", "Focus sidebar"),
            ("sidebar.explorer", "Show file explorer"),
            ("sidebar.changes", "Show changes"),
            ("panel.toggle", "Toggle bottom panel"),
        ],
    },
    {
        "Language tools": [
            ("editor.autocomplete", "Show completions"),
            ("editor.hover", "Show hover information"),
            ("editor.codeActions", "Show code actions"),
            ("editor.rename", "Rename symbol"),
            ("editor.goToDefinition", "Go to definition"),
            ("editor.goToImplementation", "Go to implementation"),
            ("editor.goToTypeDefinition", "Go to type definition"),
            ("editor.findReferences", "Find references"),
        ],
        "Formatting and fixes": [
            ("editor.formatDocument", "Format document with LSP"),
            ("editor.formatExternal", "Run external formatter"),
            ("editor.formatSelection", "Format selection"),
            ("editor.organizeImports", "Organize imports"),
            ("editor.fixAll", "Apply all fixes"),
        ],
        "Debugging": [
            ("debug.startOrContinue", "Start or continue debugging"),
            ("debug.stop", "Stop debugging"),
            ("debug.stepOver", "Step over"),
            ("debug.stepIn", "Step into"),
            ("debug.stepOut", "Step out"),
        ],
        "Integrated terminal": [
            ("terminal.toggle", "Toggle terminal"),
            ("terminal.fullscreen", "Toggle full screen"),
            ("terminal.new", "New terminal tab"),
            ("terminal.sendNextKey", "Send next modified key to shell"),
            ("terminal.toggleShortcutForwarding", "Toggle shortcut forwarding"),
        ],
        "Menu bar": [
            ("menubar.toggle", "Show or hide menu bar"),
            ("menu.help", "Help menu"),
        ],
    },
]

WIDTH, HEIGHT = landscape(letter)
MARGIN = 20
GUTTER = 22
COLUMN = (WIDTH - 2 * MARGIN - 2 * GUTTER) / 3
KEY_WIDTH = 98
ROW = 13
HEADING = 19
GAP = 11
INK = "#152739"
BLUE = "#1E6097"
KEY_NAMES = {"delete": "Del", "up": "↑", "down": "↓", "left": "←", "right": "→"}


def display_key(key):
    return " ".join(
        "+".join(KEY_NAMES.get(part, part.capitalize()) for part in step.split("+"))
        for step in key.split()
    )


def shortcut_label(keys, commands):
    bindings = [keys.pop(cmd) for cmd in commands.split()]
    if len(bindings) == 2 and all(len(pair) == 1 for pair in bindings):
        first, second = (pair[0] for pair in bindings)
        for separator in (" ", "+"):
            prefix, _, last = second.rpartition(separator)
            if prefix and last not in (",", ".") and first.rpartition(separator)[0] == prefix:
                return f"{first} / {last}"
    return " / ".join(" or ".join(choices) for choices in bindings)


def shortcuts():
    keys = defaultdict(list)
    for binding in json.loads((ROOT / "config/keybindings.json").read_text()):
        if binding["command"] not in OMITTED_MENUS:
            keys[binding["command"]].append(display_key(binding["key"]))

    # These gestures are built into the editor, outside the keybinding map.
    keys["Alt+Click"] = ["Alt+Click"]
    keys["Esc"] = ["Esc"]
    labels = {}
    for column in COLUMNS:
        for rows in column.values():
            for commands, _ in rows:
                labels[commands] = shortcut_label(keys, commands)
    if keys:
        raise ValueError(f"Unassigned shortcuts: {', '.join(keys)}")
    return labels


def text(pdf, x, y, value, font, size, width, color=INK):
    if pdfmetrics.stringWidth(value, font, size) > width:
        raise ValueError(f"Text too wide: {value}")
    pdf.setFillColor(color)
    pdf.setFont(font, size)
    pdf.drawString(x, y, value)


def command_symbol(pdf, x, y):
    # Source Sans Pro lacks ⌘. Draw the four loops without relying on a system font.
    pdf.saveState()
    pdf.translate(x + 4, y + 4)
    pdf.setStrokeColor(BLUE)
    pdf.setLineWidth(0.85)
    for _ in range(4):
        pdf.line(-2.5, 1.25, 2.5, 1.25)
        pdf.arc(1.25, 1.25, 3.75, 3.75, startAng=-90, extent=270)
        pdf.rotate(90)
    pdf.restoreState()


def masthead(pdf):
    logo = svg2rlg(str(ROOT / "docs-web/src/assets/logo.svg"))
    logo.scale(40 / logo.width, 40 / logo.height)
    top = HEIGHT - MARGIN
    renderPDF.draw(logo, pdf, MARGIN, top - 41)
    x = MARGIN + 49
    text(pdf, x, top - 16, "TTT Editor", "Bold", 22, COLUMN - 49)
    text(pdf, x, top - 31, "Keyboard Shortcuts", "Regular", 14, COLUMN - 49)
    text(pdf, x, top - 45, SITE, "Semibold", 10, COLUMN - 49, BLUE)
    pdf.linkURL(f"https://{SITE}", (MARGIN, top - 48, x + 115, top))


def section(pdf, x, y, title, rows, labels):
    text(pdf, x, y - 10, title, "Bold", 12, COLUMN, BLUE)
    pdf.setStrokeColor("#81A5C2")
    pdf.setLineWidth(0.6)
    pdf.line(x, y - 14, x + COLUMN, y - 14)
    y -= HEADING
    for i, (commands, description) in enumerate(rows):
        if i % 2 == 0:
            pdf.setFillColor("#EFF3F6")
            pdf.rect(x, y - ROW, COLUMN, ROW, fill=1, stroke=0)
        text(pdf, x + 4, y - 9.5, labels[commands], "Semibold", 9, KEY_WIDTH - 7)
        text(pdf, x + KEY_WIDTH, y - 9.5, description, "Regular", 9, COLUMN - KEY_WIDTH - 3)
        y -= ROW
    return y


def main():
    labels = shortcuts()
    for weight in ("Regular", "Semibold", "Bold"):
        path = Path(font_source_sans_pro.font_directory) / f"SourceSansPro-{weight}.ttf"
        pdfmetrics.registerFont(TTFont(weight, str(path)))

    pdf = Canvas(str(OUTPUT), pagesize=(WIDTH, HEIGHT), invariant=1)
    pdf.setTitle("Keyboard Shortcuts")
    pdf.setAuthor("TTT Editor")
    pdf.setCreator("make shortcuts")
    pdf.setSubject("Default keyboard shortcuts for the TTT terminal text editor")
    masthead(pdf)
    for index, column in enumerate(COLUMNS):
        x = MARGIN + index * (COLUMN + GUTTER)
        y = HEIGHT - MARGIN - (62 if index == 0 else 0)
        for title, rows in column.items():
            y = section(pdf, x, y, title, rows, labels)
            if y < MARGIN:
                raise ValueError(f"Column overflow at {title}")
            y -= GAP
    if y < MARGIN + 90:
        raise ValueError("No space for shortcut notes")
    first, second = labels["file.quickOpen"].split()
    example = f"For {first} {second}, press {first}, release both keys, then press {second}."
    text(pdf, x, MARGIN + 80, "Two-step shortcuts", "Bold", 10, COLUMN, BLUE)
    text(pdf, x, MARGIN + 66, example, "Regular", 9, COLUMN)
    command_symbol(pdf, x, MARGIN + 37)
    text(pdf, x + 12, MARGIN + 38, "Use Cmd instead of Ctrl on macOS", "Bold", 10, COLUMN - 12, BLUE)
    text(pdf, x, MARGIN + 23, "In Settings → General → Keyboard, set Shortcut modifier", "Regular", 9, COLUMN)
    text(pdf, x, MARGIN + 10, "to Super (Cmd). Your terminal must forward Cmd shortcuts.", "Regular", 9, COLUMN)
    pdf.linkURL(f"https://{SITE}/guides/macos-command-key/", (x, MARGIN, x + COLUMN, MARGIN + 49))
    pdf.save()
    print(OUTPUT.relative_to(ROOT))


if __name__ == "__main__":
    main()
