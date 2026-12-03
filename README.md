# go-epub

一个**单文件**的本地 EPUB 书库与阅读服务：Go 后端 + Vite/Nuxt UI 前端，前端产物直接编译进可执行文件，双击即可用。

> 设计前提：书籍文件**不复制、不搬迁**。服务只把服务器上已有 EPUB 的路径登记进 SQLite，正文按需从原文件流式读取。

```
  浏览器  ──HTTP──►  go-epub 单文件可执行程序
   │                  ├─ 内嵌前端（web/dist，go:embed）
   │                  ├─ SQLite     书籍 / 阅读进度 / 书签
   │                  └─ EPUB 解析  按需读取原文件，不复制不搬迁
   │
   └─ localStorage   排版设置（只存本机，不跨设备；可导出/导入 JSON）
```

## 效果图

### chrome下打开

主页|阅读页|设置页
-|-|-
![主页](./screenshot/go-epub-home.jpg)|![阅读页](./screenshot/go-epub-readpage.jpg)|![设置页](./screenshot/go-epub-settings.jpg)

## 快速开始

```bash
# Linux
./go-epub-linux-amd64

# Windows（双击或命令行）
go-epub-windows-amd64.exe
```

启动后打开 <http://127.0.0.1:8420>，点击右上角「添加图书」→「批量扫描」，填入你的 EPUB 目录即可。

### 命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `:8420` | 监听地址，如 `127.0.0.1:9000`、`:80` |
| `-data` | 可执行文件同级 `data/` | 数据目录（存放 SQLite 数据库） |
| `-cache` | `12` | 章节正文缓存上限（MB），调小可进一步省内存 |
| `-memlimit` | `0` | Go 软内存上限（MB），0 表示不限制 |
| `-version` | | 打印版本信息 |

环境变量 `GO_EPUB_DATA` 可替代 `-data`。

## 目录结构

```
go-epub/
├── main.go                     启动、参数、embed 前端、优雅关闭
├── internal/
│   ├── epub/                   EPUB 解析（OPF / NCX / nav / 纯文本抽取）
│   │   ├── epub.go             结构解析、目录映射
│   │   ├── text.go             HTML → 段落（tokenizer 流式，不建 DOM）
│   │   └── epub_test.go        解析与抽取的单元测试
│   ├── store/store.go          SQLite：书籍、进度、书签
│   └── server/                 HTTP：路由、API、静态资源、目录浏览
└── web/                        Vite + Vue 3 + Nuxt UI 3 + Tailwind 4
    ├── src/pages/              Library / Reader / Settings
    ├── src/components/         书卡、封面色块、排版面板、添加弹窗
    │   ├── AppButton.vue       全站唯一按钮（primary/default/ghost/subtle/danger）
    │   ├── AppSwitch.vue       全站唯一开关
    │   ├── AppModal.vue        统一弹窗外壳（遮罩/圆角/阴影）
    │   └── ConfirmDialog.vue   统一二次确认框
    ├── src/assets/main.css     设计 token + 控件层（.ctl/.input/.seg/.panel…）
    └── dist/                   构建产物（被 go:embed 打包进二进制）
```

## 数据与文件

| 位置 | 内容 |
| --- | --- |
| `data/go-epub.db` | SQLite（WAL）：书籍元数据、spine/目录 JSON、阅读进度、书签 |
| 浏览器 `localStorage["go-epub:settings"]` | 排版设置（字体/主题/间距/版心），不跨设备 |

书籍文件本身保持原位，只保存绝对路径（Windows 下大小写不敏感去重）。

## API 一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/books` | 书列表（含进度、可用性） |
| POST | `/api/books` | 按路径登记 `{"path": "/abs/book.epub"}` |
| POST | `/api/books/scan` | 扫描目录 `{"dir": "...", "recursive": true}` |
| POST | `/api/books/refresh` | 检查全部文件变更并重新解析 |
| POST | `/api/books/batch-delete` | 批量移除 `{"ids":[1,2,3]}` |
| GET | `/api/books/{id}` | 详情（chapters + toc） |
| DELETE | `/api/books/{id}` | 移除登记 |
| POST | `/api/books/{id}/refresh` | 重新解析单本 |
| GET | `/api/books/{id}/chapter?index=N` | 章节正文（文本段落 + 图片引用） |
| GET | `/api/books/{id}/asset?path=OEBPS/images/a.jpg` | 取出压缩包内的图片等资源（支持 ETag / Range） |
| GET | `/api/books/{id}/cover` | 封面缩略图（JPEG，无封面返回 404） |
| PUT/POST | `/api/books/{id}/progress` | 保存进度（两种方法等价） |
| GET/POST | `/api/books/{id}/bookmarks` | 书签列表 / 新增 |
| DELETE | `/api/bookmarks/{id}` | 删除书签 |
| GET | `/api/fs?path=` | 浏览服务器目录（仅目录 + .epub） |
| GET | `/api/meta` `/api/stats` | 运行信息、统计与内存占用 |

## 内存与性能设计

- **不整本载入**：`zip.NewReader` 只读中央目录，正文按章节单独解压读取，单文件上限 8 MB 防炸。
- **流式抽取**：`x/net/html` tokenizer 逐 token 处理，不构建 DOM；只保留纯文本段落。
- **LRU 章节缓存**：默认 12 MB 上限、按字节淘汰，缓存键含文件 mtime，文件一变即失效。
- **封面按需生成、落盘复用**：导入单本时同步生成（用户加完立刻能看到），批量扫描则后台补齐；原图不驻留内存，解码后的位图用完即弃。书架卡片带着 `mtime` 请求，换书后自动拿新图。
- **封面解码的内存控制**：缩放走"逐级 1/3 递减 + CatmullRom 收尾"，避免为一张 3000px 的图留一张 12MB 的中间位图；每张生成完调用 `debug.FreeOSMemory()` 把临时内存还给系统，否则 Go 会让 RSS 一直停在峰值上。原图上限 2500 万像素（约 37MB 的 YCbCr），超过直接跳过。
- **图片不缓存**：`/api/books/{id}/asset` 每次从压缩包解出后直接写回响应，用完即弃；服务端不保留图片，靠浏览器 HTTP 缓存（`ETag` + `max-age`）避免重复解压。单张上限 24 MB。
- **静态资源预压缩**：启动时一次性读入内存并按需 gzip，运行时零磁盘 IO、零重复压缩。
- **SQLite 调优**：WAL + `synchronous=NORMAL` + 连接数限制 4，避免多余缓冲。
- **列表瘦身**：`/api/books` 不返回简介与 spine，只给书架渲染需要的字段。
- **可观测**：`/api/stats` 返回堆内存与 goroutine 数，书架页脚直接展示。

实测（3 本书、连续 360 次章节读取）：RSS 约 16 MB → 24 MB，堆分配稳定在 3 MB 左右。

封面实测（20 本，3000×4000 的扫描件）：

| 指标 | 优化前 | 优化后 |
|---|---|---|
| 峰值 RSS | 62 MB | 45 MB |
| 处理完的稳态 RSS | 62 MB | 19 MB（基线 18.7） |
| 单张耗时 | 51 ms | 166 ms（含归还内存） |

缩略图规格为 400×600（约 24–90 KB/张，书架按需懒加载），2x 屏上也不发虚。

常见尺寸（1200×1800）代价小得多：6 张跑完峰值 24 MB、稳态 17.7 MB，几乎可以忽略。

图片实测（含 4 张图、最大 2600×3400 的 EPUB）：空载 RSS 19.8 MB、堆 2.3 MB；串行拉 60 次图片后 RSS 25.2 MB、堆 2.1 MB，与拉图前基本持平。只有 40 张图**并发**解压的极端场景才会瞬时冲到 52 MB 峰值，请求结束即回落。

## 从源码构建

```bash
./build.sh          # 前端 npm build + 三平台交叉编译，产物在 dist/
```

依赖：Go 1.26+、Node 20+。SQLite 使用纯 Go 实现（`modernc.org/sqlite`），因此 `CGO_ENABLED=0` 即可交叉编译出静态单文件，无需任何运行时依赖。

单个平台手动构建：

```bash
cd web && npm install && npm run build && cd ..
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o go-epub .
```

## 已知取舍

- 章节以 EPUB 的 spine 为单位。部分电子书把多章合并在一个 XHTML 里（如古登堡版本），此时切章粒度较粗，目录锚点仍可精确定位到段落。
- 图片全部忽略（按需求），因此图文书会有留白缺失，但不影响文字阅读。
- 仅绑定一个数据目录，不支持多用户/权限体系，适合个人或内网使用。
- 排版设置不跨设备同步（这是刻意的：手机与桌面字号/版心本就该不同）。需要迁移时用设置页的「导出 / 导入」。
