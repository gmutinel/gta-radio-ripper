# Contributing to GTA Radio Ripper

Thanks for wanting to help! Bug reports, ideas, fixes and new features are all welcome.

The project has one goal: **turn the radio stations on [gtamusic.fun](https://gtamusic.fun/) into a clean offline music library**, with as little friction as possible (double-click, pick, done) on Windows, macOS and Linux.

## Reporting a bug or asking for a feature

Open an [issue](https://github.com/gmutinel/gta-radio-ripper/issues) and include:

- your system (Windows / macOS / Linux, Intel or ARM) and the version shown under the title (e.g. `v1.0.0`);
- what you did (menu choices or the exact command) and what happened;
- the error lines in the log, if any. A screenshot of the terminal helps too.

For a feature, describe what you'd like to do and why. Small, focused requests are easier to pick up.

## Pull requests

1. Fork the repo and create a branch from `master`.
2. Make your change. Keep it focused: one fix or feature per pull request.
3. Make sure everything passes:

   ```sh
   gofmt -l cmd internal     # must print nothing (run `gofmt -w cmd internal` to fix)
   go vet ./...
   go test ./...
   ```

4. Add or update tests when you change behaviour, and update the [README](README.md) if users will notice the change.
5. Open the pull request with a short description of what and why. CI runs the same checks on Linux, Windows and macOS.

### Development setup

- [Go](https://go.dev/dl/) 1.26 or newer. No CGO and no external tools are needed (ffmpeg only for testing the MP3 output).
- Run from source: `go run ./cmd/gta-radio-ripper` (menu) or `go run ./cmd/gta-radio-ripper list`.
- Build every release binary: `bash .github/build.sh 0.0.0-dev` (output in `dist/`).

### Project layout

| Path | What's there |
|---|---|
| `cmd/gta-radio-ripper` | entry point, interactive menu, CLI commands |
| `internal/catalog` | games, stations and tracklists from the site |
| `internal/dl` | resumable HTTP downloads |
| `internal/mp4` | native MP4/AAC parsing, cutting and tagging |
| `internal/cover` | cover art lookup and resizing |
| `internal/rip` | the pipeline: plan, download, split, tag, resume state |
| `internal/ui` | progress screen and plain log output |
| `internal/banner` | title art and credits |
| `tools/` | generators for the banner and the icon (Python + Pillow) |

### Style

- Standard Go formatting (`gofmt`), small functions, clear names. Comment only what isn't obvious.
- The app and the docs are in English.
- Commit messages: a short imperative summary line (`Add FLAC output`, `Fix resume after network loss`), with more detail in the body if needed.

## Ground rules

- Be kind and constructive.
- Respect the source: don't add features that hammer gtamusic.fun (keep parallelism modest and reuse the cache), and keep crediting the site.
- The music belongs to Rockstar Games and the artists. Don't commit audio files or anything copyrighted to the repo.

By contributing you agree that your code is released under the project's [MIT License](LICENSE).
