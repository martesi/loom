package service

const (
	fileBatchPaths       = 32
	fileBatchBufferBytes = 1 << 20
)

// FileBatchProgress counts files in the current phase, not bytes transferred.
type FileBatchProgress struct {
	Phase string
	Done  int
	Total int
}

func reportFileBatchProgress(update func(FileBatchProgress), phase string, done, total int) {
	if update != nil {
		update(FileBatchProgress{phase, done, total})
	}
}
