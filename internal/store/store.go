package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // 纯 Go SQLite 驱动，便于交叉编译

	"go-epub/internal/epub"
)

// ErrNotFound 记录不存在
var ErrNotFound = errors.New("记录不存在")

// Book 书籍记录（同时作为 API 输出结构）
type Book struct {
	ID            int64          `json:"id"`
	Path          string         `json:"path"`
	PathKey       string         `json:"-"`
	Title         string         `json:"title"`
	Author        string         `json:"author"`
	Publisher     string         `json:"publisher"`
	Language      string         `json:"language"`
	Description   string         `json:"description"`
	Version       string         `json:"version"`
	Size          int64          `json:"size"`
	MTime         int64          `json:"mtime"`
	ChapterCount  int            `json:"chapterCount"`
	Spine         []epub.Chapter `json:"-"`
	TOC           []epub.TocItem `json:"-"`
	AddedAt       int64          `json:"addedAt"`
	OpenedAt      int64          `json:"openedAt"`
	Chapter       int            `json:"chapter"`
	Offset        float64        `json:"offset"`
	Percent       float64        `json:"percent"`
	ProgressTitle string         `json:"progressTitle"`
	Finished      bool           `json:"finished"`
	Available     bool           `json:"available"`
	// HasCover 不落库：由缩略图文件是否存在决定
	HasCover     bool   `json:"hasCover"`
	CoverPending bool   `json:"coverPending,omitempty"`
	Revision     string `json:"revision,omitempty"`
}

// Bookmark 书签
type Bookmark struct {
	ID        int64   `json:"id"`
	BookID    int64   `json:"bookId"`
	Chapter   int     `json:"chapter"`
	Offset    float64 `json:"offset"`
	Percent   float64 `json:"percent"`
	Title     string  `json:"title"`
	Snippet   string  `json:"snippet"`
	CreatedAt int64   `json:"createdAt"`
}

// Store 数据访问层
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS books (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    path             TEXT    NOT NULL,
    path_key         TEXT    NOT NULL UNIQUE,
    title            TEXT    NOT NULL DEFAULT '',
    author           TEXT    NOT NULL DEFAULT '',
    publisher        TEXT    NOT NULL DEFAULT '',
    language         TEXT    NOT NULL DEFAULT '',
    description      TEXT    NOT NULL DEFAULT '',
    epub_version     TEXT    NOT NULL DEFAULT '',
    size             INTEGER NOT NULL DEFAULT 0,
    mtime            INTEGER NOT NULL DEFAULT 0,
    revision         TEXT    NOT NULL DEFAULT '',
    chapter_count    INTEGER NOT NULL DEFAULT 0,
    spine_json       TEXT    NOT NULL DEFAULT '[]',
    toc_json         TEXT    NOT NULL DEFAULT '[]',
    added_at         INTEGER NOT NULL DEFAULT 0,
    opened_at        INTEGER NOT NULL DEFAULT 0,
    progress_chapter INTEGER NOT NULL DEFAULT 0,
    progress_offset  REAL    NOT NULL DEFAULT 0,
    progress_percent REAL    NOT NULL DEFAULT 0,
    progress_title   TEXT    NOT NULL DEFAULT '',
    progress_at      INTEGER NOT NULL DEFAULT 0,
    finished         INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS bookmarks (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id    INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    chapter    INTEGER NOT NULL DEFAULT 0,
    offset_v   REAL    NOT NULL DEFAULT 0,
    percent    REAL    NOT NULL DEFAULT 0,
    title      TEXT    NOT NULL DEFAULT '',
    snippet    TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_bookmarks_book ON bookmarks(book_id, chapter);
`

// Open 打开（或创建）数据库
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite 单文件写入，控制连接数即可兼顾并发与内存
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(0)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化数据库失败: %w", err)
	}
	// v1.8.x 的秒级 mtime 继续保留，额外记录高精度时间和大小。
	var columns int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('books') WHERE name='revision'").Scan(&columns); err != nil {
		db.Close()
		return nil, err
	}
	if columns == 0 {
		if _, err := db.ExecContext(ctx, "ALTER TABLE books ADD COLUMN revision TEXT NOT NULL DEFAULT ''"); err != nil {
			db.Close()
			return nil, fmt.Errorf("升级书库失败: %w", err)
		}
	}
	return &Store{db: db}, nil
}

// Close 关闭数据库
func (s *Store) Close() error { return s.db.Close() }

const bookColumns = `id, path, path_key, title, author, publisher, language, description, epub_version,
size, mtime, chapter_count, spine_json, toc_json, added_at, opened_at,
progress_chapter, progress_offset, progress_percent, progress_title, finished, revision`

func scanBook(sc interface{ Scan(...any) error }) (*Book, error) {
	var (
		b                  Book
		spineJSON, tocJSON string
		finished           int
	)
	err := sc.Scan(&b.ID, &b.Path, &b.PathKey, &b.Title, &b.Author, &b.Publisher, &b.Language,
		&b.Description, &b.Version, &b.Size, &b.MTime, &b.ChapterCount, &spineJSON, &tocJSON,
		&b.AddedAt, &b.OpenedAt, &b.Chapter, &b.Offset, &b.Percent, &b.ProgressTitle, &finished, &b.Revision)
	if err != nil {
		return nil, err
	}
	b.Finished = finished != 0
	if err := json.Unmarshal([]byte(spineJSON), &b.Spine); err != nil {
		return nil, fmt.Errorf("读取章节索引失败: %w", err)
	}
	if err := json.Unmarshal([]byte(tocJSON), &b.TOC); err != nil {
		return nil, fmt.Errorf("读取目录失败: %w", err)
	}
	return &b, nil
}

// 书架和文件请求不读取章节、目录和长简介。所有排序字段保持兼容。
const shelfColumns = `id,path,title,author,publisher,language,epub_version,size,mtime,chapter_count,
    added_at,opened_at,progress_chapter,progress_offset,progress_percent,progress_title,finished,revision`
const recentOrder = ` ORDER BY CASE WHEN opened_at > 0 THEN opened_at ELSE added_at END DESC, id DESC`

type scanner interface{ Scan(...any) error }

func scanShelf(row scanner) (*Book, error) {
	var b Book
	err := row.Scan(&b.ID, &b.Path, &b.Title, &b.Author, &b.Publisher, &b.Language, &b.Version, &b.Size, &b.MTime, &b.ChapterCount, &b.AddedAt, &b.OpenedAt, &b.Chapter, &b.Offset, &b.Percent, &b.ProgressTitle, &b.Finished, &b.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) List(ctx context.Context) ([]*Book, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+shelfColumns+" FROM books"+recentOrder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Book, 0, 64)
	for rows.Next() {
		b, err := scanShelf(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type Source struct {
	ID             int64
	Path, Revision string
	Size, MTime    int64
	ChapterCount   int
}

const sourceColumns = "id,path,revision,size,mtime,chapter_count"

func scanSource(row scanner) (Source, error) {
	var v Source
	err := row.Scan(&v.ID, &v.Path, &v.Revision, &v.Size, &v.MTime, &v.ChapterCount)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return v, err
}
func (s *Store) Source(ctx context.Context, id int64) (Source, error) {
	return scanSource(s.db.QueryRowContext(ctx, "SELECT "+sourceColumns+" FROM books WHERE id=?", id))
}
func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+sourceColumns+" FROM books ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		v, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) Spine(ctx context.Context, id int64, revision string) ([]epub.Chapter, error) {
	var data []byte
	if err := s.db.QueryRowContext(ctx, "SELECT spine_json FROM books WHERE id=? AND revision=?", id, revision).Scan(&data); err != nil {
		return nil, err
	}
	var out []epub.Chapter
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get 按 ID 获取
func (s *Store) Get(ctx context.Context, id int64) (*Book, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+bookColumns+` FROM books WHERE id = ?`, id)
	b, err := scanBook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// GetByPathKey 按路径指纹获取
func (s *Store) GetByPathKey(ctx context.Context, key string) (*Book, error) {
	return scanShelf(s.db.QueryRowContext(ctx, "SELECT "+shelfColumns+" FROM books WHERE path_key=?", key))
}

// Upsert 写入或更新书籍（按 path_key 去重），返回记录 ID
func (s *Store) Upsert(ctx context.Context, b *Book) (int64, error) {
	spine, err := json.Marshal(b.Spine)
	if err != nil {
		return 0, err
	}
	toc, err := json.Marshal(b.TOC)
	if err != nil {
		return 0, err
	}
	now := b.AddedAt
	if now == 0 {
		now = time.Now().Unix()
	}
	var id int64
	err = s.db.QueryRowContext(ctx, `
INSERT INTO books (path, path_key, title, author, publisher, language, description, epub_version,
  size, mtime, chapter_count, spine_json, toc_json, added_at, opened_at,revision)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?)
ON CONFLICT(path_key) DO UPDATE SET
  path=excluded.path, title=excluded.title, author=excluded.author, publisher=excluded.publisher,
  language=excluded.language, description=excluded.description, epub_version=excluded.epub_version,
  size=excluded.size, mtime=excluded.mtime, chapter_count=excluded.chapter_count,
  spine_json=excluded.spine_json, toc_json=excluded.toc_json,revision=excluded.revision RETURNING id`,
		b.Path, b.PathKey, b.Title, b.Author, b.Publisher, b.Language, b.Description, b.Version,
		b.Size, b.MTime, b.ChapterCount, string(spine), string(toc), now, b.Revision).Scan(&id)
	return id, err
}

// 外键打开 ON DELETE CASCADE，单条语句一并删除书签。
func (s *Store) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SaveProgress 保存阅读进度
func (s *Store) SaveProgress(ctx context.Context, id int64, chapter int, offset, percent float64, title string, finished bool) error {
	fin := 0
	if finished {
		fin = 1
	}
	// finished 一旦置 1 就不再回退：读完后再翻回前面看，不应该把「已读」抹掉
	res, err := s.db.ExecContext(ctx, `UPDATE books SET
		progress_chapter = ?, progress_offset = ?, progress_percent = ?, progress_title = ?,
		progress_at = ?, opened_at = ?, finished = CASE WHEN ? = 1 THEN 1 ELSE finished END
		WHERE id = ?`,
		chapter, offset, percent, title, time.Now().Unix(), time.Now().Unix(), fin, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListBookmarks 列出书签
func (s *Store) ListBookmarks(ctx context.Context, bookID int64) ([]Bookmark, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, book_id, chapter, offset_v, percent, title, snippet, created_at
		FROM bookmarks WHERE book_id = ? ORDER BY chapter ASC, offset_v ASC`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Bookmark, 0, 16)
	for rows.Next() {
		var b Bookmark
		if err := rows.Scan(&b.ID, &b.BookID, &b.Chapter, &b.Offset, &b.Percent, &b.Title, &b.Snippet, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// AddBookmark 新增书签
func (s *Store) AddBookmark(ctx context.Context, b *Bookmark) (int64, error) {
	if b.CreatedAt == 0 {
		b.CreatedAt = time.Now().Unix()
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO bookmarks (book_id, chapter, offset_v, percent, title, snippet, created_at)
		VALUES (?,?,?,?,?,?,?)`, b.BookID, b.Chapter, b.Offset, b.Percent, b.Title, b.Snippet, b.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeleteBookmark 删除书签
func (s *Store) DeleteBookmark(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM bookmarks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMany 批量删除书籍及其书签，返回实际删除条数
func (s *Store) DeleteMany(ctx context.Context, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	deleted := 0
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

// TitleFix 待回填标题的记录
type TitleFix struct {
	ID   int64
	Path string
}

// UntitledBooks 找出标题为空或是占位文案的记录（用于启动时用文件名回填）
func (s *Store) UntitledBooks(ctx context.Context, placeholder string) ([]TitleFix, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, path FROM books WHERE TRIM(title) = '' OR title = ?`, placeholder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TitleFix
	for rows.Next() {
		var it TitleFix
		if err := rows.Scan(&it.ID, &it.Path); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// UpdateTitle 只更新书名
func (s *Store) UpdateTitle(ctx context.Context, id int64, title string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE books SET title = ? WHERE id = ?`, title, id)
	return err
}

// Stats 统计信息
type Stats struct {
	Total     int `json:"total"`
	Reading   int `json:"reading"`
	Finished  int `json:"finished"`
	Bookmarks int `json:"bookmarks"`
}

// Stats 汇总统计
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.db.QueryRowContext(ctx, `SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN finished = 0 AND opened_at > 0 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN finished = 1 THEN 1 ELSE 0 END), 0)
		FROM books`).Scan(&st.Total, &st.Reading, &st.Finished)
	if err != nil {
		return st, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks`).Scan(&st.Bookmarks)
	return st, err
}

// PathKey 生成路径指纹（Windows 下大小写不敏感）
func PathKey(p string) string {
	p = filepath.Clean(p)
	if isWindows() {
		return strings.ToLower(p)
	}
	return p
}

func isWindows() bool {
	return os.PathSeparator == '\\'
}
