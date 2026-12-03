package server

import (
	"container/list"
	"sync"

	"go-epub/internal/epub"
)

// chapterCache 章节正文 LRU 缓存。
// 章节纯文本体积小（通常 10~40KB），限制总字节数即可把常驻内存压到可控范围。
type chapterCache struct {
	mu      sync.Mutex
	order   *list.List
	items   map[string]*list.Element
	maxSize int
	size    int
}

type cacheEntry struct {
	key  string
	data *epub.ChapterContent
	size int
}

func newChapterCache(maxSize int) *chapterCache {
	return &chapterCache{
		order:   list.New(),
		items:   make(map[string]*list.Element, 32),
		maxSize: maxSize,
	}
}

func (c *chapterCache) get(key string) (*epub.ChapterContent, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*cacheEntry).data, true
}

func (c *chapterCache) put(key string, data *epub.ChapterContent, size int) {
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

func (c *chapterCache) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.order.Init()
	c.items = make(map[string]*list.Element, 32)
	c.size = 0
}
