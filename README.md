# TTT Editor: Terminal Text Tool

The IDE that lives in your terminal. A TUI that feels like GUI. A real alternative to VS Code, Zed, and Sublime that happens to run in your terminal. Single Go binary, zero config.

![TTT Demo](docs-web/public/demo/demo2.webp)

Full documentation lives in [`docs-web/src/content/docs/`](docs-web/src/content/docs/) (published at [tttedit.dev](https://tttedit.dev)).

## Installation

### Optional dependencies

Basic editing works without these tools.

- [Git](https://git-scm.com/): enables source control features
- [ripgrep](https://github.com/BurntSushi/ripgrep) (`rg`): enables workspace search

### Quick Install MacOS (brew)
```sh
brew tap eugenioenko/ttt
brew trust eugenioenko/ttt
brew install ttt
```

### Quick Install Linux, macOS, FreeBSD, & Android (Termux)
```sh
curl -sSfL https://raw.githubusercontent.com/eugenioenko/ttt/main/install.sh | sh
```

The script downloads the latest release binary for your OS/architecture and installs it to `~/.local/bin` on Linux, `/usr/local/bin` on macOS and FreeBSD, or `$PREFIX/bin` in Android Termux (arm64). To install elsewhere:

```sh
curl -sSfL https://raw.githubusercontent.com/eugenioenko/ttt/main/install.sh | INSTALL_DIR="$HOME/bin" sh
```

Set `INSTALL_DIR` on `sh` so the installer receives it.

[TermuxVoid](https://github.com/termuxvoid/ttt-termux) also provides Android builds for ARM64, ARM, x86_64 and i686.

### Debian and Ubuntu (APT)

Debian and Ubuntu users on `amd64` or `arm64` can install ttt from the [official signed APT repository](https://github.com/eugenioenko/apt-ttt). It builds packages from verified release binaries, and APT handles subsequent updates.

Follow the [repository setup instructions](https://github.com/eugenioenko/apt-ttt#installation) to add its signing key and APT source. Then install ttt:

```sh
sudo apt update
sudo apt install ttt
```

Update it through the usual `sudo apt update && sudo apt upgrade`. If you previously used the shell installer, check `command -v ttt`: a copy in `~/.local/bin` or `/usr/local/bin` may take precedence over the APT-managed `/usr/bin/ttt`.

### Arch Linux (AUR)

[`ttt-bin`](https://aur.archlinux.org/packages/ttt-bin) installs the prebuilt release binary:

```sh
yay -S ttt-bin
```

Or build from source with [`ttt`](https://aur.archlinux.org/packages/ttt):

```sh
yay -S ttt
```

### NixOS

Available in [nixpkgs](https://github.com/NixOS/nixpkgs):
```nix
environment.systemPackages = [ pkgs.ttt ];
```

Or install directly from the repo flake (tracks the development branch):
```sh
nix run github:eugenioenko/ttt
```

### Quick Install Windows (scoop)
```sh
scoop install ttt
```

### Go Install

Requires [Go](https://go.dev/) 1.26 or newer:

```sh
go install github.com/eugenioenko/ttt/v2/cmd/ttt@latest
```

This installs the `ttt` binary to your `$GOPATH/bin` (or `$HOME/go/bin` by default). Make sure that directory is in your `PATH`.

> [!NOTE]
> If you installed ttt with `go install` before v2.1.0, run the command above once to switch to v2 updates.

### Download Binary

Pre-built binaries for Linux, macOS, FreeBSD, Android (arm64), and Windows are available on the [Releases](https://github.com/eugenioenko/ttt/releases) page. Windows downloads include `ttt-windows-amd64.exe` for Intel/AMD PCs and `ttt-windows-arm64.exe` for ARM PCs. Download the one for your platform, make it executable, and put it in your `PATH`.

### From Source

> **Note:** Building from source compiles the latest development code, which may include work-in-progress features and could be less stable than official releases.

```sh
git clone https://github.com/eugenioenko/ttt.git
cd ttt
make build
```

This produces an optimized binary at `bin/ttt`. Add it to your `PATH` or copy it somewhere convenient:

```sh
cp bin/ttt ~/.local/bin/
```

### Herdr

TTT is available as a [Herdr](https://herdr.dev) plugin, so you can open it as a pane inside your Herdr terminal workspace.

```sh
herdr plugin install eugenioenko/ttt/herdr-plugin
```

Once installed, bind it to a key (e.g. `Ctrl+b e`) to launch TTT in the active worktree with a single keystroke. See the [Herdr plugin README](herdr-plugin/README.md) for setup and configuration details.

## Feature Overview

Run `ttt` to open the current folder or `ttt path/to/file` to edit a file. The [Quick Start](docs-web/src/content/docs/getting-started/quick-start.md) covers navigation, editing, and tabs.

| Feature | Description |
| --- | --- |
| [Editor](docs-web/src/content/docs/guides/editor.md) | Use syntax highlighting, multiple cursors, code folding, and split panes. |
| Navigation history | Use `Alt+Left` and `Alt+Right` to go back and forward across files and splits. |
| [Workspaces](docs-web/src/content/docs/guides/workspaces.md#multi-folder-workspaces) | Open several project folders together and save them as a workspace. |
| [File Explorer](docs-web/src/content/docs/guides/workspaces.md#file-explorer) | Browse, filter, and manage files from the sidebar. |
| [Search](docs-web/src/content/docs/guides/search.md) | Find and replace text across files with regex and file filters. |
| [Command Palette](docs-web/src/content/docs/getting-started/quick-start.md#command-palette) | Press `Ctrl+P` to find and run commands by name. |
| [Git Integration](docs-web/src/content/docs/guides/git.md) | Edit files in diff view, stage changes, resolve conflicts, and review GitHub pull requests. |
| [Integrated Terminal](docs-web/src/content/docs/guides/terminal.md) | Run shells in the bottom panel or in tabs alongside your code. |
| [Language Support (LSP)](docs-web/src/content/docs/guides/lsp.md) | Get completions and diagnostics, jump to definitions, and rename symbols. |
| [Debugger (DAP)](docs-web/src/content/docs/guides/debugging.md) | Set breakpoints, step through code, and inspect variables. Save debug targets in [`launch.json`](docs-web/src/content/docs/reference/launch.md). |
| [Markdown Preview](docs-web/src/content/docs/guides/editor.md#markdown-preview) | Preview unsaved edits and switch back without losing your place. |
| [Themes](docs-web/src/content/docs/guides/themes.md) | Preview built-in themes or create your own color scheme. |
| [Plugins](docs-web/src/content/docs/guides/plugins.md) | Install community plugins or [write your own](docs-web/src/content/docs/guides/plugin-authoring.md) in Lua or TypeScript. |
| [Keybindings](docs-web/src/content/docs/guides/keybindings.md) | Press `Ctrl+K Y` to customize shortcuts and multi-key chords. |

## Configuration

Open **View → Settings** (`Ctrl+K ,`) or edit `~/.config/ttt/settings.json`. If `XDG_CONFIG_HOME` is an absolute path and `$XDG_CONFIG_HOME/ttt` exists, ttt uses that directory instead, and `TTT_CONFIG_DIR` overrides both; the [settings reference](docs-web/src/content/docs/reference/settings.md#config-directory) has the full order. Use **View → Language Tools** to configure language servers, formatters, and debug adapters.

[Settings reference](docs-web/src/content/docs/reference/settings.md) · [Default keybindings](docs-web/src/content/docs/reference/keybindings.md) · [Printable shortcuts (PDF)](docs-web/public/keyboard-shortcuts.pdf)

## Contributing

[Report a bug or request a feature](https://github.com/eugenioenko/ttt/issues). To work on TTT, start with the [contributing guide](CONTRIBUTING.md) and [architecture overview](ARCHITECTURE.md).

## Contributors & Acknowledgments

TTT is better because of the people who took the time to try it, report bugs, request features, and contribute code. Thank you. This project grows because of you. 🙏

<p>
  <a href="https://github.com/eugenioenko"><img src="https://avatars.githubusercontent.com/u/17834212?v=4&amp;s=96" width="48" height="48" alt="@eugenioenko" title="@eugenioenko" /></a>
  <a href="https://github.com/arimxyer"><img src="https://avatars.githubusercontent.com/u/37885347?v=4&amp;s=96" width="48" height="48" alt="@arimxyer" title="@arimxyer" /></a>
  <a href="https://github.com/SimonOcampo1"><img src="https://avatars.githubusercontent.com/u/124914405?v=4&amp;s=96" width="48" height="48" alt="@SimonOcampo1" title="@SimonOcampo1" /></a>
  <a href="https://github.com/tenox7"><img src="https://avatars.githubusercontent.com/u/8151602?v=4&amp;s=96" width="48" height="48" alt="@tenox7" title="@tenox7" /></a>
  <a href="https://github.com/pirate-boop"><img src="https://avatars.githubusercontent.com/u/241358583?v=4&amp;s=96" width="48" height="48" alt="@pirate-boop" title="@pirate-boop" /></a>
  <a href="https://github.com/bet4it"><img src="https://avatars.githubusercontent.com/u/16643669?v=4&amp;s=96" width="48" height="48" alt="@bet4it" title="@bet4it" /></a>
  <a href="https://github.com/Detoy"><img src="https://avatars.githubusercontent.com/u/5773665?v=4&amp;s=96" width="48" height="48" alt="@Detoy" title="@Detoy" /></a>
  <a href="https://github.com/DBinK"><img src="https://avatars.githubusercontent.com/u/21201676?v=4&amp;s=96" width="48" height="48" alt="@DBinK" title="@DBinK" /></a>
  <a href="https://github.com/risixdzn"><img src="https://avatars.githubusercontent.com/u/102877738?v=4&amp;s=96" width="48" height="48" alt="@risixdzn" title="@risixdzn" /></a>
  <a href="https://github.com/LetMeSleep8h"><img src="https://avatars.githubusercontent.com/u/183817470?v=4&amp;s=96" width="48" height="48" alt="@LetMeSleep8h" title="@LetMeSleep8h" /></a>
  <a href="https://github.com/austinm911"><img src="https://avatars.githubusercontent.com/u/31991302?v=4&amp;s=96" width="48" height="48" alt="@austinm911" title="@austinm911" /></a>
  <a href="https://github.com/sjdonado"><img src="https://avatars.githubusercontent.com/u/27580836?v=4&amp;s=96" width="48" height="48" alt="@sjdonado" title="@sjdonado" /></a>
  <a href="https://github.com/mshafir"><img src="https://avatars.githubusercontent.com/u/1139669?v=4&amp;s=96" width="48" height="48" alt="@mshafir" title="@mshafir" /></a>
  <a href="https://github.com/w3lld1"><img src="https://avatars.githubusercontent.com/u/42353747?v=4&amp;s=96" width="48" height="48" alt="@w3lld1" title="@w3lld1" /></a>
  <a href="https://github.com/omar3903"><img src="https://avatars.githubusercontent.com/u/22183080?v=4&amp;s=96" width="48" height="48" alt="@omar3903" title="@omar3903" /></a>
  <a href="https://github.com/RhenCloud"><img src="https://avatars.githubusercontent.com/u/111980217?v=4&amp;s=96" width="48" height="48" alt="@RhenCloud" title="@RhenCloud" /></a>
  <a href="https://github.com/RonanCodes"><img src="https://avatars.githubusercontent.com/u/6930753?v=4&amp;s=96" width="48" height="48" alt="@RonanCodes" title="@RonanCodes" /></a>
  <a href="https://github.com/choephix"><img src="https://avatars.githubusercontent.com/u/962412?v=4&amp;s=96" width="48" height="48" alt="@choephix" title="@choephix" /></a>
  <a href="https://github.com/O1sumitkumar"><img src="https://avatars.githubusercontent.com/u/109774891?v=4&amp;s=96" width="48" height="48" alt="@O1sumitkumar" title="@O1sumitkumar" /></a>
  <a href="https://github.com/vikas-0"><img src="https://avatars.githubusercontent.com/u/15345994?v=4&amp;s=96" width="48" height="48" alt="@vikas-0" title="@vikas-0" /></a>
  <a href="https://github.com/YodHeVauHe"><img src="https://avatars.githubusercontent.com/u/43342618?v=4&amp;s=96" width="48" height="48" alt="@YodHeVauHe" title="@YodHeVauHe" /></a>
  <a href="https://github.com/anyingiit"><img src="https://avatars.githubusercontent.com/u/49945850?v=4&amp;s=96" width="48" height="48" alt="@anyingiit" title="@anyingiit" /></a>
  <a href="https://github.com/Dominiquini"><img src="https://avatars.githubusercontent.com/u/1180808?v=4&amp;s=96" width="48" height="48" alt="@Dominiquini" title="@Dominiquini" /></a>
  <a href="https://github.com/jetpax"><img src="https://avatars.githubusercontent.com/u/6566148?v=4&amp;s=96" width="48" height="48" alt="@jetpax" title="@jetpax" /></a>
  <a href="https://github.com/egorse"><img src="https://avatars.githubusercontent.com/u/1152410?v=4&amp;s=96" width="48" height="48" alt="@egorse" title="@egorse" /></a>
  <a href="https://github.com/forthrin"><img src="https://avatars.githubusercontent.com/u/1167421?v=4&amp;s=96" width="48" height="48" alt="@forthrin" title="@forthrin" /></a>
  <a href="https://github.com/lozzo"><img src="https://avatars.githubusercontent.com/u/8793008?v=4&amp;s=96" width="48" height="48" alt="@lozzo" title="@lozzo" /></a>
  <a href="https://github.com/JohnWJ-co"><img src="https://avatars.githubusercontent.com/u/57254767?v=4&amp;s=96" width="48" height="48" alt="@JohnWJ-co" title="@JohnWJ-co" /></a>
  <a href="https://github.com/hassanabdulqayyum"><img src="https://avatars.githubusercontent.com/u/13608799?v=4&amp;s=96" width="48" height="48" alt="@hassanabdulqayyum" title="@hassanabdulqayyum" /></a>
  <a href="https://github.com/atreus44"><img src="https://avatars.githubusercontent.com/u/222225326?v=4&amp;s=96" width="48" height="48" alt="@atreus44" title="@atreus44" /></a>
  <a href="https://github.com/z-hunter"><img src="https://avatars.githubusercontent.com/u/3431923?v=4&amp;s=96" width="48" height="48" alt="@z-hunter" title="@z-hunter" /></a>
  <a href="https://github.com/LeTuR"><img src="https://avatars.githubusercontent.com/u/38325495?v=4&amp;s=96" width="48" height="48" alt="@LeTuR" title="@LeTuR" /></a>
  <a href="https://github.com/aaronsb"><img src="https://avatars.githubusercontent.com/u/2738471?v=4&amp;s=96" width="48" height="48" alt="@aaronsb" title="@aaronsb" /></a>
  <a href="https://github.com/rishubil"><img src="https://avatars.githubusercontent.com/u/382014?v=4&amp;s=96" width="48" height="48" alt="@rishubil" title="@rishubil" /></a>
  <a href="https://github.com/leandrocm86"><img src="https://avatars.githubusercontent.com/u/30850489?v=4&amp;s=96" width="48" height="48" alt="@leandrocm86" title="@leandrocm86" /></a>
  <a href="https://github.com/anderlli0053"><img src="https://avatars.githubusercontent.com/u/22171451?v=4&amp;s=96" width="48" height="48" alt="@anderlli0053" title="@anderlli0053" /></a>
  <a href="https://github.com/lecheel"><img src="https://avatars.githubusercontent.com/u/148137?v=4&amp;s=96" width="48" height="48" alt="@lecheel" title="@lecheel" /></a>
  <a href="https://github.com/michalekmatej"><img src="https://avatars.githubusercontent.com/u/42139665?v=4&amp;s=96" width="48" height="48" alt="@michalekmatej" title="@michalekmatej" /></a>
  <a href="https://github.com/micuit-cuit"><img src="https://avatars.githubusercontent.com/u/89157073?v=4&amp;s=96" width="48" height="48" alt="@micuit-cuit" title="@micuit-cuit" /></a>
  <a href="https://github.com/antonantal"><img src="https://avatars.githubusercontent.com/u/10272353?v=4&amp;s=96" width="48" height="48" alt="@antonantal" title="@antonantal" /></a>
  <a href="https://github.com/HarshRajSinghania"><img src="https://avatars.githubusercontent.com/u/40535627?v=4&amp;s=96" width="48" height="48" alt="@HarshRajSinghania" title="@HarshRajSinghania" /></a>
  <a href="https://github.com/xircon"><img src="https://avatars.githubusercontent.com/u/1316691?v=4&amp;s=96" width="48" height="48" alt="@xircon" title="@xircon" /></a>
  <a href="https://github.com/hazymoon22"><img src="https://avatars.githubusercontent.com/u/53938840?v=4&amp;s=96" width="48" height="48" alt="@hazymoon22" title="@hazymoon22" /></a>
  <a href="https://github.com/aahoughton"><img src="https://avatars.githubusercontent.com/u/502696?v=4&amp;s=96" width="48" height="48" alt="@aahoughton" title="@aahoughton" /></a>
  <a href="https://github.com/AnushreeKasturi"><img src="https://avatars.githubusercontent.com/u/219416439?v=4&amp;s=96" width="48" height="48" alt="@AnushreeKasturi" title="@AnushreeKasturi" /></a>
  <a href="https://github.com/EuanTop"><img src="https://avatars.githubusercontent.com/u/194128472?v=4&amp;s=96" width="48" height="48" alt="@EuanTop" title="@EuanTop" /></a>
  <a href="https://github.com/rafjaf"><img src="https://avatars.githubusercontent.com/u/2151998?v=4&amp;s=96" width="48" height="48" alt="@rafjaf" title="@rafjaf" /></a>
  <a href="https://github.com/sercanatalik"><img src="https://avatars.githubusercontent.com/u/6832079?v=4&amp;s=96" width="48" height="48" alt="@sercanatalik" title="@sercanatalik" /></a>
  <a href="https://github.com/jayhemnani9910"><img src="https://avatars.githubusercontent.com/u/193022578?v=4&amp;s=96" width="48" height="48" alt="@jayhemnani9910" title="@jayhemnani9910" /></a>
  <a href="https://github.com/kooler"><img src="https://avatars.githubusercontent.com/u/714009?v=4&amp;s=96" width="48" height="48" alt="@kooler" title="@kooler" /></a>
  <a href="https://github.com/cestercian"><img src="https://avatars.githubusercontent.com/u/183791452?v=4&amp;s=96" width="48" height="48" alt="@cestercian" title="@cestercian" /></a>
  <a href="https://github.com/ibraah007"><img src="https://avatars.githubusercontent.com/u/229618553?v=4&amp;s=96" width="48" height="48" alt="@ibraah007" title="@ibraah007" /></a>
  <a href="https://github.com/gondsman"><img src="https://avatars.githubusercontent.com/u/45125414?v=4&amp;s=96" width="48" height="48" alt="@gondsman" title="@gondsman" /></a>
  <a href="https://github.com/Yami066"><img src="https://avatars.githubusercontent.com/u/124346195?v=4&amp;s=96" width="48" height="48" alt="@Yami066" title="@Yami066" /></a>
  <a href="https://github.com/KeuqS"><img src="https://avatars.githubusercontent.com/u/50778230?v=4&amp;s=96" width="48" height="48" alt="@KeuqS" title="@KeuqS" /></a>
  <a href="https://github.com/wzd8888"><img src="https://avatars.githubusercontent.com/u/324454403?v=4&amp;s=96" width="48" height="48" alt="@wzd8888" title="@wzd8888" /></a>
  <a href="https://github.com/MattOrmianek"><img src="https://avatars.githubusercontent.com/u/16574489?v=4&amp;s=96" width="48" height="48" alt="@MattOrmianek" title="@MattOrmianek" /></a>
  <a href="https://github.com/mahirhir"><img src="https://avatars.githubusercontent.com/u/246701683?v=4&amp;s=96" width="48" height="48" alt="@mahirhir" title="@mahirhir" /></a>
  <a href="https://github.com/vincentmathis"><img src="https://avatars.githubusercontent.com/u/33002126?v=4&amp;s=96" width="48" height="48" alt="@vincentmathis" title="@vincentmathis" /></a>
  <a href="https://github.com/danielmrdev"><img src="https://avatars.githubusercontent.com/u/17232506?v=4&amp;s=96" width="48" height="48" alt="@danielmrdev" title="@danielmrdev" /></a>
  <a href="https://github.com/ulrichheringer"><img src="https://avatars.githubusercontent.com/u/79576174?v=4&amp;s=96" width="48" height="48" alt="@ulrichheringer" title="@ulrichheringer" /></a>
  <a href="https://github.com/adamsiwiec1"><img src="https://avatars.githubusercontent.com/u/73085927?v=4&amp;s=96" width="48" height="48" alt="@adamsiwiec1" title="@adamsiwiec1" /></a>
  <a href="https://github.com/aazminu"><img src="https://avatars.githubusercontent.com/u/203570326?v=4&amp;s=96" width="48" height="48" alt="@aazminu" title="@aazminu" /></a>
  <a href="https://github.com/Hrushikesh-ramilla"><img src="https://avatars.githubusercontent.com/u/184500519?v=4&amp;s=96" width="48" height="48" alt="@Hrushikesh-ramilla" title="@Hrushikesh-ramilla" /></a>
  <a href="https://github.com/mangeshraut712"><img src="https://avatars.githubusercontent.com/u/95149253?v=4&amp;s=96" width="48" height="48" alt="@mangeshraut712" title="@mangeshraut712" /></a>
  <a href="https://github.com/orshih6"><img src="https://avatars.githubusercontent.com/u/34618353?v=4&amp;s=96" width="48" height="48" alt="@orshih6" title="@orshih6" /></a>
  <a href="https://github.com/bfs2021"><img src="https://avatars.githubusercontent.com/u/101915083?v=4&amp;s=96" width="48" height="48" alt="@bfs2021" title="@bfs2021" /></a>
  <a href="https://github.com/dannyward630"><img src="https://avatars.githubusercontent.com/u/71604164?v=4&amp;s=96" width="48" height="48" alt="@dannyward630" title="@dannyward630" /></a>
  <a href="https://github.com/alytaphoenix"><img src="https://avatars.githubusercontent.com/u/62960711?v=4&amp;s=96" width="48" height="48" alt="@alytaphoenix" title="@alytaphoenix" /></a>
  <a href="https://github.com/montionugera"><img src="https://avatars.githubusercontent.com/u/5601426?v=4&amp;s=96" width="48" height="48" alt="@montionugera" title="@montionugera" /></a>
  <a href="https://github.com/peterheo"><img src="https://avatars.githubusercontent.com/u/104219687?v=4&amp;s=96" width="48" height="48" alt="@peterheo" title="@peterheo" /></a>
  <a href="https://github.com/webdevsamran"><img src="https://avatars.githubusercontent.com/u/121370806?v=4&amp;s=96" width="48" height="48" alt="@webdevsamran" title="@webdevsamran" /></a>
  <a href="https://github.com/premiuslol"><img src="https://avatars.githubusercontent.com/u/80600801?v=4&amp;s=96" width="48" height="48" alt="@premiuslol" title="@premiuslol" /></a>
  <a href="https://github.com/tyza66"><img src="https://avatars.githubusercontent.com/u/83948628?v=4&amp;s=96" width="48" height="48" alt="@tyza66" title="@tyza66" /></a>
  <a href="https://github.com/wangyusheng1985"><img src="https://avatars.githubusercontent.com/u/11242728?v=4&amp;s=96" width="48" height="48" alt="@wangyusheng1985" title="@wangyusheng1985" /></a>
  <a href="https://github.com/briandowns"><img src="https://avatars.githubusercontent.com/u/5714074?v=4&amp;s=96" width="48" height="48" alt="@briandowns" title="@briandowns" /></a>
  <a href="https://github.com/cristianchiriac"><img src="https://avatars.githubusercontent.com/u/80774326?v=4&amp;s=96" width="48" height="48" alt="@cristianchiriac" title="@cristianchiriac" /></a>
  <a href="https://github.com/motodriver"><img src="https://avatars.githubusercontent.com/u/39351936?v=4&amp;s=96" width="48" height="48" alt="@motodriver" title="@motodriver" /></a>
  <a href="https://github.com/bluzername"><img src="https://avatars.githubusercontent.com/u/12148037?v=4&amp;s=96" width="48" height="48" alt="@bluzername" title="@bluzername" /></a>
  <a href="https://github.com/huskyhao"><img src="https://avatars.githubusercontent.com/u/92284833?v=4&amp;s=96" width="48" height="48" alt="@huskyhao" title="@huskyhao" /></a>
  <a href="https://github.com/jay23606"><img src="https://avatars.githubusercontent.com/u/4602056?v=4&amp;s=96" width="48" height="48" alt="@jay23606" title="@jay23606" /></a>
  <a href="https://github.com/LuckTerence"><img src="https://avatars.githubusercontent.com/u/156219145?v=4&amp;s=96" width="48" height="48" alt="@LuckTerence" title="@LuckTerence" /></a>
  <a href="https://github.com/mike-ward"><img src="https://avatars.githubusercontent.com/u/567927?v=4&amp;s=96" width="48" height="48" alt="@mike-ward" title="@mike-ward" /></a>
  <a href="https://github.com/paoValle"><img src="https://avatars.githubusercontent.com/u/11146190?v=4&amp;s=96" width="48" height="48" alt="@paoValle" title="@paoValle" /></a>
  <a href="https://github.com/lien-hung"><img src="https://avatars.githubusercontent.com/u/147837573?v=4&amp;s=96" width="48" height="48" alt="@lien-hung" title="@lien-hung" /></a>
  <a href="https://github.com/Yuren0312"><img src="https://avatars.githubusercontent.com/u/168316868?v=4&amp;s=96" width="48" height="48" alt="@Yuren0312" title="@Yuren0312" /></a>
  <a href="https://github.com/philpax"><img src="https://avatars.githubusercontent.com/u/707827?v=4&amp;s=96" width="48" height="48" alt="@philpax" title="@philpax" /></a>
  <a href="https://github.com/samarthyadavv"><img src="https://avatars.githubusercontent.com/u/62054465?v=4&amp;s=96" width="48" height="48" alt="@samarthyadavv" title="@samarthyadavv" /></a>
  <a href="https://github.com/sduensin"><img src="https://avatars.githubusercontent.com/u/98645?v=4&amp;s=96" width="48" height="48" alt="@sduensin" title="@sduensin" /></a>
  <a href="https://github.com/Catalyze4"><img src="https://avatars.githubusercontent.com/u/194232798?v=4&amp;s=96" width="48" height="48" alt="@Catalyze4" title="@Catalyze4" /></a>
  <a href="https://github.com/Lzcwbcgs"><img src="https://avatars.githubusercontent.com/u/188435156?v=4&amp;s=96" width="48" height="48" alt="@Lzcwbcgs" title="@Lzcwbcgs" /></a>
  <a href="https://github.com/lab1207"><img src="https://avatars.githubusercontent.com/u/166456890?v=4&amp;s=96" width="48" height="48" alt="@lab1207" title="@lab1207" /></a>
  <a href="https://github.com/Nandaleio"><img src="https://avatars.githubusercontent.com/u/35730439?v=4&amp;s=96" width="48" height="48" alt="@Nandaleio" title="@Nandaleio" /></a>
  <a href="https://github.com/shu-chen-dot-ca"><img src="https://avatars.githubusercontent.com/u/338845574?v=4&amp;s=96" width="48" height="48" alt="@shu-chen-dot-ca" title="@shu-chen-dot-ca" /></a>
  <a href="https://github.com/costajohnt"><img src="https://avatars.githubusercontent.com/u/14304404?v=4&amp;s=96" width="48" height="48" alt="@costajohnt" title="@costajohnt" /></a>
  <a href="https://github.com/BrettKinny"><img src="https://avatars.githubusercontent.com/u/14231653?v=4&amp;s=96" width="48" height="48" alt="@BrettKinny" title="@BrettKinny" /></a>
  <a href="https://github.com/Araxeus"><img src="https://avatars.githubusercontent.com/u/78568641?v=4&amp;s=96" width="48" height="48" alt="@Araxeus" title="@Araxeus" /></a>
  <a href="https://github.com/Aaqibhafeezkhan"><img src="https://avatars.githubusercontent.com/u/292322256?v=4&amp;s=96" width="48" height="48" alt="@Aaqibhafeezkhan" title="@Aaqibhafeezkhan" /></a>
  <a href="https://github.com/Goldloli"><img src="https://avatars.githubusercontent.com/u/39011904?v=4&amp;s=96" width="48" height="48" alt="@Goldloli" title="@Goldloli" /></a>
  <a href="https://github.com/sunburst89757"><img src="https://avatars.githubusercontent.com/u/82217593?v=4&amp;s=96" width="48" height="48" alt="@sunburst89757" title="@sunburst89757" /></a>
  <a href="https://github.com/mahilsaily306-max"><img src="https://avatars.githubusercontent.com/u/223992708?v=4&amp;s=96" width="48" height="48" alt="@mahilsaily306-max" title="@mahilsaily306-max" /></a>
  <a href="https://github.com/Tyler-widd"><img src="https://avatars.githubusercontent.com/u/187319305?v=4&amp;s=96" width="48" height="48" alt="@Tyler-widd" title="@Tyler-widd" /></a>
  <a href="https://github.com/Seyamalam"><img src="https://avatars.githubusercontent.com/u/126227356?v=4&amp;s=96" width="48" height="48" alt="@Seyamalam" title="@Seyamalam" /></a>
  <a href="https://github.com/SteveGreenley"><img src="https://avatars.githubusercontent.com/u/46902?v=4&amp;s=96" width="48" height="48" alt="@SteveGreenley" title="@SteveGreenley" /></a>
  <a href="https://github.com/salmonumbrella"><img src="https://avatars.githubusercontent.com/u/182032677?v=4&amp;s=96" width="48" height="48" alt="@salmonumbrella" title="@salmonumbrella" /></a>
  <a href="https://github.com/starwish9527"><img src="https://avatars.githubusercontent.com/u/123040835?v=4&amp;s=96" width="48" height="48" alt="@starwish9527" title="@starwish9527" /></a>
  <a href="https://github.com/tridev-tej"><img src="https://avatars.githubusercontent.com/u/188414140?v=4&amp;s=96" width="48" height="48" alt="@tridev-tej" title="@tridev-tej" /></a>
  <a href="https://github.com/byterotom"><img src="https://avatars.githubusercontent.com/u/157611049?v=4&amp;s=96" width="48" height="48" alt="@byterotom" title="@byterotom" /></a>
  <a href="https://github.com/IG-ABHINAV"><img src="https://avatars.githubusercontent.com/u/127868165?v=4&amp;s=96" width="48" height="48" alt="@IG-ABHINAV" title="@IG-ABHINAV" /></a>
  <a href="https://github.com/Yasas-Sri"><img src="https://avatars.githubusercontent.com/u/164534752?v=4&amp;s=96" width="48" height="48" alt="@Yasas-Sri" title="@Yasas-Sri" /></a>
  <a href="https://github.com/bangbangsheshotmedown"><img src="https://avatars.githubusercontent.com/u/186377859?v=4&amp;s=96" width="48" height="48" alt="@bangbangsheshotmedown" title="@bangbangsheshotmedown" /></a>
  <a href="https://github.com/bardrop"><img src="https://avatars.githubusercontent.com/u/100354790?v=4&amp;s=96" width="48" height="48" alt="@bardrop" title="@bardrop" /></a>
  <a href="https://github.com/painbaba"><img src="https://avatars.githubusercontent.com/u/183747876?v=4&amp;s=96" width="48" height="48" alt="@painbaba" title="@painbaba" /></a>
  <a href="https://github.com/prime120"><img src="https://avatars.githubusercontent.com/u/194905345?v=4&amp;s=96" width="48" height="48" alt="@prime120" title="@prime120" /></a>
  <a href="https://github.com/qwist1233-cpu"><img src="https://avatars.githubusercontent.com/u/267938209?v=4&amp;s=96" width="48" height="48" alt="@qwist1233-cpu" title="@qwist1233-cpu" /></a>
  <a href="https://github.com/somaz94"><img src="https://avatars.githubusercontent.com/u/112675579?v=4&amp;s=96" width="48" height="48" alt="@somaz94" title="@somaz94" /></a>
  <a href="https://github.com/laozhej"><img src="https://avatars.githubusercontent.com/u/104217479?v=4&amp;s=96" width="48" height="48" alt="@laozhej" title="@laozhej" /></a>
  <a href="https://github.com/4fthawaiian"><img src="https://avatars.githubusercontent.com/u/1187264?v=4&amp;s=96" width="48" height="48" alt="@4fthawaiian" title="@4fthawaiian" /></a>
  <a href="https://github.com/SatriaBagusNurhadianto"><img src="https://avatars.githubusercontent.com/u/237350863?v=4&amp;s=96" width="48" height="48" alt="@SatriaBagusNurhadianto" title="@SatriaBagusNurhadianto" /></a>
  <a href="https://github.com/chiragjangiir"><img src="https://avatars.githubusercontent.com/u/184008125?v=4&amp;s=96" width="48" height="48" alt="@chiragjangiir" title="@chiragjangiir" /></a>
  <a href="https://github.com/iamcipherdev"><img src="https://avatars.githubusercontent.com/u/268238676?v=4&amp;s=96" width="48" height="48" alt="@iamcipherdev" title="@iamcipherdev" /></a>
  <a href="https://github.com/dchaudhari7177"><img src="https://avatars.githubusercontent.com/u/111210939?v=4&amp;s=96" width="48" height="48" alt="@dchaudhari7177" title="@dchaudhari7177" /></a>
  <a href="https://github.com/eduplessis"><img src="https://avatars.githubusercontent.com/u/398245?v=4&amp;s=96" width="48" height="48" alt="@eduplessis" title="@eduplessis" /></a>
  <a href="https://github.com/Fishason"><img src="https://avatars.githubusercontent.com/u/147747767?v=4&amp;s=96" width="48" height="48" alt="@Fishason" title="@Fishason" /></a>
  <a href="https://github.com/jilsnshah"><img src="https://avatars.githubusercontent.com/u/69414503?v=4&amp;s=96" width="48" height="48" alt="@jilsnshah" title="@jilsnshah" /></a>
  <a href="https://github.com/ManManavadaria"><img src="https://avatars.githubusercontent.com/u/110382576?v=4&amp;s=96" width="48" height="48" alt="@ManManavadaria" title="@ManManavadaria" /></a>
  <a href="https://github.com/mvanhorn"><img src="https://avatars.githubusercontent.com/u/455140?v=4&amp;s=96" width="48" height="48" alt="@mvanhorn" title="@mvanhorn" /></a>
  <a href="https://github.com/imeraj"><img src="https://avatars.githubusercontent.com/u/10063412?v=4&amp;s=96" width="48" height="48" alt="@imeraj" title="@imeraj" /></a>
  <a href="https://github.com/BiswasNehaa"><img src="https://avatars.githubusercontent.com/u/149717720?v=4&amp;s=96" width="48" height="48" alt="@BiswasNehaa" title="@BiswasNehaa" /></a>
  <a href="https://github.com/nikolas-sapa"><img src="https://avatars.githubusercontent.com/u/245706417?v=4&amp;s=96" width="48" height="48" alt="@nikolas-sapa" title="@nikolas-sapa" /></a>
  <a href="https://github.com/OBOneProtocol"><img src="https://avatars.githubusercontent.com/u/319176320?v=4&amp;s=96" width="48" height="48" alt="@OBOneProtocol" title="@OBOneProtocol" /></a>
  <a href="https://github.com/lewisl"><img src="https://avatars.githubusercontent.com/u/1149741?v=4&amp;s=96" width="48" height="48" alt="@lewisl" title="@lewisl" /></a>
  <a href="https://github.com/bedge"><img src="https://avatars.githubusercontent.com/u/499317?v=4&amp;s=96" width="48" height="48" alt="@bedge" title="@bedge" /></a>
  <a href="https://github.com/crycode-de"><img src="https://avatars.githubusercontent.com/u/24603271?v=4&amp;s=96" width="48" height="48" alt="@crycode-de" title="@crycode-de" /></a>
  <a href="https://github.com/zaaack"><img src="https://avatars.githubusercontent.com/u/5233940?v=4&amp;s=96" width="48" height="48" alt="@zaaack" title="@zaaack" /></a>
  <a href="https://github.com/KIC"><img src="https://avatars.githubusercontent.com/u/10957396?v=4&amp;s=96" width="48" height="48" alt="@KIC" title="@KIC" /></a>
  <a href="https://github.com/Omar-eng-sys"><img src="https://avatars.githubusercontent.com/u/138100611?v=4&amp;s=96" width="48" height="48" alt="@Omar-eng-sys" title="@Omar-eng-sys" /></a>
  <a href="https://github.com/RodBarnes"><img src="https://avatars.githubusercontent.com/u/3944607?v=4&amp;s=96" width="48" height="48" alt="@RodBarnes" title="@RodBarnes" /></a>
  <a href="https://github.com/dvhh"><img src="https://avatars.githubusercontent.com/u/573842?v=4&amp;s=96" width="48" height="48" alt="@dvhh" title="@dvhh" /></a>
  <a href="https://github.com/egorse-tel"><img src="https://avatars.githubusercontent.com/u/249927879?v=4&amp;s=96" width="48" height="48" alt="@egorse-tel" title="@egorse-tel" /></a>
  <a href="https://github.com/elkemper"><img src="https://avatars.githubusercontent.com/u/21986537?v=4&amp;s=96" width="48" height="48" alt="@elkemper" title="@elkemper" /></a>
  <a href="https://github.com/flavour"><img src="https://avatars.githubusercontent.com/u/389592?v=4&amp;s=96" width="48" height="48" alt="@flavour" title="@flavour" /></a>
  <a href="https://github.com/flowersauce"><img src="https://avatars.githubusercontent.com/u/79635639?v=4&amp;s=96" width="48" height="48" alt="@flowersauce" title="@flowersauce" /></a>
  <a href="https://github.com/hjelev"><img src="https://avatars.githubusercontent.com/u/12294475?v=4&amp;s=96" width="48" height="48" alt="@hjelev" title="@hjelev" /></a>
  <a href="https://github.com/jonah-butler"><img src="https://avatars.githubusercontent.com/u/18040568?v=4&amp;s=96" width="48" height="48" alt="@jonah-butler" title="@jonah-butler" /></a>
  <a href="https://github.com/prawel"><img src="https://avatars.githubusercontent.com/u/26386354?v=4&amp;s=96" width="48" height="48" alt="@prawel" title="@prawel" /></a>
  <a href="https://github.com/raphaelchinchilla"><img src="https://avatars.githubusercontent.com/u/43302296?v=4&amp;s=96" width="48" height="48" alt="@raphaelchinchilla" title="@raphaelchinchilla" /></a>
  <a href="https://github.com/soderluk"><img src="https://avatars.githubusercontent.com/u/6086071?v=4&amp;s=96" width="48" height="48" alt="@soderluk" title="@soderluk" /></a>
  <a href="https://github.com/TruTruMaster"><img src="https://avatars.githubusercontent.com/u/238554143?v=4&amp;s=96" width="48" height="48" alt="@TruTruMaster" title="@TruTruMaster" /></a>
  <a href="https://github.com/redwing509"><img src="https://avatars.githubusercontent.com/u/201856840?v=4&amp;s=96" width="48" height="48" alt="@redwing509" title="@redwing509" /></a>
  <a href="https://github.com/alboumKW"><img src="https://avatars.githubusercontent.com/u/131019295?v=4&amp;s=96" width="48" height="48" alt="@alboumKW" title="@alboumKW" /></a>
  <a href="https://github.com/aplatogg"><img src="https://avatars.githubusercontent.com/u/271895649?v=4&amp;s=96" width="48" height="48" alt="@aplatogg" title="@aplatogg" /></a>
  <a href="https://github.com/s1reyash"><img src="https://avatars.githubusercontent.com/u/123615823?v=4&amp;s=96" width="48" height="48" alt="@s1reyash" title="@s1reyash" /></a>
  <a href="https://github.com/abedinm"><img src="https://avatars.githubusercontent.com/u/97920417?v=4&amp;s=96" width="48" height="48" alt="@abedinm" title="@abedinm" /></a>
  <a href="https://github.com/Pratham2511"><img src="https://avatars.githubusercontent.com/u/145864145?v=4&amp;s=96" width="48" height="48" alt="@Pratham2511" title="@Pratham2511" /></a>
  <a href="https://github.com/statertly"><img src="https://avatars.githubusercontent.com/u/306174247?v=4&amp;s=96" width="48" height="48" alt="@statertly" title="@statertly" /></a>
  <a href="https://github.com/ZYZ666-RGB"><img src="https://avatars.githubusercontent.com/u/219110351?v=4&amp;s=96" width="48" height="48" alt="@ZYZ666-RGB" title="@ZYZ666-RGB" /></a>
  <a href="https://github.com/rvyyv-n"><img src="https://avatars.githubusercontent.com/u/296653698?v=4&amp;s=96" width="48" height="48" alt="@rvyyv-n" title="@rvyyv-n" /></a>
  <a href="https://github.com/dedonnodev"><img src="https://avatars.githubusercontent.com/u/41230012?v=4&amp;s=96" width="48" height="48" alt="@dedonnodev" title="@dedonnodev" /></a>
  <a href="https://github.com/brixtonpham"><img src="https://avatars.githubusercontent.com/u/117471232?v=4&amp;s=96" width="48" height="48" alt="@brixtonpham" title="@brixtonpham" /></a>
  <a href="https://github.com/Beehtrix"><img src="https://avatars.githubusercontent.com/u/26940511?v=4&amp;s=96" width="48" height="48" alt="@Beehtrix" title="@Beehtrix" /></a>
  <a href="https://github.com/amalsaidov"><img src="https://avatars.githubusercontent.com/u/58995855?v=4&amp;s=96" width="48" height="48" alt="@amalsaidov" title="@amalsaidov" /></a>
  <a href="https://github.com/Muimi272"><img src="https://avatars.githubusercontent.com/u/242979678?v=4&amp;s=96" width="48" height="48" alt="@Muimi272" title="@Muimi272" /></a>
  <a href="https://github.com/mokshupadhyay"><img src="https://avatars.githubusercontent.com/u/83757186?v=4&amp;s=96" width="48" height="48" alt="@mokshupadhyay" title="@mokshupadhyay" /></a>
  <a href="https://github.com/LumenGNU"><img src="https://avatars.githubusercontent.com/u/3802247?v=4&amp;s=96" width="48" height="48" alt="@LumenGNU" title="@LumenGNU" /></a>
  <a href="https://github.com/leeb003"><img src="https://avatars.githubusercontent.com/u/5447395?v=4&amp;s=96" width="48" height="48" alt="@leeb003" title="@leeb003" /></a>
  <a href="https://github.com/juankalleo"><img src="https://avatars.githubusercontent.com/u/64290690?v=4&amp;s=96" width="48" height="48" alt="@juankalleo" title="@juankalleo" /></a>
  <a href="https://github.com/shashank4412"><img src="https://avatars.githubusercontent.com/u/28898059?v=4&amp;s=96" width="48" height="48" alt="@shashank4412" title="@shashank4412" /></a>
  <a href="https://github.com/JayDev-27"><img src="https://avatars.githubusercontent.com/u/279688498?v=4&amp;s=96" width="48" height="48" alt="@JayDev-27" title="@JayDev-27" /></a>
  <a href="https://github.com/shagil786"><img src="https://avatars.githubusercontent.com/u/109960926?v=4&amp;s=96" width="48" height="48" alt="@shagil786" title="@shagil786" /></a>
  <a href="https://github.com/Vivianlee77"><img src="https://avatars.githubusercontent.com/u/270994702?v=4&amp;s=96" width="48" height="48" alt="@Vivianlee77" title="@Vivianlee77" /></a>
  <a href="https://github.com/AlexeyShirshov"><img src="https://avatars.githubusercontent.com/u/5462866?v=4&amp;s=96" width="48" height="48" alt="@AlexeyShirshov" title="@AlexeyShirshov" /></a>
  <a href="https://github.com/pmmontanari"><img src="https://avatars.githubusercontent.com/u/67879177?v=4&amp;s=96" width="48" height="48" alt="@pmmontanari" title="@pmmontanari" /></a>
  <a href="https://github.com/Anon4You"><img src="https://avatars.githubusercontent.com/u/60428430?v=4&amp;s=96" width="48" height="48" alt="@Anon4You" title="@Anon4You" /></a>
  <a href="https://github.com/julien-blanchon"><img src="https://avatars.githubusercontent.com/u/11278197?v=4&amp;s=96" width="48" height="48" alt="@julien-blanchon" title="@julien-blanchon" /></a>
  <a href="https://github.com/flaviomartil"><img src="https://avatars.githubusercontent.com/u/60192455?v=4&amp;s=96" width="48" height="48" alt="@flaviomartil" title="@flaviomartil" /></a>
  <a href="https://github.com/Kadafimuamar"><img src="https://avatars.githubusercontent.com/u/42518797?v=4&amp;s=96" width="48" height="48" alt="@Kadafimuamar" title="@Kadafimuamar" /></a>
  <a href="https://github.com/saurabhbhoir456"><img src="https://avatars.githubusercontent.com/u/63059109?v=4&amp;s=96" width="48" height="48" alt="@saurabhbhoir456" title="@saurabhbhoir456" /></a>
  <a href="https://github.com/Pioneer113"><img src="https://avatars.githubusercontent.com/u/202149127?v=4&amp;s=96" width="48" height="48" alt="@Pioneer113" title="@Pioneer113" /></a>
  <a href="https://github.com/yyh9527J"><img src="https://avatars.githubusercontent.com/u/204536829?v=4&amp;s=96" width="48" height="48" alt="@yyh9527J" title="@yyh9527J" /></a>
  <a href="https://github.com/rohan4naik"><img src="https://avatars.githubusercontent.com/u/132398624?v=4&amp;s=96" width="48" height="48" alt="@rohan4naik" title="@rohan4naik" /></a>
  <a href="https://github.com/jwldr"><img src="https://avatars.githubusercontent.com/u/12373037?v=4&amp;s=96" width="48" height="48" alt="@jwldr" title="@jwldr" /></a>
  <a href="https://github.com/abdelrahmanwesamgad"><img src="https://avatars.githubusercontent.com/u/283141937?v=4&amp;s=96" width="48" height="48" alt="@abdelrahmanwesamgad" title="@abdelrahmanwesamgad" /></a>
  <a href="https://github.com/RealBhupesh"><img src="https://avatars.githubusercontent.com/u/76155786?v=4&amp;s=96" width="48" height="48" alt="@RealBhupesh" title="@RealBhupesh" /></a>
  <a href="https://github.com/pastukhov"><img src="https://avatars.githubusercontent.com/u/3490616?v=4&amp;s=96" width="48" height="48" alt="@pastukhov" title="@pastukhov" /></a>
  <a href="https://github.com/lx3133584"><img src="https://avatars.githubusercontent.com/u/24490353?v=4&amp;s=96" width="48" height="48" alt="@lx3133584" title="@lx3133584" /></a>
  <a href="https://github.com/JuanMCanchala"><img src="https://avatars.githubusercontent.com/u/84649627?v=4&amp;s=96" width="48" height="48" alt="@JuanMCanchala" title="@JuanMCanchala" /></a>
  <a href="https://github.com/ishvinder-singh"><img src="https://avatars.githubusercontent.com/u/26868281?v=4&amp;s=96" width="48" height="48" alt="@ishvinder-singh" title="@ishvinder-singh" /></a>
  <a href="https://github.com/stella-h-choi"><img src="https://avatars.githubusercontent.com/u/334284286?v=4&amp;s=96" width="48" height="48" alt="@stella-h-choi" title="@stella-h-choi" /></a>
  <a href="https://github.com/kingo55"><img src="https://avatars.githubusercontent.com/u/2361388?v=4&amp;s=96" width="48" height="48" alt="@kingo55" title="@kingo55" /></a>
  <a href="https://github.com/Paunovic2001"><img src="https://avatars.githubusercontent.com/u/90693135?v=4&amp;s=96" width="48" height="48" alt="@Paunovic2001" title="@Paunovic2001" /></a>
  <a href="https://github.com/felixblaschke"><img src="https://avatars.githubusercontent.com/u/26407468?v=4&amp;s=96" width="48" height="48" alt="@felixblaschke" title="@felixblaschke" /></a>
  <a href="https://github.com/wojmon"><img src="https://avatars.githubusercontent.com/u/8107473?v=4&amp;s=96" width="48" height="48" alt="@wojmon" title="@wojmon" /></a>
  <a href="https://github.com/denegny"><img src="https://avatars.githubusercontent.com/u/3710958?v=4&amp;s=96" width="48" height="48" alt="@denegny" title="@denegny" /></a>
  <a href="https://github.com/andriykrefer"><img src="https://avatars.githubusercontent.com/u/30701181?v=4&amp;s=96" width="48" height="48" alt="@andriykrefer" title="@andriykrefer" /></a>
</p>

Want to help? Bug reports, feature requests, and pull requests are all welcome — open an [issue](https://github.com/eugenioenko/ttt/issues) or a PR.

## License

MIT
