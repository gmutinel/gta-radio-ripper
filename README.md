# GTA Radio Ripper

Rip the radio stations of every GTA game from **[gtamusic.fun](https://gtamusic.fun/)** and split them into properly tagged tracks, with cover art and playlists.

*Inspired by my friend Jack ♥*

![GTA Radio Ripper on Windows](docs/windows-menu.png)

- **Double-click and go**: it opens in a terminal with a menu. Pick the games or stations, press Enter, done.
- **Native and self-contained**: one executable for Windows, macOS and Linux. Downloading and splitting need no external tools.
- **Lossless by default**: `.m4a` tracks are a remux of the original AAC, with no re-encoding. Cuts are sample-accurate thanks to MP4 edit lists and `iTunSMPB`.
- **Fast**: tracks are split while their station is still downloading, and several stations download in parallel.
- **Resumable**: stop it anytime (Ctrl+C, closing the window, network loss). Next time it continues where it stopped. Interrupted downloads resume with HTTP ranges, finished files are checked against the server MD5, and finished tracks are never redone.
- **Covers**: HD station logo, falling back to the station logo and then to the game cover. Covers are embedded in the tags and saved as `cover.jpg`, and you can supply your own.
- **Smart**: stations shared between games (GTA V / GTA Online) are downloaded only once. Live progress shows percentages, speed and ETA.

## Download

Get the executable for your system from the [Releases](https://github.com/gmutinel/gta-radio-ripper/releases) page, or [build it](#building).

| System | File |
|---|---|
| Windows (64-bit) | `gta-radio-ripper.exe` |
| macOS Apple Silicon | `gta-radio-ripper-macos-arm64` |
| macOS Intel | `gta-radio-ripper-macos-amd64` |
| Linux (64-bit) | `gta-radio-ripper-linux-amd64` |

**Windows**: double-click the `.exe`. SmartScreen may warn you because the file isn't signed: click *More info → Run anyway*.

**macOS**: downloaded binaries are quarantined by Gatekeeper. Open Terminal in the download folder and run:

```sh
xattr -d com.apple.quarantine gta-radio-ripper-macos-arm64
chmod +x gta-radio-ripper-macos-arm64
./gta-radio-ripper-macos-arm64
```

**Linux**: `chmod +x gta-radio-ripper-linux-amd64` and run it from a terminal.

## Interactive mode

Run it without arguments (or double-click it) to get the menu:

| Menu entry | What it does |
|---|---|
| Rip stations | pick one or more games, then the stations (all are preselected), then format/covers/extras, then confirm |
| Rip everything | the whole catalog (~3,500 tracks, ~12 GB of downloads) |
| Resume last rip | appears when the last rip didn't finish; continues it |
| Browse catalog | games → stations → tracklist with timestamps |
| Update catalog from gtamusic.fun | refreshes the local catalog snapshot |
| Settings | output folder, parallel downloads, format, MP3 quality, covers, intro, playlists |
| Open output folder | opens it in Explorer / Finder / your file manager |

Use ↑/↓ to move, Space or `x` to toggle, `/` to filter, Enter to confirm, Esc to go back. Ctrl+C during a rip stops it cleanly and returns to the menu. Pick the same stations again, or *Resume last rip*, to continue.

Choices are remembered in a small config file:

- Windows: `%AppData%\gta-radio-ripper\config.json`
- macOS: `~/Library/Application Support/gta-radio-ripper/config.json`
- Linux: `~/.config/gta-radio-ripper/config.json`

### On Linux / macOS

| | |
|---|---|
| ![Main menu](docs/unix-menu.png) | ![Picking stations](docs/unix-stations.png) |
| **Main menu** | **Picking stations** (talk stations unticked) |
| ![Ripping](docs/unix-ripping.png) | ![Done](docs/unix-done.png) |
| **Ripping**: tracks are cut while the stations download | **Done**: 285 tracks from 18 stations (12 s on a fast connection) |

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

# release builds
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=1.0.0" -o dist/gta-radio-ripper.exe              ./cmd/gta-radio-ripper
GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=1.0.0" -o dist/gta-radio-ripper-macos-arm64     ./cmd/gta-radio-ripper
GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=1.0.0" -o dist/gta-radio-ripper-macos-amd64     ./cmd/gta-radio-ripper
GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=1.0.0" -o dist/gta-radio-ripper-linux-amd64     ./cmd/gta-radio-ripper
```

In PowerShell set the variables first: `$env:GOOS='darwin'; $env:GOARCH='arm64'; go build ...`.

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
- Inspired by my friend Jack ♥
