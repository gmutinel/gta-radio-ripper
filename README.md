# gtarip

Rippa le stazioni radio di GTA da [gtamusic.fun](https://gtamusic.fun) e le divide in tracce taggate, con copertina e playlist.

- **Nativo**: un singolo eseguibile Go per Windows, macOS e Linux. Il download e il taglio non richiedono strumenti esterni.
- **Lossless di default**: le tracce `.m4a` sono un remux dell'AAC originale. Non c'è ricodifica e il taglio è preciso al campione grazie alle edit list e a `iTunSMPB`.
- **Pipeline async**: ogni traccia viene tagliata appena i suoi byte sono arrivati, mentre la stazione è ancora in download. Più sorgenti scaricano in parallelo.
- **Resume**: i download interrotti ripartono da dove si erano fermati (Range + If-Range). Al termine il file viene verificato con l'MD5 contenuto nell'ETag. Le tracce già fatte non vengono rifatte.
- **Dedup**: le stazioni condivise tra GTA V e GTA Online vengono scaricate una volta sola.
- **Copertine**: logo HD della stazione con fallback al logo e poi alla copertina del gioco. Viene incorporata nei file e salvata come `cover.jpg`. Si può sovrascrivere con immagini proprie.

## Uso

```sh
gtarip list                      # giochi
gtarip list v                    # stazioni di GTA V
gtarip list v/radio-mirror-park --tracks
gtarip plan v sa                 # cosa farebbe: tracce, MB da scaricare, resume
gtarip rip v sa                  # rippa GTA V e San Andreas in ./out
gtarip rip --all --exclude vi    # tutto tranne GTA VI
gtarip rip 'iv/*' --exclude iv/plr --exclude-title 'intro|outro'
gtarip rip gta3 --format mp3 --mp3-quality 0   # MP3 (richiede ffmpeg nel PATH)
gtarip export --all --csv -o tracks.csv
gtarip update                    # aggiorna il catalogo dal sito
```

I **selettori** hanno la forma `gioco` o `gioco/stazione`. Non distinguono maiuscole e minuscole e accettano glob come `sa/*rock*` o `*/the-lab`. Gli id sono quelli mostrati da `gtarip list`. `rip` e `plan` richiedono almeno un selettore oppure `--all`.

Premendo Ctrl+C il programma si ferma in modo pulito: basta rilanciare lo stesso comando per riprendere.

### Opzioni principali di `rip`

| Flag | Default | |
|---|---|---|
| `--out DIR` | `out` | cartella di output |
| `--cache DIR` | `<out>/.gtarip` | sorgenti, stato, copertine e snapshot del catalogo |
| `--format m4a\|mp3` | `m4a` | `mp3` ricodifica con ffmpeg (`--encoders N` in parallelo) |
| `-j N` | `3` | download paralleli |
| `--cover embed\|file\|both\|none` | `both` | copertina nei tag e/o `cover.jpg` |
| `--cover-size N` | `1000` | lato in pixel della copertina quadrata |
| `--covers-dir DIR` | | copertine personali: `DIR/<gioco>/<stazione>.{jpg,png,webp}` oppure `DIR/<gioco>.{...}` |
| `--intro` | off | salva come traccia `00 - Intro` l'audio prima del primo brano |
| `--ignore-skip` | off | tiene i brani nelle zone che il player del sito salta (ripetizioni/riempitivi) |
| `--exclude-title REGEX` | | salta i brani il cui titolo corrisponde |
| `--keep-sources` | off | conserva i file sorgente interi nella cache |
| `--force` | off | rifà anche le tracce già complete |
| `--no-playlist` | off | non scrive `<Stazione>.m3u8` |
| `--refresh` | off | riscarica il catalogo prima di partire |
| `--no-progress` | off | solo righe di log (utile in CI o con output rediretto) |

### Output

```
out/
  Grand Theft Auto V/
    Radio Mirror Park/
      01 - Artista — Titolo.m4a
      ...
      cover.jpg
      Radio Mirror Park.m3u8
```

Tag: titolo, artista (oppure il nome della stazione se manca), album `Stazione (Gioco)`, album artist = gioco, anno, genere `Soundtrack`, numero traccia, compilation e copertina.

Il catalogo usato è salvato in `<cache>/catalog.json`. Se il sito non è raggiungibile si continua con lo snapshot. Lo stato delle tracce completate è in `<cache>/state.jsonl`. Se cambiano opzioni che influiscono sul risultato (formato, qualità, copertina incorporata, tracklist, sorgente remota), le tracce interessate vengono rifatte.

## Build

Serve Go ≥ 1.26.

```sh
go build -o gtarip ./cmd/gtarip            # gtarip.exe su Windows
go test ./...

# cross-compilazione (CGO non serve)
GOOS=darwin  GOARCH=arm64 go build -ldflags "-s -w -X main.version=1.0.0" -o dist/gtarip-macos-arm64  ./cmd/gtarip
GOOS=darwin  GOARCH=amd64 go build -ldflags "-s -w -X main.version=1.0.0" -o dist/gtarip-macos-amd64  ./cmd/gtarip
GOOS=linux   GOARCH=amd64 go build -ldflags "-s -w -X main.version=1.0.0" -o dist/gtarip-linux-amd64  ./cmd/gtarip
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -X main.version=1.0.0" -o dist/gtarip-windows-amd64.exe ./cmd/gtarip
```

In PowerShell: `$env:GOOS='darwin'; $env:GOARCH='arm64'; go build ...`.

Su macOS, un binario scaricato da internet va sbloccato con `xattr -d com.apple.quarantine gtarip`.

## Note

- Il taglio usa edit list MP4 e `iTunSMPB`, quindi è preciso al campione (verificato con ffmpeg 9). Player meno recenti o che ignorano in parte le edit list possono riprodurre meno di un frame AAC (~23 ms) in più all'inizio o alla fine di una traccia. Per esempio ffmpeg 7.1 rispetta il taglio iniziale ma non quello finale.
- Le stazioni del sito senza un file audio dedicato (modalità playlist) non sono supportate e vengono segnalate.
- Cambiare l'immagine di una copertina non rifà le tracce già complete. Per aggiornarle usa `--force`.
- Il contenuto appartiene ai rispettivi proprietari. Questo strumento usa solo file pubblicamente accessibili dal sito.
