package chatview

import "container/list"

type byteLRUItem[K comparable, V any] struct {
	key   K
	val   V
	bytes int64
}

// byteLRU 是按条数（可选）与字节上限淘汰的非线程安全泛型 LRU 缓存；调用方须自行持有锁。
// order 头部（Front）为最近使用（MRU），尾部（Back）为最久未使用（LRU）。
type byteLRU[K comparable, V any] struct {
	maxEntries int // <= 0 表示不限条数
	maxBytes   int64
	usedBytes  int64
	entries    map[K]*list.Element
	order      *list.List
}

func newByteLRU[K comparable, V any](maxEntries int, maxBytes int64) byteLRU[K, V] {
	return byteLRU[K, V]{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		entries:    map[K]*list.Element{},
		order:      list.New(),
	}
}

func (c *byteLRU[K, V]) MaxEntries() int  { return c.maxEntries }
func (c *byteLRU[K, V]) MaxBytes() int64  { return c.maxBytes }
func (c *byteLRU[K, V]) UsedBytes() int64 { return c.usedBytes }
func (c *byteLRU[K, V]) Len() int         { return c.order.Len() }

func (c *byteLRU[K, V]) Get(key K) (V, bool) {
	el, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*byteLRUItem[K, V]).val, true
}

// Put 写入或更新条目并提升至 MRU 头部。
// size <= 0 时按 1 字节计；size > maxBytes 时删除该键的旧值（不清空其余缓存）并返回 false。
func (c *byteLRU[K, V]) Put(key K, val V, size int64) bool {
	if size <= 0 {
		size = 1
	}
	if size > c.maxBytes {
		c.Delete(key)
		return false
	}
	if el, ok := c.entries[key]; ok {
		it := el.Value.(*byteLRUItem[K, V])
		c.usedBytes -= it.bytes
		it.val = val
		it.bytes = size
		c.usedBytes += size
		c.order.MoveToFront(el)
	} else {
		it := &byteLRUItem[K, V]{key: key, val: val, bytes: size}
		c.entries[key] = c.order.PushFront(it)
		c.usedBytes += size
	}
	for c.order.Len() > 0 && (c.usedBytes > c.maxBytes || (c.maxEntries > 0 && c.order.Len() > c.maxEntries)) {
		c.removeElement(c.order.Back())
	}
	return true
}

func (c *byteLRU[K, V]) Delete(key K) {
	if el, ok := c.entries[key]; ok {
		c.removeElement(el)
	}
}

func (c *byteLRU[K, V]) DeleteFunc(match func(K) bool) {
	for el := c.order.Front(); el != nil; {
		next := el.Next()
		if match(el.Value.(*byteLRUItem[K, V]).key) {
			c.removeElement(el)
		}
		el = next
	}
}

func (c *byteLRU[K, V]) Clear() {
	clear(c.entries)
	c.order.Init()
	c.usedBytes = 0
}

func (c *byteLRU[K, V]) removeElement(el *list.Element) {
	it := el.Value.(*byteLRUItem[K, V])
	c.usedBytes -= it.bytes
	if c.usedBytes < 0 {
		c.usedBytes = 0
	}
	delete(c.entries, it.key)
	c.order.Remove(el)
}
