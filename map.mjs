// Didactic recon: maps audio.gtamusic.fun URLs to station/track metadata
// using only what the site's own public frontend bundle already exposes.
// No audio is downloaded. Optional --check sends HEAD requests (status only).
//
// Usage: node map.mjs [--check] [--lookup <youtubeId>]
import { writeFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const BASE = "https://gtamusic.fun";
const AUDIO = "https://audio.gtamusic.fun";
const args = process.argv.slice(2);

const get = async (path) => {
  const r = await fetch(new URL(path, BASE), { headers: { "user-agent": "Mozilla/5.0" } });
  if (!r.ok) throw new Error(`${path}: HTTP ${r.status}`);
  return r.text();
};

// 1. Hashed bundle names change at every deploy: discover them from the HTML.
const html = await get("/");
const entry = html.match(/src="(\/assets\/index-[^"]+\.js)"/)?.[1];
if (!entry) throw new Error("entry bundle not found");
const js = await get(entry);

// 2. Catalog: games -> stations (id, name, yt id, duration), in source order.
const tokenRe =
  /\{id:"([^"]+)",title:"([^"]+)",short:"[^"]*",year:(\d+),stations:\[|\{id:"([^"]+)",name:"([^"]+)",yt:"([^"]{11})",duration:(\d+)/g;
const stations = [];
let game = null;
for (const m of js.matchAll(tokenRe)) {
  if (m[1]) game = { id: m[1], title: m[2] };
  else if (game) stations.push({ game: game.id, gameTitle: game.title, station: m[4], name: m[5], yt: m[6], duration: +m[7] });
}

// 3. Tracklists: chunk keyed by youtube id -> { source, tracks:[{t,title}] }.
const tlPath = js.match(/\/?(?:assets\/)?(tracklists-[^"']+\.js)/)?.[1];
if (!tlPath) throw new Error("tracklists chunk not found");
const dir = mkdtempSync(join(tmpdir(), "gtam-"));
const file = join(dir, "tracklists.mjs");
writeFileSync(file, await get(`/assets/${tlPath}`));
const tracklists = (await import(pathToFileURL(file).href)).default;

// 4. Join: url = AUDIO/<kind>/<ytId>.m4a  (kind "stations" for regular stations).
const rows = stations.map((s) => ({
  ...s,
  url: `${AUDIO}/stations/${encodeURIComponent(s.yt)}.m4a`,
  source: tracklists[s.yt]?.source ?? null,
  tracks: tracklists[s.yt]?.tracks ?? [],
}));

if (args.includes("--check")) {
  for (const r of rows) {
    const res = await fetch(r.url, { method: "HEAD" }).catch(() => null);
    r.http = res?.status ?? "ERR";
    r.bytes = res?.headers.get("content-length") ?? null;
  }
}

const lookup = args[args.indexOf("--lookup") + 1];
if (args.includes("--lookup")) {
  const hit = rows.find((r) => r.yt === lookup);
  console.log(hit ? JSON.stringify(hit, null, 2) : "not in catalog");
  process.exit(0);
}

writeFileSync("stations.json", JSON.stringify(rows, null, 2));
const csv = ["game,station,yt,url,track_offset_s,track_title"];
const q = (v) => `"${String(v).replaceAll('"', '""')}"`;
for (const r of rows)
  for (const t of r.tracks.length ? r.tracks : [{ t: "", title: "" }])
    csv.push([r.gameTitle, r.name, r.yt, r.url, t.t, t.title].map(q).join(","));
writeFileSync("tracks.csv", csv.join("\n"));
writeFileSync("urls.txt", rows.map((r) => r.url).join("\n") + "\n");
writeFileSync("download.ps1", rows.map((r) => `curl ${r.url} -o stations\\${r.yt}.m4a`).join("\n") + "\n");

console.log(`${rows.length} stations, ${rows.filter((r) => r.tracks.length).length} with tracklist, ${rows.reduce((n, r) => n + r.tracks.length, 0)} tracks`);
