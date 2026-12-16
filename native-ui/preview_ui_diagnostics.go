package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"syscall"

	"loom/internal/service"
)

type previewErrorCategory uint8

const (
	previewErrorOther previewErrorCategory = iota
	previewErrorCanceled
	previewErrorDeadline
	previewErrorMissing
	previewErrorPermission
	previewErrorClosed
	previewErrorCategoryCount
)

func classifyPreviewError(err error) previewErrorCategory {
	switch {
	case errors.Is(err, context.Canceled):
		return previewErrorCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return previewErrorDeadline
	case errors.Is(err, os.ErrNotExist):
		return previewErrorMissing
	case errors.Is(err, os.ErrPermission):
		return previewErrorPermission
	case errors.Is(err, os.ErrClosed):
		return previewErrorClosed
	default:
		return previewErrorOther
	}
}

func (c previewErrorCategory) String() string {
	switch c {
	case previewErrorCanceled:
		return "canceled"
	case previewErrorDeadline:
		return "deadline"
	case previewErrorMissing:
		return "missing"
	case previewErrorPermission:
		return "permission"
	case previewErrorClosed:
		return "closed"
	default:
		return "other"
	}
}

type previewDiagnosticOperation uint8

const (
	previewDiagnosticLookup previewDiagnosticOperation = iota
	previewDiagnosticOpen
	previewDiagnosticSessionClose
)

func (o previewDiagnosticOperation) String() string {
	switch o {
	case previewDiagnosticOpen:
		return "session_open"
	case previewDiagnosticSessionClose:
		return "session_close"
	default:
		return "lookup"
	}
}

// This structure stores only fixed-size counters. It never retains error
// values, messages, filesystem paths, or caller-owned objects.
type previewDiagnostics struct {
	totalFailures        uint64
	lookupFailures       uint64
	cleanupFailures      uint64
	sessionOpenFailures  uint64
	sessionCloseFailures uint64
	byCategory           [previewErrorCategoryCount]uint64
}

func (d *previewDiagnostics) add(operation previewDiagnosticOperation, category previewErrorCategory, cleanup bool) {
	d.totalFailures++
	d.byCategory[category]++
	switch operation {
	case previewDiagnosticOpen:
		d.sessionOpenFailures++
	case previewDiagnosticSessionClose:
		d.sessionCloseFailures++
	default:
		d.lookupFailures++
		if cleanup {
			d.cleanupFailures++
		}
	}
}

func (d previewDiagnostics) err() error {
	if d.totalFailures == 0 {
		return nil
	}
	return previewShutdownError{diagnostics: d}
}

type previewShutdownError struct{ diagnostics previewDiagnostics }

func (e previewShutdownError) Error() string {
	d := e.diagnostics
	return fmt.Sprintf("native preview shutdown failures: session_close=%d cleanup=%d lookup=%d session_open=%d total=%d categories(other=%d,canceled=%d,deadline=%d,missing=%d,permission=%d,closed=%d)",
		d.sessionCloseFailures, d.cleanupFailures, d.lookupFailures, d.sessionOpenFailures, d.totalFailures,
		d.byCategory[previewErrorOther], d.byCategory[previewErrorCanceled], d.byCategory[previewErrorDeadline],
		d.byCategory[previewErrorMissing], d.byCategory[previewErrorPermission], d.byCategory[previewErrorClosed])
}

func (p *desktopPreview) recordFailure(_ previewIdentity, result service.PreviewResult, err error) {
	if result.Outcome != service.PreviewFailed {
		return
	}
	p.recordDiagnostic(previewDiagnosticLookup, err, result.CleanupFailed)
}

// No error messages or wrapped strings: they may contain source paths or
// stderr. Only typed numeric and fixed causes cross this log boundary.
func previewDiagnosticError(err error) string {
	var exit *exec.ExitError
	var errno syscall.Errno
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "executable_missing"
	case errors.As(err, &exit) && exit.ProcessState != nil:
		return fmt.Sprintf("process_exit_%d", exit.ExitCode())
	case errors.As(err, &errno):
		return fmt.Sprintf("os_errno_%d", uint64(errno))
	case err == nil:
		return "none"
	default:
		return classifyPreviewError(err).String()
	}
}

func (p *desktopPreview) recordCanvasLookupFailure(request service.PreviewRequest, result service.PreviewResult, err error) {
	category := classifyPreviewError(err)
	log.Printf("native preview failure operation=lookup surface=canvas image_id=%d tier=%d request_id=%d version=%d category=%s cleanup=%t fallback=%t %s error=%s",
		request.ImageID, request.Tier, request.RequestID, request.Version, category, result.CleanupFailed, result.Outcome == service.PreviewReady, result.Diagnostic, previewDiagnosticError(err))
	if result.Outcome == service.PreviewFailed || result.CleanupFailed {
		p.mu.Lock()
		p.diagnostics.add(previewDiagnosticLookup, category, result.CleanupFailed)
		p.mu.Unlock()
	}
}

func (p *desktopPreview) recordDiagnostic(operation previewDiagnosticOperation, err error, cleanup bool) {
	category := classifyPreviewError(err)
	log.Printf("native preview failure operation=%s category=%s cleanup=%t", operation, category, cleanup)
	p.mu.Lock()
	p.diagnostics.add(operation, category, cleanup)
	p.mu.Unlock()
}
