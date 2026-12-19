package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"loom/internal/store"
)

const DefaultNativePreviewDiskBudgetBytes int64 = 2_000_000_000

const previewDiskAdmissionTTL = 5 * time.Second

var nativePreviewDiskBudget atomic.Int64

// NativePreviewDiskBudgetBytes is an app preference applied to each repository.
func NativePreviewDiskBudgetBytes() int64 {
	if bytes := nativePreviewDiskBudget.Load(); bytes > 0 {
		return bytes
	}
	return DefaultNativePreviewDiskBudgetBytes
}

// SetNativePreviewDiskBudgetBytes updates the running preference. Apply a
// changed budget to the active repository via PruneNativePreviewDiskCache.
func SetNativePreviewDiskBudgetBytes(bytes int64) {
	if bytes > 0 {
		nativePreviewDiskBudget.Store(bytes)
	}
}

// PruneNativePreviewDiskCache reclaims generated entries in one repository.
// It never runs discovery, refreshes source metadata, or changes memory caches.
func PruneNativePreviewDiskCache(ctx context.Context, repoPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := filepath.Abs(repoPath)
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	if !store.IsRepo(root) {
		return errPreviewSessionMiss
	}
	unlock := lockRenditionRepositoryRead(root)
	defer unlock()
	previewCacheFiles.Lock()
	defer previewCacheFiles.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	repository, err := openConfinedPreview(root)
	if err != nil {
		return err
	}
	defer repository.Close()
	identity, err := purgeDirectoryIdentity(repository.root)
	if err != nil {
		return err
	}
	cache, err := openNativePreviewDisk(root, identity, false)
	if err != nil {
		return err
	}
	defer cache.close()
	_, _, err = cache.reserve(ctx, NativePreviewDiskBudgetBytes(), nativePreviewDiskFile{}, true)
	return err
}

type nativePreviewDisk struct {
	repo string
	dirs [2]*os.Root
}

type nativePreviewDiskFile struct {
	dir   int
	name  string
	tier  int
	bytes int64
	info  os.FileInfo
}

var nativePreviewDiskFolders = [...]string{"thumbs", "previews"}

// Only remember the most recently used repository. Both cache folders have
// immutable published entries; directory changes invalidate the fast path.
// A periodic scan also reconciles other processes and in-place modifications.
var nativePreviewDiskUsage struct {
	repo   string
	dirs   [2]os.FileInfo
	bytes  int64
	writes int

	// A recent inventory can prove an overflowing candidate can't fit
	// even after evicting every existing entry at its tier or higher.
	tierBytes       map[int]int64
	admissionUntil  time.Time
	admissionBudget int64
} // guarded by previewCacheFiles

func openNativePreviewDisk(repo, rootIdentity string, create bool) (*nativePreviewDisk, error) {
	cache := &nativePreviewDisk{repo: repo}
	for i, dir := range nativePreviewDiskFolders {
		pinned, err := openSystemPreviewCache(repo, rootIdentity, dir, create && i == 0)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			cache.close()
			return nil, err
		}
		cache.dirs[i] = pinned
	}
	return cache, nil
}

func (d *nativePreviewDisk) close() {
	for _, dir := range d.dirs {
		if dir != nil {
			_ = dir.Close()
		}
	}
}

func (d *nativePreviewDisk) directories() (infos [2]os.FileInfo, err error) {
	for i, dir := range d.dirs {
		if dir != nil {
			infos[i], err = dir.Stat(".")
			if err != nil {
				return infos, err
			}
		}
	}
	return infos, nil
}

func (d *nativePreviewDisk) remember(bytes int64) {
	nativePreviewDiskUsage.tierBytes = nil
	infos, err := d.directories()
	if err != nil {
		nativePreviewDiskUsage.repo = ""
		return
	}
	nativePreviewDiskUsage.repo = d.repo
	nativePreviewDiskUsage.dirs = infos
	nativePreviewDiskUsage.bytes = bytes
	nativePreviewDiskUsage.writes++
}

func samePreviewDiskDirectories(before, after [2]os.FileInfo) bool {
	for i, current := range after {
		previous := before[i]
		if previous == nil || current == nil {
			if previous != nil || current != nil {
				return false
			}
		} else if !os.SameFile(previous, current) || !previous.ModTime().Equal(current.ModTime()) {
			return false
		}
	}
	return true
}

func (d *nativePreviewDisk) reserve(ctx context.Context, budget int64, pending nativePreviewDiskFile, enforce bool) (int64, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	infos, err := d.directories()
	if err != nil {
		return 0, false, err
	}
	if !enforce && nativePreviewDiskUsage.repo == d.repo && nativePreviewDiskUsage.writes < 256 &&
		samePreviewDiskDirectories(infos, nativePreviewDiskUsage.dirs) {
		free := budget - nativePreviewDiskUsage.bytes
		if pending.bytes <= free {
			return nativePreviewDiskUsage.bytes, true, nil
		}
		if free >= 0 && nativePreviewDiskUsage.admissionBudget == budget &&
			time.Now().Before(nativePreviewDiskUsage.admissionUntil) && nativePreviewDiskUsage.tierBytes != nil {
			var reclaimable int64
			for tier, size := range nativePreviewDiskUsage.tierBytes {
				if tier >= pending.tier {
					reclaimable += size
				}
			}
			if pending.bytes-free > reclaimable {
				return nativePreviewDiskUsage.bytes, false, nil
			}
		}
	}
	nativePreviewDiskUsage.repo = ""
	nativePreviewDiskUsage.writes = 0
	entries, bytes, err := d.entries(ctx)
	if err != nil {
		return 0, false, err
	}
	admit := pending.bytes > 0 && pending.bytes <= budget
	if admit {
		entries = append(entries, pending)
		bytes += pending.bytes
	}
	evicted := false
	if bytes > budget {
		sort.Slice(entries, func(i, j int) bool {
			a, b := entries[i], entries[j]
			if a.tier != b.tier {
				return a.tier > b.tier
			}
			if a.info == nil || b.info == nil {
				return a.info != nil // The incoming entry is the newest in its tier.
			}
			if !a.info.ModTime().Equal(b.info.ModTime()) {
				return a.info.ModTime().Before(b.info.ModTime())
			}
			if a.dir != b.dir {
				return a.dir < b.dir
			}
			return a.name < b.name
		})
		// Plan before deleting. If a new high-tier entry would itself
		// be evicted, don't delete otherwise admissible older entries.
		for remaining, i := bytes, 0; remaining > budget; i++ {
			entry := entries[i]
			if entry.info == nil {
				admit = false
				bytes -= pending.bytes
				break
			}
			remaining -= entry.bytes
		}
		for _, entry := range entries {
			if bytes <= budget {
				break
			}
			if entry.info == nil {
				continue
			}
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
			if err := d.remove(entry); err != nil && !os.IsNotExist(err) {
				return 0, false, err
			}
			evicted = true
			bytes -= entry.bytes
		}
	}
	if admit {
		bytes -= pending.bytes
	}
	d.remember(bytes)
	if !evicted && nativePreviewDiskUsage.repo == d.repo && samePreviewDiskDirectories(infos, nativePreviewDiskUsage.dirs) {
		nativePreviewDiskUsage.tierBytes = make(map[int]int64, 4)
		for _, entry := range entries {
			if entry.info != nil {
				nativePreviewDiskUsage.tierBytes[entry.tier] += entry.bytes
			}
		}
		nativePreviewDiskUsage.admissionBudget = budget
		nativePreviewDiskUsage.admissionUntil = time.Now().Add(previewDiskAdmissionTTL)
	}
	return bytes, admit, nil
}

func (d *nativePreviewDisk) entries(ctx context.Context) (entries []nativePreviewDiskFile, bytes int64, err error) {
	for i, dir := range d.dirs {
		if dir == nil {
			continue
		}
		list, err := dir.Open(".")
		if err != nil {
			return nil, 0, err
		}
		defer list.Close()
		for {
			batch, err := list.ReadDir(256)
			if err != nil && err != io.EOF {
				return nil, 0, err
			}
			for _, entry := range batch {
				if err := ctx.Err(); err != nil {
					return nil, 0, err
				}
				name := entry.Name()
				if !entry.Type().IsRegular() {
					continue
				}
				tier := nativePreviewDiskTier(name)
				if tier == 0 {
					continue
				}
				info, err := nativeBudgetFileInfo(dir, name)
				if os.IsNotExist(err) || errors.Is(err, errInvalidPreviewFile) {
					continue
				}
				if err != nil {
					return nil, 0, err
				}
				entries = append(entries, nativePreviewDiskFile{i, name, tier, info.Size(), info})
				bytes += info.Size()
			}
			if err == io.EOF {
				break
			}
		}
	}
	return entries, bytes, nil
}

func nativePreviewDiskTier(name string) int {
	idText, rest, _ := strings.Cut(name, "-")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 || !isPurgePreviewName(name, id) {
		return 0
	}
	tier, _, _ := strings.Cut(rest, "-")
	value, _ := strconv.Atoi(tier)
	return value
}

// Use the existing no-follow, single-link source proof without reading bytes.
func nativeBudgetFileInfo(dir *os.Root, name string) (os.FileInfo, error) {
	named, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !named.Mode().IsRegular() {
		return nil, errInvalidPreviewFile
	}
	file, err := openRenditionSource(&confinedPreview{root: dir, path: dir.Name()}, name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	if !samePreviewFileVersion(named, info) {
		return nil, errInvalidPreviewFile
	}
	return info, nil
}

func (d *nativePreviewDisk) remove(entry nativePreviewDiskFile) error {
	dir := d.dirs[entry.dir]
	info, err := nativeBudgetFileInfo(dir, entry.name)
	if err != nil {
		return err
	}
	if !samePreviewFileVersion(info, entry.info) {
		return errInvalidPreviewFile
	}
	return dir.Remove(entry.name)
}
