// Splits local station .m4a files into one MP3 per track using stations.json offsets.
// Usage: node split.mjs <file.m4a | folder> [outDir]   (file name must be <youtubeId>.m4a)
import { readFileSync, readdirSync, statSync, mkdirSync } from "node:fs";
import { basename, join } from "node:path";
import { spawnSync } from "node:child_process";

const [target, outRoot = "out"] = process.argv.slice(2);
if (!target) throw new Error("usage: node split.mjs <file.m4a | folder> [outDir]");

const catalog = JSON.parse(readFileSync(new URL("./stations.json", import.meta.url)));
const safe = (s) => s.replace(/[<>:"/\\|?*\x00-\x1f]/g, "_").trim();

function split(input) {
  const yt = basename(input, ".m4a");
  const st = catalog.find((s) => s.yt === yt);
  if (!st) return console.log("SKIP", input, "(not in stations.json)");

  const probe = spawnSync("ffprobe", ["-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", input], { encoding: "utf8" });
  const total = parseFloat(probe.stdout) || st.duration;

  const dir = join(outRoot, safe(st.gameTitle), safe(st.name));
  mkdirSync(dir, { recursive: true });

  st.tracks.forEach((t, i) => {
    const end = st.tracks[i + 1]?.t ?? total;
    const [artist, ...rest] = t.title.split(" — ");
    const title = rest.join(" — ") || t.title;
    const out = join(dir, `${String(i + 1).padStart(2, "0")} - ${safe(t.title)}.mp3`);
    // -ss/-to after -i = sample-accurate cut; -vn drops cover art streams
    const r = spawnSync(
      "ffmpeg",
      ["-y", "-v", "error", "-i", input, "-ss", String(t.t), "-to", String(end), "-vn",
       "-c:a", "libmp3lame", "-q:a", "2",
       "-metadata", `artist=${rest.length ? artist : st.name}`, "-metadata", `title=${title}`,
       "-metadata", `album=${st.gameTitle} - ${st.name}`, "-metadata", `track=${i + 1}/${st.tracks.length}`,
       out],
      { encoding: "utf8" },
    );
    console.log(r.status === 0 ? "ok " : "ERR", out, `[${t.t}s -> ${Math.round(end)}s]`, r.stderr.trim());
  });
}

const files = statSync(target).isDirectory()
  ? readdirSync(target).filter((f) => f.endsWith(".m4a")).map((f) => join(target, f))
  : [target];
files.forEach(split);
