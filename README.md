# go-epub

在电脑或 NAS 上运行一个程序，用浏览器阅读本地 EPUB。书留在原目录，手机和电脑共用书架、进度和书签。

[下载 Windows、Linux、macOS 和 FreeBSD 版本](https://github.com/kumamiko/go-epub-server/releases)

![书架，可继续阅读、搜索图书或按阅读状态筛选](screenshot/go-epub-home.jpg)

## 快速开始

1. 下载并解压对应平台的压缩包。Windows 下双击 `go-epub.exe`，其他系统在终端运行 `./go-epub`。
2. 用浏览器打开 [本机书架](http://127.0.0.1:8420)，点击「添加图书」选择 EPUB，或用「批量扫描」导入整个目录。
3. 手机连入同一局域网，打开启动窗口显示的局域网地址即可继续阅读。

> [!IMPORTANT]
> 默认允许局域网访问，无需登录，请仅在可信网络中使用。若只在本机阅读，请加上启动参数 `-addr 127.0.0.1:8420`。

## 阅读

简洁排版可调整字体、行距和缩进。原书排版保留书内样式、插图、脚注和注音。默认分页，关闭「阅读设置 → 分页阅读」即可连续滚动。

| 原书排版 | 阅读设置 |
| :---: | :---: |
| [![原书排版、注音和分页](screenshot/go-epub-readpage.jpg)](screenshot/go-epub-readpage.jpg) | [![主题、字体和实时预览](screenshot/go-epub-settings.jpg)](screenshot/go-epub-settings.jpg) |

书架按 `/` 或 `Ctrl+K` 搜索。分页时用滚轮、左右键或左右滑动翻页，`Shift + ← / →` 切章，`B` 添加书签。点击插图后可用滚轮缩放。

<details>
<summary>从源码构建与发布</summary>

使用 Go 1.26 和 Node.js 24，在项目根目录执行以下命令。

```sh
(cd web && npm ci && npm run build)
go build -trimpath .
```

[发布工作流](.github/workflows/release.yml) 仅在推送 Git 标签时运行。测试和全部目标构建通过后，自动将压缩包及 `SHA256SUMS.txt` 上传到对应的 GitHub Release。

| 平台 | 架构 |
| --- | --- |
| Windows、macOS、FreeBSD | amd64、arm64 |
| Linux | amd64、arm64、armv7、386、riscv64、loong64 |

</details>
