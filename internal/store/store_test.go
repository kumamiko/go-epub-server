package store

import (
	"context"
	"database/sql"
	"errors"
	"go-epub/internal/epub"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeAndShelf(t *testing.T) {
	ctx := context.Background()
	name := filepath.Join(t.TempDir(), "data.db")
	db, err := sql.Open("sqlite", name)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(schema, "revision         TEXT    NOT NULL DEFAULT '',", "", 1)
	if old == schema {
		t.Fatal("迁移测试需要旧表")
	}
	if _, err = db.Exec(old); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO books(path,path_key,title,chapter_count,progress_offset,progress_percent,progress_title,opened_at)
VALUES ('a','a','旧书',1,0.35,0.35,'旧章节',100);
INSERT INTO bookmarks(book_id,chapter,offset_v,percent,title,snippet) VALUES (1,0,0.2,0.2,'旧章节','保留原文');`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	oldBook, err := s.Get(ctx, 1)
	if err != nil || oldBook.Title != "旧书" || oldBook.Revision != "" || oldBook.Offset != .35 || oldBook.OpenedAt != 100 || oldBook.ProgressTitle != "旧章节" {
		t.Fatalf("升级失败 %+v %v", oldBook, err)
	}
	previous, err := s.ListBookmarks(ctx, 1)
	if err != nil || len(previous) != 1 || previous[0].Snippet != "保留原文" || previous[0].Offset != .2 {
		t.Fatal("迁移后旧书签不正确", previous, err)
	}
	if err = s.SaveProgress(ctx, 1, 0, 1, 1, "一", true); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveProgress(ctx, 1, 0, .2, .2, "一", false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddBookmark(ctx, &Bookmark{BookID: 1, Title: "一"}); err != nil {
		t.Fatal(err)
	}
	b := &Book{Path: "a", PathKey: "a", Title: "新版", Description: "长简介", Revision: "v2", ChapterCount: 1, Spine: []epub.Chapter{{Href: "a.xhtml", Title: "一"}}, TOC: []epub.TocItem{{Title: "一"}}}
	id, err := s.Upsert(ctx, b)
	if err != nil || id != 1 {
		t.Fatal(id, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Spine != nil || list[0].TOC != nil || list[0].Description != "" || !list[0].Finished || list[0].Offset != .2 {
		t.Fatal("列表字段不正确", err)
	}
	full, err := s.Get(ctx, 1)
	if err != nil || len(full.TOC) != 1 || len(full.Spine) != 1 || full.Revision != "v2" || full.Description == "" {
		t.Fatal("详情字段不正确", err)
	}
	if err = s.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	m, err := s.ListBookmarks(ctx, id)
	if err != nil || len(m) != 0 {
		t.Fatal("书签未级联删除", err)
	}
	if !errors.Is(s.SaveProgress(ctx, 1, 0, 0, 0, "", false), ErrNotFound) {
		t.Fatal("已删除书目不应保存成功")
	}
}
