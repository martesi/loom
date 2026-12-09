package media

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Dimensions struct {
	Width  int
	Height int
}

type TranscodeOptions struct {
	Quality   int
	MaxWidth  int
	MaxHeight int
}

type Processor interface {
	Thumbnail(srcPath, destPath string, isVideo bool) (Dimensions, error)
	Preview(ctx context.Context, srcPath, destPath string, maxWidth int, isVideo bool) error
	Transcode(srcPath, destPath string, options TranscodeOptions) error
}

type FFmpegProcessor struct{}

func (FFmpegProcessor) Thumbnail(srcPath, destPath string, isVideo bool) (Dimensions, error) {
	dimensions, err := probeDimensions(srcPath)
	if err != nil {
		return Dimensions{}, fmt.Errorf("probe dimensions: %w", err)
	}

	args := []string{"-y"}
	if isVideo {
		midpoint, err := probeMidpoint(srcPath)
		if err != nil {
			return Dimensions{}, fmt.Errorf("probe duration: %w", err)
		}
		args = append(args, "-ss", fmt.Sprintf("%.3f", midpoint))
	}
	args = append(args,
		"-i", srcPath,
		"-vf", "scale=320:-2:force_original_aspect_ratio=decrease",
		"-frames:v", "1",
		"-c:v", "libaom-av1",
		"-crf", "32",
		"-b:v", "0",
		"-still-picture", "1",
		destPath,
	)
	if err := runFFmpeg(args...); err != nil {
		return Dimensions{}, err
	}
	return dimensions, nil
}

func (FFmpegProcessor) Preview(ctx context.Context, srcPath, destPath string, maxWidth int, isVideo bool) error {
	return renderPreview(ctx, srcPath, destPath, maxWidth, isVideo, nil)
}

// PreviewStaged renders an isolated local copy. Exclude playlist and image
// sequence demuxers, and never follow secondary inputs.
func (FFmpegProcessor) PreviewStaged(ctx context.Context, srcPath, destPath string, maxWidth int, isVideo bool) error {
	format := ""
	switch strings.ToLower(filepath.Ext(srcPath)) {
	case ".png":
		format = "png_pipe"
	case ".jpg", ".jpeg":
		format = "jpeg_pipe"
	case ".webp":
		format = "webp_pipe"
	case ".bmp":
		format = "bmp_pipe"
	case ".tif", ".tiff":
		format = "tiff_pipe"
	case ".gif":
		format = "gif"
	case ".avif", ".mp4", ".mov":
		format = "mov"
	case ".webm", ".mkv":
		format = "matroska"
	case ".avi":
		format = "avi"
	default:
		return fmt.Errorf("unsupported rendition input")
	}
	input := []string{"-protocol_whitelist", "file", "-f", format, "-max_pixels", "67108864"}
	if format == "mov" {
		input = append(input, "-enable_drefs", "0")
	}
	return renderPreview(ctx, srcPath, destPath, maxWidth, isVideo, input)
}

func renderPreview(ctx context.Context, srcPath, destPath string, maxWidth int, isVideo bool, input []string) error {
	if maxWidth != 320 && maxWidth != 640 && maxWidth != 1280 && maxWidth != 2048 {
		return fmt.Errorf("unsupported preview width %d", maxWidth)
	}
	args := []string{"-y"}
	if isVideo {
		midpoint, err := probeMidpointContext(ctx, srcPath, input...)
		if err != nil {
			return fmt.Errorf("probe duration: %w", err)
		}
		args = append(args, "-ss", fmt.Sprintf("%.3f", midpoint))
	}
	args = append(args, input...)
	args = append(args, "-i", srcPath, "-vf", previewScale(maxWidth),
		"-frames:v", "1", "-c:v", "libwebp", "-quality", "70", destPath)
	if len(input) != 0 {
		return runFFmpegCommand(exec.CommandContext(ctx, "ffmpeg", append([]string{"-nostdin", "-loglevel", "error"}, args...)...), previewPNGEnv(os.Environ()))
	}
	return runFFmpegContext(ctx, args...)
}

func previewScale(maxWidth int) string {
	return fmt.Sprintf("scale='min(iw,%d)':'min(ih,4096)':force_original_aspect_ratio=decrease", maxWidth)
}

func (FFmpegProcessor) Transcode(srcPath, destPath string, options TranscodeOptions) error {
	return transcode(context.Background(), srcPath, destPath, options, nil)
}

// TranscodeStillImage accepts a staged PNG, JPEG, or WebP, not containers that
// can reference other files or network URLs.
func (FFmpegProcessor) TranscodeStillImage(ctx context.Context, srcPath, destPath string, options TranscodeOptions) error {
	input := []string{"-protocol_whitelist", "file", "-format_whitelist", "png_pipe,jpeg_pipe,webp_pipe"}
	return transcode(ctx, srcPath, destPath, options, input)
}

func transcode(ctx context.Context, srcPath, destPath string, options TranscodeOptions, input []string) error {
	args := append([]string{"-y"}, input...)
	args = append(args, "-i", srcPath, "-map_metadata", "0")
	if filter := scaleFilter(options.MaxWidth, options.MaxHeight); filter != "" {
		args = append(args, "-vf", filter)
	}
	quality := options.Quality
	if quality <= 0 {
		quality = 60
	}
	if quality > 100 {
		quality = 100
	}
	switch strings.ToLower(filepath.Ext(destPath)) {
	case ".avif":
		crf := 63 - quality*63/100
		args = append(args,
			"-frames:v", "1",
			"-c:v", "libaom-av1",
			"-crf", strconv.Itoa(crf),
			"-b:v", "0",
			"-still-picture", "1",
		)
	case ".webp":
		args = append(args, "-frames:v", "1", "-quality", strconv.Itoa(quality))
	case ".jpg", ".jpeg":
		qscale := 31 - quality*29/100
		args = append(args, "-frames:v", "1", "-q:v", strconv.Itoa(qscale))
	case ".png":
		args = append(args, "-frames:v", "1", "-compression_level", "9")
	}
	args = append(args, destPath)
	return runFFmpegContext(ctx, args...)
}

func scaleFilter(maxWidth, maxHeight int) string {
	switch {
	case maxWidth > 0 && maxHeight > 0:
		return fmt.Sprintf("scale='min(iw,%d)':'min(ih,%d)':force_original_aspect_ratio=decrease", maxWidth, maxHeight)
	case maxWidth > 0:
		return fmt.Sprintf("scale='min(iw,%d)':-2", maxWidth)
	case maxHeight > 0:
		return fmt.Sprintf("scale=-2:'min(ih,%d)'", maxHeight)
	default:
		return ""
	}
}

func runFFmpeg(args ...string) error {
	return runFFmpegContext(context.Background(), args...)
}

func runFFmpegContext(ctx context.Context, args ...string) error {
	return runFFmpegCommand(exec.CommandContext(ctx, "ffmpeg", args...), nil)
}

func runFFmpegCommand(cmd *exec.Cmd, env []string) error {
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, stderr.String())
	}
	return nil
}

func probeDimensions(path string) (Dimensions, error) {
	return probeDimensionsContext(context.Background(), path)
}

func probeDimensionsContext(ctx context.Context, path string) (Dimensions, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height", "-of", "csv=s=x:p=0", path).Output()
	if err != nil {
		return Dimensions{}, err
	}
	// ffprobe joins csv fields with the separator and can emit a trailing
	// one when the stream carries side data (e.g. EXIF: "2560x1440x"), so
	// trim it before splitting or the height parse fails.
	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(strings.TrimSuffix(line, "x"), "x", 2)
	if len(parts) != 2 {
		return Dimensions{}, fmt.Errorf("unexpected ffprobe output: %q", out)
	}
	width, err := strconv.Atoi(parts[0])
	if err != nil {
		return Dimensions{}, err
	}
	height, err := strconv.Atoi(parts[1])
	if err != nil {
		return Dimensions{}, err
	}
	return Dimensions{Width: width, Height: height}, nil
}

// ProbeDimensions reads source dimensions without generating a rendition.
func ProbeDimensions(path string) (Dimensions, error) { return probeDimensions(path) }

func probeMidpoint(path string) (float64, error) {
	return probeMidpointContext(context.Background(), path)
}

func probeMidpointContext(ctx context.Context, path string, input ...string) (float64, error) {
	args := append([]string{"-v", "error"}, input...)
	args = append(args, "-show_entries", "format=duration", "-of", "csv=p=0", path)
	cmd := exec.CommandContext(ctx, "ffprobe", args...)
	if len(input) > 0 {
		cmd.Env = previewPNGEnv(os.Environ())
	}
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, err
	}
	return duration / 2, nil
}
