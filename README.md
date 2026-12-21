# <img src="docs/icon.png" width="48" align="top" alt=""> GTA Radio Ripper

Rip the radio stations of every GTA game from **[gtamusic.fun](https://gtamusic.fun/)** and split them into properly tagged tracks, with cover art and playlists.

> **The goal is simple: have all the GTA radio music offline**, as a normal music library you can play anywhere: phone, car, music player, no connection needed.
>
> Ideas, fixes and new features are very welcome. Open an issue or a pull request, see [CONTRIBUTING.md](CONTRIBUTING.md).

*Made by [Vash](https://github.com/gmutinel/gta-radio-ripper) for fun · inspired by my friend Jack ♥*

![GTA Radio Ripper on Windows](docs/windows-menu.png)

- **Double-click and go**: it opens in a terminal with a menu. Choose *Rip everything*, or pick games and stations, press Enter, done.
- **Native and self-contained**: one executable for Windows, macOS and Linux. Downloading and splitting need no external tools.
- **Lossless by default**: `.m4a` tracks are a remux of the original AAC, with no re-encoding. Cuts are sample-accurate thanks to MP4 edit lists and `iTunSMPB`.
- **Fast**: tracks are split while their station is still downloading, and several stations download in parallel.
- **Resumable**: stop it anytime (Ctrl+C, closing the window, network loss). Next time it continues where it stopped. Interrupted downloads resume with HTTP ranges, finished files are checked against the server MD5, and finished tracks are never redone.
- **Covers**: HD station logo, falling back to the station logo and then to the game cover. Covers are embedded in the tags and saved as `cover.jpg`, and you can supply your own.
- **Smart**: stations shared between games (GTA V / GTA Online) are downloaded only once.
- **Clear progress**: a full-screen view with overall progress, speed and ETA on top, the files in progress below, and a scrollable log of what happened.

## Contents

- [Installation](#installation)
  - [Windows](#windows)
  - [macOS](#macos)
  - [Linux](#linux)
  - [All downloads](#all-downloads)
  - [Optional: MP3 support](#optional-mp3-support)
  - [Updating and uninstalling](#updating-and-uninstalling)
- [Interactive mode](#interactive-mode)
- [Output](#output)
- [Command line](#command-line)
- [Building](#building)
- [Notes](#notes)
- [Credits](#credits)
- [Contributing](#contributing)
- [License](#license)

## Installation

There's nothing to install: GTA Radio Ripper is a single file you download and run. Pick your system below and follow the steps. Each takes about a minute.

### Windows

1. Download **[gta-radio-ripper.exe](https://github.com/gmutinel/gta-radio-ripper/releases/latest/download/gta-radio-ripper.exe)**.
2. Move it wherever you like, for example to your Desktop.
3. Double-click it. A terminal window with the menu opens.
4. The first time, Windows may show *"Windows protected your PC"* because the file isn't signed. Click **More info**, then **Run anyway**. Windows remembers this.

Your music ends up in `Music\GTA Radio Ripper`. Use *Open output folder* in the menu to get there.

### macOS

The easiest way is one command in Terminal. It picks the right version for your Mac (Apple Silicon or Intel) and avoids the "Apple could not verify…" block.

1. Open **Terminal**: press <kbd>⌘ Command</kbd> + <kbd>Space</kbd>, type `Terminal`, press <kbd>Return</kbd>.
2. Copy this whole line, paste it into Terminal (<kbd>⌘ Command</kbd> + <kbd>V</kbd>) and press <kbd>Return</kbd>:

   ```sh
   mkdir -p ~/Applications/GTA\ Radio\ Ripper && cd ~/Applications/GTA\ Radio\ Ripper && curl -fL -o gta-radio-ripper "https://github.com/gmutinel/gta-radio-ripper/releases/latest/download/gta-radio-ripper-macos-$(uname -m | sed s/x86_64/amd64/)" && chmod +x gta-radio-ripper && ./gta-radio-ripper
   ```

3. The menu opens right away. Your music ends up in `Music/GTA Radio Ripper` in your home folder.

**Next time**, open Finder, go to your home folder → *Applications* → *GTA Radio Ripper* and double-click `gta-radio-ripper`: it opens in Terminal. Or type `~/Applications/GTA\ Radio\ Ripper/gta-radio-ripper` in Terminal.

<details>
<summary>Downloaded it with the browser instead and macOS blocks it?</summary>

The app isn't notarized by Apple: that needs a paid Apple Developer account, which this free hobby project doesn't have. Files downloaded with a browser get a "quarantine" mark, so macOS refuses to open them (*"can't be opened"* / *"Apple could not verify…"*). Files downloaded with `curl`, as above, don't get that mark. Two fixes:

- **With Terminal**: remove the mark and make the file runnable (change the name if yours is the Intel one, `…-amd64`):

  ```sh
  cd ~/Downloads
  xattr -d com.apple.quarantine gta-radio-ripper-macos-arm64
  chmod +x gta-radio-ripper-macos-arm64
  ./gta-radio-ripper-macos-arm64
  ```

- **Without Terminal**: double-click the file once (it gets blocked), then open *System Settings → Privacy & Security*, scroll down and click **Open Anyway**. On macOS 15 Sequoia and later, Control-click → Open no longer skips this check.

Not sure which Mac you have? Apple menu → *About This Mac*: "Chip Apple M…" needs `macos-arm64`, "Processor Intel" needs `macos-amd64`.
</details>

### Linux

Open a terminal and run this. It picks the x86-64 or ARM (e.g. Raspberry Pi) version automatically:

```sh
mkdir -p ~/.local/bin && curl -fL -o ~/.local/bin/gta-radio-ripper "https://github.com/gmutinel/gta-radio-ripper/releases/latest/download/gta-radio-ripper-linux-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')" && chmod +x ~/.local/bin/gta-radio-ripper && ~/.local/bin/gta-radio-ripper
```

Next time just run `gta-radio-ripper` (on most distributions `~/.local/bin` is already in your `PATH`).

### All downloads

Every file is on the [Releases](https://github.com/gmutinel/gta-radio-ripper/releases/latest) page. You can also [build it yourself](#building).

| System | File |
|---|---|
| Windows (64-bit) | `gta-radio-ripper.exe` |
| macOS Apple Silicon (M1, M2, M3…) | `gta-radio-ripper-macos-arm64` |
| macOS Intel | `gta-radio-ripper-macos-amd64` |
| Linux (64-bit) | `gta-radio-ripper-linux-amd64` |
| Linux (ARM 64-bit, e.g. Raspberry Pi) | `gta-radio-ripper-linux-arm64` |

`SHA256SUMS.txt` lists the checksums of every file.

### Optional: MP3 support

The default format, M4A, needs nothing else and plays everywhere, including iPhone, Android, Apple Music, iTunes and VLC. If you prefer **MP3**, install [ffmpeg](https://ffmpeg.org/download.html) and restart GTA Radio Ripper. The MP3 option then appears in the menu.

- **Windows**: in a terminal, `winget install Gyan.FFmpeg`
- **macOS**: with [Homebrew](https://brew.sh), `brew install ffmpeg`
- **Linux**: `sudo apt install ffmpeg` (or your distribution's package manager)

### Updating and uninstalling

- **Update**: download the new version the same way, replacing the old file. On macOS and Linux, just run the same command again. Your music and settings are kept.
- **Uninstall**: delete the file (on macOS the `~/Applications/GTA Radio Ripper` folder). The settings file is listed under [Interactive mode](#interactive-mode). Your music stays in `Music/GTA Radio Ripper` until you delete it.

## Interactive mode

Run it without arguments (or double-click it) to get the menu:

| Menu entry | What it does |
|---|---|
| Rip everything | the whole catalog (~3,500 tracks, ~12 GB of downloads) |
| Rip stations | pick the games, then the stations (everything is preselected, untick what you don't want), then format/covers/extras, then confirm |
| Resume last rip | appears when the last rip didn't finish; continues it |
| Browse catalog | games → stations → tracklist with timestamps |
| Update catalog from gtamusic.fun | refreshes the local catalog snapshot |
| Settings | output folder, parallel downloads, format, MP3 quality, covers, intro, playlists |
| Open output folder | opens it in Explorer / Finder / your file manager |

Use ↑/↓ to move, Space or `x` to toggle, Ctrl+A to select all/none, `/` to filter, Enter to confirm, Esc to go back. Long lists scroll: the hint under the title shows how many entries are visible.

While ripping, the screen shows the chosen settings (format, covers, playlists, output folder…) under the title, then three parts:

- **Overall**: the progress bar and percentage, counted in tracks (the only number that is final), with a smoothed ETA, elapsed time, stations done, downloaded size and speed, and for MP3 how many encoders are running and how many tracks are waiting;
- **Now**: only the station files being worked on right now (↓ downloading, ✂ cutting, ♪ encoding to MP3); what is waiting is summed up on a separate *Queued* line;
- **Log**: what happened, newest first. Scroll it with ↑/↓, PgUp/PgDn, Home/End or the mouse wheel.

MP3 encoding runs one ffmpeg per CPU core (`--encoders N` to change it) and starts as soon as each track is cut, while the rest of the station is still downloading. New downloads wait while the encoders have a few minutes of work queued, so the disk does not fill up with sources nobody is encoding yet.

Ctrl+C stops the rip cleanly (finished tracks are kept) and returns to the menu. Choose *Resume last rip*, or pick the same stations again, to continue.

Choices are remembered in a small config file:

- Windows: `%AppData%\gta-radio-ripper\config.json`
- macOS: `~/Library/Application Support/gta-radio-ripper/config.json`
- Linux: `~/.config/gta-radio-ripper/config.json`

### On Linux / macOS

| | |
|---|---|
| ![Main menu](docs/unix-menu.png) | ![Picking stations](docs/unix-stations.png) |
| **Main menu** | **Picking stations** (all preselected, talk stations unticked) |
| ![Ripping](docs/unix-ripping.png) | ![Done](docs/unix-done.png) |
| **Ripping**: tracks are cut while the stations download | **Done**: summary, the log stays scrollable |

## Output

By default everything goes to your Music folder, in `GTA Radio Ripper` (for example `C:\Users\you\Music\GTA Radio Ripper` or `~/Music/GTA Radio Ripper`):

```
GTA Radio Ripper/
  Grand Theft Auto V/
    Radio Mirror Park/
      01 - Artist — Title.m4a
      ...
      cover.jpg
      Radio Mirror Park.m3u8
  .gta-radio-ripper/          hidden cache: partial downloads, state, covers, catalog snapshot
```

Tags: title, artist (the station name when unknown), album `Station (Game)`, album artist = game, year, genre `Soundtrack`, track number, compilation flag and cover.

Formats:

- **M4A** (default): original AAC audio, lossless, plays everywhere (iTunes/Music, Windows Media Player, VLC, phones).
- **MP3**: re-encoded with LAME VBR. Needs [ffmpeg](https://ffmpeg.org/download.html) on the `PATH`. The menu offers MP3 only when ffmpeg is found.

You can delete the hidden `.gta-radio-ripper` folder when you're done. It only speeds up resuming and re-runs.

## Command line

Every menu action is also available as a command, which is handy for scripts:

```sh
gta-radio-ripper list                       # games
gta-radio-ripper list v                     # stations of GTA V
gta-radio-ripper list v/radio-mirror-park --tracks
gta-radio-ripper plan v sa                  # what rip would do: tracks, MB to download, resume
gta-radio-ripper rip v sa                   # rip GTA V and San Andreas
gta-radio-ripper rip --all --exclude vi     # everything except GTA VI
gta-radio-ripper rip 'iv/*' --exclude iv/plr --exclude-title 'intro|outro'
gta-radio-ripper rip gta3 --format mp3 --mp3-quality 0
gta-radio-ripper export --all --csv -o tracks.csv
gta-radio-ripper update                     # refresh the catalog from the site
```

**Selectors** are `game` or `game/station`. They're case-insensitive and accept globs such as `sa/*rock*` or `*/the-lab`. Ids are shown by `list`. `rip` and `plan` need at least one selector or `--all`. Run the same command again to resume.

### `rip` flags

| Flag | Default | |
|---|---|---|
| `--out DIR` | `Music/GTA Radio Ripper` | output folder |
| `--cache DIR` | `<out>/.gta-radio-ripper` | sources, state, covers, catalog snapshot |
| `--format m4a\|mp3` | `m4a` | `mp3` re-encodes with ffmpeg (`--encoders N` in parallel) |
| `--mp3-quality N` | `2` | LAME VBR quality, 0 (best) … 9 |
| `-j N` | `3` | parallel downloads |
| `--cover embed\|file\|both\|none` | `both` | cover in the tags and/or `cover.jpg` |
| `--cover-size N` | `1000` | side of the square cover, in pixels |
| `--covers-dir DIR` | | your own covers: `DIR/<game>/<station>.{jpg,png,webp}` or `DIR/<game>.{…}` |
| `--intro` | off | save the audio before the first song as track `00 - Intro` |
| `--ignore-skip` | off | keep the songs in the ranges the site's player skips (repeated filler) |
| `--exclude-title REGEX` | | skip songs whose title matches |
| `--keep-sources` | off | keep the full station files in the cache |
| `--force` | off | redo tracks that are already complete |
| `--no-playlist` | off | don't write `<Station>.m3u8` |
| `--refresh` | off | refresh the catalog before starting |
| `--no-progress` | off | plain log lines (CI, redirected output) |

If the site can't be reached, the catalog snapshot in the cache is used. If you change options that affect the result (format, quality, embedded cover, tracklist, remote source), the affected tracks are redone automatically.

## Building

You need Go ≥ 1.26. CGO isn't needed, so every target cross-compiles from any OS.

```sh
go test ./...
go build -o gta-radio-ripper ./cmd/gta-radio-ripper

# all release binaries + SHA256SUMS.txt into dist/ (bash, e.g. Git Bash on Windows)
bash .github/build.sh 1.2.3
```

To build a single target by hand, set `GOOS`/`GOARCH` (in PowerShell: `$env:GOOS='darwin'; $env:GOARCH='arm64'; go build ...`).

The Windows icon, manifest and version info come from `cmd/gta-radio-ripper/rsrc_windows_*.syso`, generated by [go-winres](https://github.com/tc-hib/go-winres) from [cmd/gta-radio-ripper/winres](cmd/gta-radio-ripper/winres). `build.sh` regenerates them with the release version. The icon itself is drawn from the banner pixel art by [tools/icon/gen.py](tools/icon/gen.py).

macOS binaries are ad-hoc signed by the Go linker (required on Apple Silicon) but not notarized. See [macOS](#macos) for how to open them.

### Continuous integration and releases

- **CI** ([ci.yml](.github/workflows/ci.yml)): on every push and pull request, `gofmt`, `go vet` and `go test` on Linux, Windows and macOS, plus a cross-compile of every binary (downloadable as a workflow artifact).
- **Release** ([release.yml](.github/workflows/release.yml)): pushing a tag like `v1.2.3` builds everything and attaches it to a **draft** release with generated notes. Check it on GitHub, then press *Publish*.
- **Dependabot** ([dependabot.yml](.github/dependabot.yml)): security updates for Go modules are merged automatically once CI passes. GitHub Actions versions are bumped monthly in one grouped PR.

### The title art

The banner is pixel art stored in [internal/banner/art.go](internal/banner/art.go) and drawn with Unicode half-blocks in 24-bit color, downsampled automatically on terminals with fewer colors. It's generated by [tools/banner/gen.py](tools/banner/gen.py) (Python 3 + Pillow) from the *Pricedown* font. The font isn't included in this repo:

```sh
python tools/banner/gen.py --font "path/to/Pricedown Bl.otf"
```

## Notes

- Cuts are sample-accurate in players that honour MP4 edit lists (checked with ffmpeg 9). Older players may play up to one extra AAC frame (~23 ms) at a track boundary.
- Stations the site plays as playlists (no single audio file) aren't supported. They're reported and skipped.
- Changing a cover image doesn't redo finished tracks. Use `--force` for that.

## Credits

- Audio and tracklists: **[gtamusic.fun](https://gtamusic.fun/)**, which collects publicly available sources. All music and station content belongs to their respective owners, Rockstar Games and the artists. This tool only downloads publicly accessible files, for personal use.
- Made by [Vash](https://github.com/gmutinel/gta-radio-ripper) for fun, inspired by my friend Jack ♥

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE) for the code. The music and station content are not covered and belong to their respective owners.
