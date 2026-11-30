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
- 支持 Amazon S3、Cloudflare R2、华为云 OBS、Cloudinary、GitHub、WebDAV、SFTP、本地目录等上传目标，也可以将上传内容同步到第二个目标。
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

### 图床配置

- **华为云 OBS** — 填写桶所在区域的 HTTPS 终端节点、桶名和 AK/SK。使用 HTTPS 时，桶名不能含点号。分享外链需要允许公开读取上传的对象，或填写可公开访问的 CDN 地址。用量面板显示桶的存储占用和对象数。桶设置了配额且密钥有读取权限时，也会显示上限。
- **Cloudinary** — 填写产品环境的 Cloud name、API key 和 API secret。默认区域可留空 API 地址，其他区域填写该环境分配的 API 地址。上传后直接使用服务返回的 HTTPS 外链。用量面板按 Admin API 返回的数据展示存储、流量和套餐点数。
- **ImgBB** — 填写 API key 即可上传最大 32 MB 的图片并复制原图直链。默认不设置自动过期时间。
- **ImageKit** — 填写具备媒体读写权限的私有 API 密钥。上传沿用 PicFlow 的目录和文件名规则。目标路径已存在时，请换一个文件名。用量面板显示最近 30 个完整 UTC 日的媒体库存储量和流量，需要给受限密钥开启用量分析的读取权限。[ImageKit 密钥权限说明](https://imagekit.io/docs/api-keys)
- **Cloudflare Images** — 填写账户 ID 和具备 Images Write 权限的令牌。可填写已有的图片变体名来指定直链。留空时优先使用 `public`，若账户没有该变体，则使用返回的第一个可用变体。用量面板显示已存图片张数，以及接口提供的账户上限。[Cloudflare Images API](https://developers.cloudflare.com/api/resources/images/subresources/v1/methods/create/)
- **Uploadcare** — 填写项目公钥和项目的公开 CDN 地址即可上传。PicFlow 会永久保存文件，返回带文件 UUID 的 CDN 直链。开启签名上传的项目还需填写项目密钥。用量查询可选，填写向 Uploadcare 支持团队申请的账户级 Project API 令牌后，面板会从最近七个完整 UTC 日中选取最新有数据的一天，显示日期、存储量以及接口提供的流量和操作次数。[Uploadcare 上传接口](https://uploadcare.com/docs/api/upload/upload/base-upload/) · [项目用量](https://uploadcare.com/docs/cli/reference/project/)
- **Chevereto** — 填写站点地址和 API 密钥。如果部署在子目录下，地址需带上子目录。V3 使用 **管理面板 > 设置 > API** 中的访客密钥。V4 可使用 `/settings/api` 中的账户密钥，或使用管理面板中的访客密钥。上传后返回图片直链。[V3 API](https://v3-docs.chevereto.com/api/) · [V4 API 密钥](https://v4-docs.chevereto.com/api/1/authorization.html)

## 开发

使用 [go.mod](go.mod) 指定的 Go 版本。测试、Apple 芯片 Mac 构建和发布流程见
[PRODUCTION.md](PRODUCTION.md)，界面设计规范见 [DESIGN.md](DESIGN.md)。

## 许可证

PicFlow 使用 [MIT 许可证](LICENSE)。

[mygo]: https://github.com/egoist/mygo
