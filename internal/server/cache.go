package server

import (
	"container/list"
	"strconv"
	"strings"
	"sync"
)

// chapterCache 章节正文 LRU 缓存。
// 缓存可直接发送的 JSON，按底层切片容量、键名和估算的节点开销计费。
type chapterCache struct {
	mu      sync.Mutex
	order   *list.List
	items   map[string]*list.Element
	maxSize int
	size    int
}

type cacheEntry struct {
	key  string
	data []byte
	size int
}

func newChapterCache(maxSize int) *chapterCache {
	return &chapterCache{
		order:   list.New(),
		items:   make(map[string]*list.Element, 32),
		maxSize: maxSize,
	}
}

func (c *chapterCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*cacheEntry).data, true
}

func (c *chapterCache) put(key string, data []byte) {
	size := len(key) + cap(data) + 128
	if c.maxSize <= 0 || size > c.maxSize/2 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&cacheEntry{key: key, data: data, size: size})
	c.items[key] = el
	c.size += size
	for c.size > c.maxSize {
		last := c.order.Back()
		if last == nil {
			break
		}
		item := last.Value.(*cacheEntry)
		c.order.Remove(last)
		delete(c.items, item.key)
		c.size -= item.size
	}
}

func (c *chapterCache) removeBook(id int64) {
	prefix := strconv.FormatInt(id, 10) + ":"
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, el := range c.items {
		if strings.HasPrefix(key, prefix) {
			c.size -= el.Value.(*cacheEntry).size
			c.order.Remove(el)
			delete(c.items, key)
		}
	}
}
