package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *app) hosts(c *ui.Context, p palette, compact bool) {
	label(c, a.t("hostsIntro"), 12.5, p.muted).
		MaxWidth(460).LineHeight(1.55)
	if compact {
		a.usageFooter(c.Key("usage"), p)
	}
	ui.Column(c).FillWidth().Radius(10).Border(1, p.border).Background(p.card).Clip().
		Children(func() {
			for i, host := range a.providers {
				row := ui.Row(c.Key(host.id)).FillWidth().MinHeight(63).Padding(10, 15).
					Gap(14).AlignItems(ui.Center)
				if i > 0 {
					row.BorderWidth(1, 0, 0, 0).BorderColor(p.divider)
				}
				row.Children(func() {
					providerLogo(c, p, host, 34)
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							label(c, a.providerName(host), 13, p.text).MaxLines(1).Shrink(1).FontWeight(500)
							if host.id == "r2" {
								tag(c, a.t("default"), p.soft, p.accent)
							}
						})
						label(c, a.providerDetail(host), 11.5, p.faint).FillWidth().MaxLines(2)
					})
					dot, ink, action := p.faint, p.muted, a.t("edit")
					switch host.status {
					case "connected":
						dot = p.accent
					case "expiredKey":
						dot, ink, action = p.warnText, p.warnText, a.t("updateKey")
					}
					ui.Row(c).Width(106).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(dot)
						label(c, a.t(host.status), 11.5, ink)
					})
					button(c.Key("edit"), p, action, "", false).Label(a.t("actionNamed", action, a.providerName(host))).
						OnClick(func() { a.beginHostEdit(i, 0) })
					iconButton(c.Key("duplicate"), a.t("duplicateHost"), "i-copy", ui.Transparent, p.muted).
						OnClick(func() { a.openHostEditor(i, 0, true) })
					iconButton(c.Key("remove"), a.t("removeHost"), "i-del", ui.Transparent, p.muted).
						OnClick(func() { a.hostRemovalID, a.hostRemovalOpen = host.id, true })
				})
			}
		})
	ui.Column(c).FillWidth().Gap(10).Margin(3, 0, 0).Children(func() {
		label(c, a.t("addHost"), 13, p.text).FontWeight(600)
		w, _ := c.Size()
		columns := max(2, int((w-sidebarWidth(compact)-40)/185))
		ui.Grid(c).FillWidth().Columns(min(4, columns)).Gap(8).Children(func() {
			for i, host := range providerTypes {
				b := ui.ButtonBase(c.Key(host.id)).Label(a.t("addNamed", a.providerName(host))).FillWidth().MinHeight(49).
					Padding(6, 9).Gap(10).AlignItems(ui.Center).Justify(ui.Start).
					Radius(8).Border(1, p.border).Background(p.card).Transition(controlMotion)
				if b.Hovered() {
					b.Border(1, p.accent).Background(p.hover)
				}
				b.Children(func() {
					providerLogo(c, p, host, 28)
					label(c, a.providerName(host), 12.5, p.text).Shrink(1).MinWidth(0)
				})
				b.OnClick(func() { a.beginHostEdit(-1, i) })
			}
		})
	})
}

func (a *app) hostDialog(c *ui.Context, p palette) {
	dialog := ui.DialogBase(c.Key("host-dialog"), &a.editOpen, func(backdrop, panel ui.Element) {
		w, _ := c.Size()
		backdrop.Left(sidebarWidth(w <= 860)).Top(titlebarHeight(c)).
			Background(ui.RGBA(0, 0, 0, .22))
		panel.Absolute().Top(0).Right(0).Bottom(0).Width(380).MaxWidthPercent(100).
			Background(p.layer).Shadow(-9, 0, 22, 0, ui.RGBA(0, 0, 0, .14))
		reveal(c, panel, ui.Pose{X: 28})
		form := &a.edit
		provider := providerTypes[form.kind]
		caption := a.t("addNamed", a.providerName(provider))
		if form.index >= 0 {
			provider = a.providers[form.index]
			caption = a.t("editNamed", a.providerName(provider))
		}
		ui.Row(c).FillWidth().Height(65).Padding(0, 18).Gap(10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.divider).Children(func() {
			providerLogo(c, p, provider, 29)
			label(c, caption, 14, p.text).FontWeight(600).Grow(1)
			iconButton(c.Key("close-edit"), a.t("closeHost"), "i-x", ui.Transparent, p.muted).OnClick(a.closeEdit)
		})
		ui.Scroll(c.Key("host-form")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(16, 18).Gap(13).Children(func() {
				field(c.Key("name"), p, a.t("name"), a.t("nameHint"), &form.name, false).AutoFocus()
				a.hostFields(c, p, form)
				a.hostWorkflowFields(c, p, form)
				if form.busy {
					label(c, a.t("working"), 12, p.muted)
				}
				if form.problem != "" {
					label(c, form.problem, 12, p.errorText)
				} else if form.tested {
					label(c, a.t("connectionOK"), 12, p.accent)
				}

			})
		})
		ui.Row(c).FillWidth().Gap(8).Padding(12, 18).BorderWidth(1, 0, 0, 0).
			BorderColor(p.divider).Children(func() {
			if supportsConnectionTest(form.backend) {
				button(c.Key("test"), p, a.t("testConnection"), "", false).Disabled(form.busy).OnClick(a.testHost)
			}
			ui.Spacer(c)
			button(c.Key("cancel"), p, a.t("cancel"), "", false).OnClick(a.closeEdit)
			button(c.Key("save"), p, a.t("save"), "", true).
				Disabled(form.busy || strings.TrimSpace(form.name) == "").OnClick(a.saveHost)
		})
	})
	if dialog.Dismissed() {
		a.closeEdit()
	}
}

func field(c *ui.Context, p palette, name, placeholder string, value *string, password bool) ui.Element {
	var input ui.Element
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		label(c, name, 12, p.muted)
		input = ui.TextInput(c, value).FillWidth().Height(30).Label(name).Placeholder(placeholder)
		if password {
			input.Password()
		}
	})
	return input
}

func (a *app) hostFields(c *ui.Context, p palette, f *hostForm) {
	bind := func(id, name, hint string, fieldValue *string, password bool) {
		field(c.Key(id), p, name, hint, fieldValue, password).Disabled(f.busy).OnChange(func() { f.tested, f.problem = false, "" })
	}
	if f.backend == "dav" || f.backend == "sftp" {
		settingSelect(c.Key("backend"), p, &f.backend, a.t("protocol"), 140,
			[]selectOption{{"dav", "WebDAV"}, {"sftp", "SFTP"}}).
			Disabled(f.busy).OnChange(func() { f.tested, f.problem = false, "" })
	}
	var endpoint string
	switch f.backend {
	case "r2":
		endpoint = "https://ACCOUNT_ID.r2.cloudflarestorage.com"
	case "s3":
		endpoint = "https://s3.REGION.amazonaws.com"
	case "obs":
		endpoint = "https://obs.cn-north-4.myhuaweicloud.com"
	case "cloudinary":
		endpoint = cloudinaryAPI
	case "oss":
		endpoint = "https://s3.oss-cn-hangzhou.aliyuncs.com"
	case "cos":
		endpoint = "https://cos.ap-guangzhou.myqcloud.com"
	case "qn":
		endpoint = "https://s3.cn-east-1.qiniucs.com"
	case "minio":
		endpoint = "https://minio.example.test"
	case "sftp":
		endpoint = "sftp://files.example.test/public"
	case "dav", "http":
		endpoint = "https://upload.example.test/images"
	case "alist", "lsky", "chevereto":
		endpoint = "https://upload.example.test"
	case "local":
		endpoint = a.t("localAbsolutePath")
	}
	if endpoint != "" {
		bind("endpoint", a.t("hostEndpoint"), endpoint, &f.endpoint, false)
	}
	switch {
	case isS3(f.backend) || f.backend == "obs":
		bind("bucket", a.t("bucket"), "bucket", &f.bucket, false)
		if f.backend == "qn" {
			bind("qiniu-bucket", a.t("qiniuUsageBucket"), a.t("qiniuUsageBucketHint"), &f.qiniuBucket, false)
		}
		if f.backend != "obs" {
			bind("region", a.t("hostRegion"), "auto / us-east-1", &f.region, false)
		}
		bind("access", "Access Key ID", "", &f.access, false)
		bind("secret", "Secret Access Key", "", &f.secret, true)
	case f.backend == "cloudflareimages":
		bind("bucket", a.t("cfAccountID"), "", &f.bucket, false)
		bind("secret", a.t("accessToken"), "", &f.secret, true)
		bind("region", a.t("cfImageVariant"), "public", &f.region, false)
	case f.backend == "uploadcare":
		bind("bucket", a.t("uploadcarePublicKey"), "", &f.bucket, false)
		bind("domain", a.t("publicBase"), "https://<subdomain>.ucarecd.net", &f.domain, false)
		bind("secret", a.t("uploadcareProjectSecret"), "", &f.secret, true)
		bind("access", a.t("uploadcareUsageToken"), "", &f.access, true)
	case f.backend == "imgbb" || f.backend == "chevereto":
		bind("secret", "API key", "", &f.secret, true)
	case f.backend == "imagekit":
		bind("secret", a.t("imagekitPrivateKey"), "", &f.secret, true)
		label(c, a.t("imagekitPermissions"), 11.5, p.muted).FillWidth().LineHeight(1.5)
	case f.backend == "cloudinary":
		bind("bucket", "Cloud name", "", &f.bucket, false)
		bind("access", "API key", "", &f.access, false)
		bind("secret", "API secret", "", &f.secret, true)
	case f.backend == "gh":
		bind("bucket", a.t("repository"), "owner/repository", &f.bucket, false)
		bind("region", a.t("gitBranch"), "main", &f.region, false)
		bind("secret", a.t("accessToken"), "", &f.secret, true)
	case f.backend == "see":
		bind("secret", a.t("accessToken"), "", &f.secret, true)
	case f.backend == "alist":
		bind("bucket", a.t("cloudPrefix"), "/images", &f.bucket, false)
		bind("secret", a.t("accessToken"), "", &f.secret, true)
	case f.backend == "lsky":
		bind("secret", a.t("accessToken"), "", &f.secret, true)
	case f.backend == "local":
	case f.backend == "imgur":
		bind("access", "Client ID", "", &f.access, false)
		bind("secret", a.t("accessToken"), "", &f.secret, true)
	case f.backend == "up":
		bind("bucket", a.t("bucket"), "bucket", &f.bucket, false)
		bind("access", a.t("username"), "", &f.access, false)
		bind("secret", a.t("password"), "", &f.secret, true)
	case f.backend == "sftp":
		bind("region", a.t("hostFingerprint"), "SHA256:…", &f.region, false)
		bind("access", a.t("username"), "", &f.access, false)
		bind("secret", a.t("password"), "", &f.secret, true)
	default:
		bind("access", a.t("username"), "", &f.access, false)
		bind("secret", a.t("passwordOrToken"), "", &f.secret, true)
	}
	switch f.backend {
	case "imgur", "lsky", "cloudinary", "imagekit", "imgbb", "cloudflareimages", "uploadcare", "chevereto":
	default:
		bind("domain", a.t("publicBase"), "https://images.example.test", &f.domain, false)
	}
	if f.backend == "r2" {
		bind("r2-token", a.t("r2UsageToken"), "", &f.r2Token, true)
		label(c, a.t("r2UsageTokenHint"), 11.5, p.muted).FillWidth().LineHeight(1.5)
	}
}
