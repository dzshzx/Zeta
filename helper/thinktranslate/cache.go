package thinktranslate

import (
	"container/list"
	"crypto/sha256"
	"strings"
)

const (
	// DefaultMaxCacheEntries is the maximum number of cached segment translations kept in memory.
	DefaultMaxCacheEntries = 2048
	// DefaultMaxCacheBytes is the maximum aggregate byte size of cached translation values (4 MiB).
	DefaultMaxCacheBytes = 4 << 20
)

type cacheEntry struct {
	key [32]byte
	val string
}

type lruCache struct {
	maxEntries int
	maxBytes   int
	totalBytes int
	ll         *list.List
	entries    map[[32]byte]*list.Element
}

func cacheKey(normLang, reasoningEffort, sourceText string) [32]byte {
	h := sha256.New()
	var buf [256]byte
	writeString := func(s string) {
		for len(s) > 0 {
			n := copy(buf[:], s)
			_, _ = h.Write(buf[:n])
			s = s[n:]
		}
	}
	writeString(normLang)
	buf[0] = 0
	_, _ = h.Write(buf[:1])
	writeString(reasoningEffort)
	buf[0] = 0
	_, _ = h.Write(buf[:1])
	writeString(sourceText)
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}

func newLRUCache(maxEntries, maxBytes int) *lruCache {
	if maxEntries <= 0 {
		maxEntries = DefaultMaxCacheEntries
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxCacheBytes
	}
	return &lruCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ll:         list.New(),
		entries:    make(map[[32]byte]*list.Element),
	}
}

func (c *lruCache) Get(key [32]byte) (string, bool) {
	if elem, ok := c.entries[key]; ok {
		c.ll.MoveToFront(elem)
		return elem.Value.(*cacheEntry).val, true
	}
	return "", false
}

func (c *lruCache) Put(key [32]byte, val string) {
	valLen := len(val)
	if valLen > c.maxBytes {
		return
	}
	val = strings.Clone(val)
	if elem, ok := c.entries[key]; ok {
		ent := elem.Value.(*cacheEntry)
		c.totalBytes += valLen - len(ent.val)
		ent.val = val
		c.ll.MoveToFront(elem)
	} else {
		elem := c.ll.PushFront(&cacheEntry{key: key, val: val})
		c.entries[key] = elem
		c.totalBytes += valLen
	}
	for c.ll.Len() > c.maxEntries || c.totalBytes > c.maxBytes {
		back := c.ll.Back()
		if back == nil {
			break
		}
		ent := back.Value.(*cacheEntry)
		c.ll.Remove(back)
		delete(c.entries, ent.key)
		c.totalBytes -= len(ent.val)
	}
}

func (c *lruCache) Clear() {
	c.ll.Init()
	clear(c.entries)
	c.totalBytes = 0
}

func (c *lruCache) Len() int {
	return c.ll.Len()
}

func (c *lruCache) Bytes() int {
	return c.totalBytes
}
