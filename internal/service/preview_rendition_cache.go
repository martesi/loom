package service

import (
	"container/list"
	"image"
)

const renditionCacheBudget = 32 << 20

type renditionKey struct {
	id          int64
	token       string
	fingerprint string
	tier        int
	video       bool
	original    bool
	epoch       uint64
}

type renditionEntry struct {
	key    renditionKey
	pixels image.Image
	bytes  int
}

// The session owns this cache and fences it by repository lifetime. Pixels
// are shared with the caller; callers must treat them as immutable.
type decodedRenditions struct {
	lru  list.List
	used int
}

func (c *decodedRenditions) get(key renditionKey) image.Image {
	for entry := c.lru.Front(); entry != nil; entry = entry.Next() {
		if item := entry.Value.(renditionEntry); item.key == key {
			c.lru.MoveToFront(entry)
			return item.pixels
		}
	}
	return nil
}

func (c *decodedRenditions) put(key renditionKey, img image.Image) {
	bounds := img.Bounds()
	size := 4 * bounds.Dx() * bounds.Dy()
	if size > renditionCacheBudget || c.get(key) != nil {
		return
	}
	// Tiny decoded files still cost map/list and decoder metadata. Charge
	// a minimum so the byte budget also bounds lookup length.
	size = max(size, 256<<10)
	for c.used+size > renditionCacheBudget {
		c.used -= c.lru.Remove(c.lru.Back()).(renditionEntry).bytes
	}
	c.lru.PushFront(renditionEntry{key, img, size})
	c.used += size
}
