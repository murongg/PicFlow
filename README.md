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
- Use destinations such as Amazon S3, Cloudflare R2, Huawei Cloud OBS, Cloudinary,
  GitHub, WebDAV, SFTP, or a local folder. Mirror uploads to a second destination.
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

### Image host setup

- **Huawei Cloud OBS** — Enter the regional HTTPS endpoint, bucket name, and access key pair. Use a bucket name without periods for HTTPS. For shareable links, allow public reads of the uploaded objects or enter a public CDN base URL. PicFlow shows bucket storage and object count, plus the quota when the key can read it and a limit is set.
- **Cloudinary** — Enter the product environment’s cloud name, API key, and API secret. Leave the endpoint blank for the default region, or enter the API endpoint assigned to your environment. PicFlow uses the HTTPS delivery URL returned by each upload. The usage panel shows storage, bandwidth, and plan credits when the Admin API reports them.
- **ImgBB** — Enter your API key to upload images up to 32 MB and copy the original image URL. PicFlow leaves automatic expiration off.
- **ImageKit** — Enter a private API key with media read/write access. Uploads follow PicFlow’s folder and filename rules. If the path already exists, choose a different name to keep the existing asset. The usage panel shows media library storage and bandwidth for the last 30 complete UTC days. To enable it, grant the restricted key read access to usage analytics. [ImageKit API key permissions](https://imagekit.io/docs/api-keys)
- **Cloudflare Images** — Enter the account ID and a token with Images Write permission. Enter a variant name to select its delivery URL. When left blank, PicFlow prefers `public` and falls back to the first available variant. Usage shows the stored image count and the account limit when available. [Cloudflare Images API](https://developers.cloudflare.com/api/resources/images/subresources/v1/methods/create/)
- **Uploadcare** — Enter the project public key and its public CDN base URL. PicFlow stores each upload permanently and returns its UUID-based CDN link. For projects with signed uploads, also enter the project secret. To see usage, add a separate account-level Project API token, available from Uploadcare support. The panel shows the latest reported UTC day in the last seven complete days, with storage, traffic and operation counts as available. [Uploadcare uploads](https://uploadcare.com/docs/api/upload/upload/base-upload/) · [Project usage](https://uploadcare.com/docs/cli/reference/project/)
- **Chevereto** — Enter your site's URL, including its installation subdirectory if applicable, and an API key. Chevereto V3 uses the key under **Dashboard > Settings > API** for guest uploads. On V4, use your account key from `/settings/api` when available, or the guest key from the admin dashboard. PicFlow returns the direct URL of the uploaded image. [V3 API](https://v3-docs.chevereto.com/api/) · [V4 API keys](https://v4-docs.chevereto.com/api/1/authorization.html)

## Development

Use the Go version in [go.mod](go.mod). See [the operations guide](PRODUCTION.md)
for tests, the Apple Silicon build, and the release workflow. See
[DESIGN.md](DESIGN.md) for the UI design system.

## License

PicFlow is released under the [MIT License](LICENSE).

[mygo]: https://github.com/egoist/mygo
