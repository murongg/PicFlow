# PicFlow

[English](README.md)

[![使用 Go 开发](https://img.shields.io/badge/Built_with-Go-00ADD8?logo=go&logoColor=white)](go.mod)
[![MIT 许可证](https://img.shields.io/badge/License-MIT-303030)](LICENSE)
[![支持 macOS、Windows 和 Linux](https://img.shields.io/badge/Desktop-macOS%20%7C%20Windows%20%7C%20Linux-303030)](#安装)
[![GitHub Actions 持续集成](https://img.shields.io/badge/CI-GitHub_Actions-303030?logo=githubactions&logoColor=white)](.github/workflows/ci.yml)

PicFlow 是一款用 Go 和 [MyGo][mygo] 开发的原生桌面图床工具。把图片上传到自己的存储空间，即可复制链接分享。

![PicFlow 的 macOS 上传首页，展示示例图片和链接格式选项](docs/images/upload.png)

## 功能

- 支持拖拽文件、粘贴剪贴板图片和截图上传。在 macOS 上，将图片拖到菜单栏图标即可唤出上传区域。
- 支持 Amazon S3、Cloudflare R2、GitHub、WebDAV、SFTP、本地目录等上传目标，也可以将上传内容同步到第二个目标。
- 上传前可调整尺寸、转换格式、移除元数据和添加水印。失败的上传可在队列中重试。
- 支持复制 URL、Markdown、HTML、BBCode 和自定义格式。可以搜索图库、检查失效链接，并管理受支持图床上的云端文件。

## 安装

从已发布的 GitHub Release 中选择适合当前系统的安装包。

| 平台 | 安装包 |
| --- | --- |
| macOS（Apple 芯片与 Intel） | 通用 `.dmg` |
| Windows x64 | `.exe` 安装程序 |
| Linux x64 | `.deb`、`.rpm` 或 `.tar.gz` |

安装包校验和本地构建步骤见 [PRODUCTION.md](PRODUCTION.md)。

## 上传第一张图片

1. 打开 **图床**，点击 **添加图床**。
2. 配置图床并将其选为上传目标。没有云端账户时，可以选择 **本地目录** 试用。
3. 打开 **上传**，把图片拖进上传区域，也可以粘贴图片或点击 **选择文件**。
4. 选择链接格式并复制结果。历史上传记录可在 **图库** 中查看。

## 开发

使用 [go.mod](go.mod) 指定的 Go 版本。测试、Apple 芯片 Mac 构建和发布流程见
[PRODUCTION.md](PRODUCTION.md)，界面设计规范见 [DESIGN.md](DESIGN.md)。

## 许可证

PicFlow 使用 [MIT 许可证](LICENSE)。

[mygo]: https://github.com/egoist/mygo
