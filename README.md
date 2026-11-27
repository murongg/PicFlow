# PicFlow

[简体中文](README.zh-CN.md)

[![Built with Go](https://img.shields.io/badge/Built_with-Go-00ADD8?logo=go&logoColor=white)](go.mod)
[![MIT License](https://img.shields.io/badge/License-MIT-303030)](LICENSE)
[![macOS, Windows, and Linux](https://img.shields.io/badge/Desktop-macOS%20%7C%20Windows%20%7C%20Linux-303030)](#install)
[![GitHub Actions CI](https://img.shields.io/badge/CI-GitHub_Actions-303030?logo=githubactions&logoColor=white)](.github/workflows/ci.yml)

PicFlow is a native desktop app for uploading images to your own storage and
copying links for sharing. It is built in Go with [MyGo][mygo].

![PicFlow's macOS Upload screen with sample images and link format controls](docs/images/upload.png)

## Features

- Upload images from files, the clipboard, or a screen capture. On macOS, drag
  images onto the menu bar icon to open a drop zone.
- Use destinations such as Amazon S3, Cloudflare R2, GitHub, WebDAV, SFTP, or a
  local folder. Mirror uploads to a second destination.
- Resize images, convert formats, strip metadata, and add watermarks before
  uploading. Retry failed uploads from the queue.
- Copy URLs, Markdown, HTML, BBCode, or custom links. Search upload history,
  check for broken links, and manage objects on supported cloud hosts.

## Install

Choose the package for your system from a published GitHub release.

| Platform | Package |
| --- | --- |
| macOS (Apple Silicon and Intel) | Universal `.dmg` |
| Windows x64 | `.exe` installer |
| Linux x64 | `.deb`, `.rpm`, or `.tar.gz` |

See [the operations guide](PRODUCTION.md) for package verification and local
build instructions.

## Upload your first image

1. Open **Image hosts** and select **Add image host**.
2. Choose a provider, configure it, and select it as the upload destination.
   Choose **Local folder** to try PicFlow without a cloud account.
3. Open **Upload** and drop an image onto the upload area, paste one, or select
   **Choose files**.
4. Select a link format and copy the result. Find previous uploads in **Gallery**.

## Development

Use the Go version in [go.mod](go.mod). See [the operations guide](PRODUCTION.md)
for tests, the Apple Silicon build, and the release workflow. See
[DESIGN.md](DESIGN.md) for the UI design system.

## License

PicFlow is released under the [MIT License](LICENSE).

[mygo]: https://github.com/egoist/mygo
