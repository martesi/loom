package media

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// PreviewPNG uses the Wails/libwebp still-image rendition settings but receives
// only already validated bytes. Neither the source nor destination is a path.
func (FFmpegProcessor) PreviewPNG(ctx context.Context, png []byte, width, outputLimit int) ([]byte, error) {
	if (width != 320 && width != 640) || outputLimit <= 0 {
		return nil, errors.New("invalid scanned PNG rendition bounds")
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error",
		"-protocol_whitelist", "pipe", "-f", "png_pipe", "-threads", "1", "-i", "pipe:0",
		"-filter_threads", "1", "-vf", previewScale(width), "-frames:v", "1",
		"-c:v", "libwebp", "-quality", "70", "-threads", "1", "-f", "webp", "pipe:1")
	cmd.Env = previewPNGEnv(cmd.Environ())
	cmd.Stdin = bytes.NewReader(png)
	cmd.WaitDelay = time.Second
	var output previewOutput
	output.limit = outputLimit
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return output.buffer.Bytes(), nil
}

// FFmpeg treats FFREPORT like a request to write a report even without -report.
func previewPNGEnv(env []string) []string {
	return slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(name, "FFREPORT")
	})
}

type previewOutput struct {
	buffer bytes.Buffer
	limit  int
}

func (w *previewOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buffer.Len() {
		return 0, errors.New("encoded PNG preview exceeds its byte limit")
	}
	return w.buffer.Write(p)
}
