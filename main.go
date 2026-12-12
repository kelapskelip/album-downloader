// album-downloader downloads one full-album video (or just its audio)
// from a YouTube URL, at a size that suits the rest of the workflow:
// 640x360 MP4 by default, ready to feed a slow-mo render, or M4A
// audio ready to split into tracks.
//
// It does not reimplement YouTube extraction. That job belongs to
// yt-dlp, the maintained fork of youtube-dl, which this program
// drives as an external tool — the same way the other tools in this
// family drive FFmpeg. Keeping extraction in yt-dlp means format
// changes on YouTube's side are fixed there, not here.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

type options struct {
	rawURL    string
	quality   string
	outputDir string
	name      string
	ytDLP     string
	overwrite bool
	info      bool
}

func run() error {
	var o options
	fs := flag.NewFlagSet("album-downloader", flag.ContinueOnError)
	fs.StringVar(&o.rawURL, "url", "", "YouTube video URL, or a bare video ID (required)")
	fs.StringVar(&o.quality, "quality", "360", "maximum picture height: 360, 480, 720, 1080, or audio for sound only")
	fs.StringVar(&o.outputDir, "output-dir", ".", "folder the downloaded file goes into")
	fs.StringVar(&o.name, "name", "", "file name to use, without the extension (default: the cleaned video title)")
	fs.StringVar(&o.ytDLP, "yt-dlp", "", "path to the yt-dlp binary (default: look for yt-dlp on PATH)")
	fs.BoolVar(&o.overwrite, "overwrite", false, "replace the output file if it already exists")
	fs.BoolVar(&o.info, "info", false, "print the title, channel, duration, and available heights, then stop")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: album-downloader --url URL [--quality 360|480|720|1080|audio] [--output-dir DIR]\n\n")
		fmt.Fprintf(fs.Output(), "Downloads one YouTube video through yt-dlp, capped at the requested\n")
		fmt.Fprintf(fs.Output(), "height. The default, 360, lands at 640x360 for a 16:9 album — the\n")
		fmt.Fprintf(fs.Output(), "size the slow-mo workflow renders at. Use --quality audio for an\n")
		fmt.Fprintf(fs.Output(), "M4A file with no picture at all.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q; pass the video with --url", fs.Arg(0))
	}
	if strings.TrimSpace(o.rawURL) == "" {
		fs.Usage()
		return fmt.Errorf("--url is required")
	}
	videoURL, err := normaliseYouTubeURL(o.rawURL)
	if err != nil {
		return err
	}
	height, audioOnly, err := parseQuality(o.quality)
	if err != nil {
		return err
	}

	ytDLP, err := findYTDLP(o.ytDLP)
	if err != nil {
		return err
	}

	// Metadata first. It validates the video, gives the title the
	// output file is named after, and lets the overwrite check happen
	// before any bytes are downloaded.
	meta, err := fetchMetadata(ytDLP, videoURL)
	if err != nil {
		return err
	}
	if o.info {
		printInfo(meta)
		return nil
	}

	base := cleanFileName(o.name)
	if base == "" {
		base = cleanFileName(meta.Title)
	}
	if base == "" {
		base = meta.ID
	}
	ext := ".mp4"
	if audioOnly {
		ext = ".m4a"
	}
	if err := os.MkdirAll(o.outputDir, 0o755); err != nil {
		return fmt.Errorf("creating output folder: %w", err)
	}
	outputPath := filepath.Join(o.outputDir, base+ext)
	if _, err := os.Stat(outputPath); err == nil && !o.overwrite {
		return fmt.Errorf("%s already exists; pass --overwrite to replace it", outputPath)
	}

	fmt.Printf("Title:   %s\n", meta.Title)
	if meta.Channel != "" {
		fmt.Printf("Channel: %s\n", meta.Channel)
	}
	if meta.Duration > 0 {
		fmt.Printf("Length:  %s\n", formatDuration(meta.Duration))
	}
	if audioOnly {
		fmt.Println("Saving:  audio only (M4A)")
	} else {
		fmt.Printf("Saving:  video up to %dp (MP4)\n", height)
	}
	fmt.Printf("To:      %s\n\n", outputPath)

	args := downloadArgs(videoURL, outputPath, height, audioOnly, o.overwrite)
	cmd := exec.Command(ytDLP, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("yt-dlp failed: %w", err)
	}

	finalPath, err := locateOutput(outputPath)
	if err != nil {
		return err
	}
	return report(finalPath, meta, audioOnly)
}

// normaliseYouTubeURL accepts the shapes a YouTube link usually
// arrives in — watch, youtu.be, shorts, live, music — plus a bare
// 11-character video ID, and returns one canonical watch URL.
// Anything else is refused here, before yt-dlp is involved, so a
// pasted playlist or a different site fails with a plain message
// instead of a downloader error.
var videoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func normaliseYouTubeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if videoIDPattern.MatchString(raw) {
		return "https://www.youtube.com/watch?v=" + raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("%q is not a YouTube URL or video ID", raw)
	}
	host := strings.ToLower(u.Hostname())
	var id string
	switch host {
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com",
		"youtube-nocookie.com", "www.youtube-nocookie.com":
		switch {
		case u.Path == "/watch":
			id = u.Query().Get("v")
		case strings.HasPrefix(u.Path, "/shorts/"):
			id = strings.TrimPrefix(u.Path, "/shorts/")
		case strings.HasPrefix(u.Path, "/live/"):
			id = strings.TrimPrefix(u.Path, "/live/")
		case strings.HasPrefix(u.Path, "/embed/"):
			id = strings.TrimPrefix(u.Path, "/embed/")
		}
		id = strings.Split(id, "/")[0]
	default:
		return "", fmt.Errorf("%q is not a YouTube URL; this tool only takes youtube.com or youtu.be links", raw)
	}
	if !videoIDPattern.MatchString(id) {
		return "", fmt.Errorf("no video ID found in %q; paste a link to one video, not a playlist or channel", raw)
	}
	return "https://www.youtube.com/watch?v=" + id, nil
}

func parseQuality(q string) (height int, audioOnly bool, err error) {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "audio":
		return 0, true, nil
	case "360", "480", "720", "1080":
		h, _ := strconv.Atoi(q)
		return h, false, nil
	default:
		return 0, false, fmt.Errorf("invalid --quality %q; use 360, 480, 720, 1080, or audio", q)
	}
}

// findYTDLP resolves the yt-dlp binary: an explicit --yt-dlp path if
// given, otherwise PATH. A missing yt-dlp is the most likely first-run
// problem, so the error says how to install it rather than just
// naming what is absent.
func findYTDLP(override string) (string, error) {
	if override != "" {
		if _, err := os.Stat(override); err != nil {
			return "", fmt.Errorf("--yt-dlp %q: %w", override, err)
		}
		return override, nil
	}
	path, err := exec.LookPath("yt-dlp")
	if err != nil {
		return "", fmt.Errorf("yt-dlp was not found on PATH; this tool drives yt-dlp and cannot download without it.\n" +
			"Install it with one of:\n" +
			"  pipx install yt-dlp\n" +
			"  pip install -U yt-dlp\n" +
			"  brew install yt-dlp        (macOS)\n" +
			"  winget install yt-dlp      (Windows)\n" +
			"Then run album-downloader again, or point --yt-dlp at the binary")
	}
	return path, nil
}

type metadata struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Channel  string  `json:"channel"`
	Uploader string  `json:"uploader"`
	Duration float64 `json:"duration"`
	Formats  []struct {
		Height int    `json:"height"`
		Ext    string `json:"ext"`
		Vcodec string `json:"vcodec"`
	} `json:"formats"`
}

func fetchMetadata(ytDLP, videoURL string) (*metadata, error) {
	cmd := exec.Command(ytDLP, "--no-playlist", "--no-warnings", "--dump-json", videoURL)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("yt-dlp could not read that video: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("yt-dlp could not read that video: %w", err)
	}
	var meta metadata
	if err := json.Unmarshal(out, &meta); err != nil {
		return nil, fmt.Errorf("reading yt-dlp metadata: %w", err)
	}
	if meta.Channel == "" {
		meta.Channel = meta.Uploader
	}
	return &meta, nil
}

func printInfo(meta *metadata) {
	fmt.Printf("Title:   %s\n", meta.Title)
	if meta.Channel != "" {
		fmt.Printf("Channel: %s\n", meta.Channel)
	}
	if meta.Duration > 0 {
		fmt.Printf("Length:  %s\n", formatDuration(meta.Duration))
	}
	fmt.Printf("ID:      %s\n", meta.ID)
	heights := map[int]bool{}
	for _, f := range meta.Formats {
		if f.Height > 0 && f.Vcodec != "none" {
			heights[f.Height] = true
		}
	}
	if len(heights) > 0 {
		sorted := make([]int, 0, len(heights))
		for h := range heights {
			sorted = append(sorted, h)
		}
		sort.Ints(sorted)
		labels := make([]string, len(sorted))
		for i, h := range sorted {
			labels[i] = strconv.Itoa(h) + "p"
		}
		fmt.Printf("Heights: %s\n", strings.Join(labels, ", "))
	}
}

// downloadArgs builds the yt-dlp argument list. It is a slice, never
// a shell string, so a title or URL containing quotes or spaces can
// never turn into a second command.
//
// The format selector prefers MP4 video plus M4A audio at or below
// the requested height — the pair that merges into an MP4 without
// re-encoding — and falls back to the best available at that height
// if YouTube does not offer that pair.
func downloadArgs(videoURL, outputPath string, height int, audioOnly, overwrite bool) []string {
	args := []string{"--no-playlist", "--newline"}
	if overwrite {
		args = append(args, "--force-overwrites")
	} else {
		args = append(args, "--no-overwrites")
	}
	if audioOnly {
		args = append(args,
			"--format", "bestaudio[ext=m4a]/bestaudio/best",
			"--extract-audio", "--audio-format", "m4a", "--audio-quality", "0",
		)
	} else {
		format := fmt.Sprintf(
			"bestvideo[height<=%d][ext=mp4]+bestaudio[ext=m4a]"+
				"/best[height<=%d][ext=mp4]"+
				"/bestvideo[height<=%d]+bestaudio"+
				"/best[height<=%d]",
			height, height, height, height)
		args = append(args, "--format", format, "--merge-output-format", "mp4")
	}
	// The output path is given in full, extension included. The file
	// name was cleaned by cleanFileName, so yt-dlp's own filename
	// restrictions are not needed on top.
	args = append(args, "--output", outputPath, videoURL)
	return args
}

// cleanFileName turns a video title (or a --name value) into a file
// name that is safe on Linux, macOS, and Windows: path separators and
// the characters Windows forbids become spaces, runs of whitespace
// collapse, and leading or trailing dots and spaces are trimmed.
// An extension typed by hand is dropped, since the tool adds the
// right one itself.
func cleanFileName(name string) string {
	name = strings.TrimSpace(name)
	for _, ext := range []string{".mp4", ".m4a", ".mp3", ".webm", ".mkv"} {
		if strings.HasSuffix(strings.ToLower(name), ext) {
			name = name[:len(name)-len(ext)]
			break
		}
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case strings.ContainsRune(`/\:*?"<>|`, r), unicode.IsControl(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	cleaned = strings.Trim(cleaned, ". ")
	// Keep the name comfortably inside filesystem limits even for the
	// long, keyword-stuffed titles full albums tend to have.
	if runes := []rune(cleaned); len(runes) > 120 {
		cleaned = strings.TrimSpace(string(runes[:120]))
	}
	return cleaned
}

// locateOutput finds the file yt-dlp actually wrote. It is normally
// exactly the path that was asked for, but a merge or audio
// extraction can settle on a different extension, so the folder is
// checked for the same base name before giving up.
func locateOutput(expected string) (string, error) {
	if info, err := os.Stat(expected); err == nil && info.Size() > 0 {
		return expected, nil
	}
	dir := filepath.Dir(expected)
	base := strings.TrimSuffix(filepath.Base(expected), filepath.Ext(expected))
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if strings.TrimSuffix(name, filepath.Ext(name)) == base && !strings.HasSuffix(name, ".part") {
				candidate := filepath.Join(dir, name)
				if info, err := os.Stat(candidate); err == nil && info.Size() > 0 {
					return candidate, nil
				}
			}
		}
	}
	return "", fmt.Errorf("yt-dlp finished but %s was not created", expected)
}

func report(path string, meta *metadata, audioOnly bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() < 1024 {
		return fmt.Errorf("%s is only %d bytes; the download did not produce a usable file", path, info.Size())
	}
	fmt.Printf("\nDone: %s (%.1f MB)\n", path, float64(info.Size())/(1024*1024))

	// ffprobe is a check, not a requirement: if it is missing the
	// download still counts, it just goes unverified.
	probe, err := probeFile(path)
	if err != nil {
		fmt.Println("Note: ffprobe was not available, so the file was not verified.")
		return nil
	}
	if probe.duration > 0 {
		fmt.Printf("Length: %s", formatDuration(probe.duration))
		if meta.Duration > 0 {
			fmt.Printf(" (listed as %s)", formatDuration(meta.Duration))
		}
		fmt.Println()
	}
	if !audioOnly && probe.width > 0 {
		fmt.Printf("Picture: %dx%d\n", probe.width, probe.height)
	}
	return nil
}

type probeResult struct {
	duration      float64
	width, height int
}

func probeFile(path string) (*probeResult, error) {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(ffprobe, "-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height",
		"-show_entries", "format=duration",
		"-of", "json", path)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, err
	}
	result := &probeResult{}
	result.duration, _ = strconv.ParseFloat(parsed.Format.Duration, 64)
	if len(parsed.Streams) > 0 {
		result.width = parsed.Streams[0].Width
		result.height = parsed.Streams[0].Height
	}
	return result, nil
}

func formatDuration(seconds float64) string {
	total := int(seconds + 0.5)
	h, m, s := total/3600, (total%3600)/60, total%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
