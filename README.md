# album-downloader

Every other tool in this family starts with a file already on disk. This one starts earlier, with a link. Paste the address of a full-album video and it comes down as a local file at the size the rest of the workflow expects — 640x360, ready to slow down — instead of whatever the browser happened to hand over.

## Paste the link

```sh
./album-downloader --url "https://www.youtube.com/watch?v=VIDEO_ID" --output-dir downloads
```

A `youtu.be` link, a Shorts or live link, a music.youtube.com link, and a bare eleven-character video ID are all accepted; they are tidied into the same canonical address before anything runs. A playlist or channel address is refused, because this tool fetches one album at a time and will not quietly take the first entry of a list.

Before downloading, the program asks what the video is and prints the answer — title, channel, length, and where the file will land — so a wrong link is obvious while it is still cheap to stop. `--info` prints that same summary, plus the picture heights on offer, and downloads nothing:

```sh
./album-downloader --url "https://youtu.be/VIDEO_ID" --info
```

## Choosing a height

`--quality` is a ceiling, not a promise. The default is `360`, which on a 16:9 album means 640x360: small enough that an hour of music stays a few hundred megabytes, and exactly the frame the slow-mo render produces, so nothing is scaled twice. `480`, `720`, and `1080` raise the ceiling when the picture itself matters — a concert recording rather than a backdrop, say. If the upload never had the height asked for, the best height under the ceiling is taken instead of failing.

Video always lands as MP4. Where YouTube offers MP4 picture with M4A sound, the two are merged without re-encoding; the merging is FFmpeg's work, driven by yt-dlp.

## Sound on its own

```sh
./album-downloader --url "https://www.youtube.com/watch?v=VIDEO_ID" --quality audio --output-dir downloads
```

`--quality audio` skips the picture entirely and writes a single M4A file. That is the form album-splitter wants when the plan is one file per song, and it is a fraction of the video's size when the picture was only ever a cover image.

## The name it lands under

The file is named after the video title, cleaned for the filesystem: slashes, colons, and the other characters Windows forbids become spaces, repeated whitespace collapses, and very long titles are trimmed. The words themselves are left alone — a title that shouts in capitals with every song name in it stays that way, because that is how the album is found again later.

`--name "Ajeng Febria - Dahlia Full Album"` overrides the title entirely, extension included or not. If the resulting file already exists, the run stops before downloading and says so; `--overwrite` is the explicit way past that.

## The honest part

This is not a youtube-dl clone, and it does not extract anything from YouTube itself. Extraction is done by [yt-dlp](https://github.com/yt-dlp/yt-dlp), the maintained fork of youtube-dl, which this program runs as an external tool. YouTube changes how it serves video often enough that keeping up is a project of its own; yt-dlp is that project, and reimplementing it here would only produce a worse copy that breaks sooner.

What this program adds on top is narrow and deliberate: one link in, one file out, at a known size, under a clean name, checked afterwards with ffprobe so the printed length and picture size describe the file that actually arrived.

Only download content you have the right to use. The tool does not judge that; the person pasting the link does.

## Before the first run

Two things have to be installed separately, because both do real work this binary does not duplicate:

- **yt-dlp**, found on PATH or pointed at with `--yt-dlp PATH`. Install it with `pipx install yt-dlp`, `pip install -U yt-dlp`, `brew install yt-dlp` on macOS, or `winget install yt-dlp` on Windows. If it is missing, the program stops and prints those options rather than failing halfway.
- **FFmpeg**, with `ffmpeg` and `ffprobe` on PATH. yt-dlp needs it to merge picture and sound; this program uses ffprobe to verify the result. Without ffprobe the download still completes, unverified, and the output says so.

The binary itself comes from the [Releases page](https://github.com/kelapskelip/album-downloader/releases): Linux, Windows, and macOS builds with a `sha256sums.txt` for checking the download. On Linux and macOS, `chmod +x album-downloader-*` makes it runnable.

Building from source needs Go 1.22 or later and nothing else — standard library only:

```sh
go build -o album-downloader .
./album-downloader --help
```

## Every option

- `--url` — required. A YouTube video link in any of the usual shapes, or a bare video ID.
- `--quality` — `360` by default; also `480`, `720`, `1080`, or `audio`.
- `--output-dir` — where the file goes, created if needed. Defaults to the current folder.
- `--name` — file name to use instead of the cleaned title, without needing the extension.
- `--yt-dlp` — path to the yt-dlp binary, when it is not on PATH.
- `--info` — print the summary and stop, downloading nothing.
- `--overwrite` — replace an existing output file instead of stopping.

## Licence

MIT. See [LICENSE](LICENSE).
