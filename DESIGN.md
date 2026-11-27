---
version: alpha
name: PicFlow
description: A monochrome design system for a native desktop image uploader.
colors:
  primary: "#202020"
  on-primary: "#FFFFFF"
  workspace: "#F6F6F6"
  panel: "#FAFAFA"
  card: "#FFFFFF"
  text: "#181818"
  muted: "#505050"
  faint: "#646464"
  active: "#E4E4E4"
  dark-primary: "#EEEEEE"
  dark-on-primary: "#181818"
  dark-workspace: "#141414"
  dark-panel: "#202020"
  dark-card: "#202020"
  dark-text: "#F3F3F3"
  dark-muted: "#BBBBBB"
  dark-faint: "#999999"
  dark-active: "#373737"
typography:
  page-title:
    fontFamily: system-ui
    fontSize: 15px
    fontWeight: 600
  body:
    fontFamily: system-ui
    fontSize: 13px
    fontWeight: 400
  button:
    fontFamily: system-ui
    fontSize: 12.5px
    fontWeight: 400
  tray-filename:
    fontFamily: system-ui
    fontSize: 12px
    fontWeight: 400
  tray-metadata:
    fontFamily: system-ui
    fontSize: 10.5px
    fontWeight: 400
rounded:
  icon-button: 5px
  control: 7px
  drop-target: 10px
  tray: 12px
  drag-flyout: 14px
spacing:
  flyout-gap: 4px
  tray-gap: 8px
  tray-inset: 10px
  drop-target-inset: 12px
  page-inset: 24px
components:
  workspace:
    backgroundColor: "{colors.workspace}"
    textColor: "{colors.text}"
    typography: "{typography.body}"
    padding: "{spacing.page-inset}"
  workspace-dark:
    backgroundColor: "{colors.dark-workspace}"
    textColor: "{colors.dark-text}"
    typography: "{typography.body}"
    padding: "{spacing.page-inset}"
  primary-button:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    height: 28px
  primary-button-dark:
    backgroundColor: "{colors.dark-primary}"
    textColor: "{colors.dark-on-primary}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    height: 28px
  secondary-button:
    backgroundColor: "{colors.card}"
    textColor: "{colors.text}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    height: 28px
  secondary-button-dark:
    backgroundColor: "{colors.dark-card}"
    textColor: "{colors.dark-text}"
    typography: "{typography.button}"
    rounded: "{rounded.control}"
    height: 28px
  tray:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.text}"
    rounded: "{rounded.tray}"
    padding: "{spacing.tray-inset}"
    width: 330px
    height: 464px
  tray-dark:
    backgroundColor: "{colors.dark-panel}"
    textColor: "{colors.dark-text}"
    rounded: "{rounded.tray}"
    padding: "{spacing.tray-inset}"
    width: 330px
    height: 464px
  tray-footer-action:
    textColor: "{colors.muted}"
    rounded: "{rounded.icon-button}"
    size: 26px
  tray-footer-action-dark:
    textColor: "{colors.dark-muted}"
    rounded: "{rounded.icon-button}"
    size: 26px
  tray-copy-action:
    textColor: "{colors.muted}"
    rounded: "{rounded.icon-button}"
    size: 28px
  tray-copy-action-dark:
    textColor: "{colors.dark-muted}"
    rounded: "{rounded.icon-button}"
    size: 28px
  tray-filename:
    typography: "{typography.tray-filename}"
  tray-metadata:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.faint}"
    typography: "{typography.tray-metadata}"
  tray-metadata-dark:
    backgroundColor: "{colors.dark-panel}"
    textColor: "{colors.dark-faint}"
    typography: "{typography.tray-metadata}"
  drag-flyout:
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.drag-flyout}"
    padding: "{spacing.tray-inset}"
    width: 292px
    height: 168px
  drag-flyout-dark:
    backgroundColor: "{colors.dark-panel}"
    rounded: "{rounded.drag-flyout}"
    padding: "{spacing.tray-inset}"
    width: 292px
    height: 168px
  drag-target-active:
    backgroundColor: "{colors.active}"
    textColor: "{colors.text}"
    rounded: "{rounded.drop-target}"
    padding: "{spacing.drop-target-inset}"
  drag-target-active-dark:
    backgroundColor: "{colors.dark-active}"
    textColor: "{colors.dark-text}"
    rounded: "{rounded.drop-target}"
    padding: "{spacing.drop-target-inset}"
---

# PicFlow design system

## Overview

PicFlow is a compact utility for uploading images and copying their links.
Keep the current destination and upload result visible at the point of action.
The main window holds the upload queue, gallery, cloud files, and settings.
The system tray offers quick uploads and access to recent links.

## Colors

Use `{colors.primary}` with `{colors.on-primary}` for filled actions. Use
`{colors.workspace}` for the content pane, `{colors.panel}` for flyouts, and
`{colors.card}` for controls and cards. Reserve `{colors.active}` for
interaction feedback such as a live drop target. The dark palette follows the
same roles. Use the warning and error colors in [view.go](view.go) with
descriptive text for those states.

## Typography

Use the platform UI font. Apply `{typography.page-title}` to main-window
headings, `{typography.body}` to standard UI text, and
`{typography.tray-filename}` and `{typography.tray-metadata}` to tray rows.
Keep filenames to one line in recent uploads. Give action labels room to wrap
where the layout supports it, and keep trailing controls visible.

## Layout

Treat token values in `px` as MyGo device-independent units. The main window
opens at 1120 by 688 with a minimum of 680 by 510. The left sidebar holds
navigation and the upload destination. At widths of 860 or less, use the
compact layout and keep page controls within the content pane.

Keep the tray at `{components.tray.width}` by `{components.tray.height}`, with
`{spacing.tray-inset}` of padding and `{spacing.tray-gap}` between its main
groups. Put the destination and upload actions above the scrollable recent list.
Give status messages their own line so the footer actions stay visible. Anchor
the drag flyout below the macOS menu bar icon with `{spacing.flyout-gap}` of
clearance.

## Elevation & Depth

Use thin borders and tone changes to separate cards and controls. Keep shadows
for floating surfaces such as the tray and drag flyout. Use the native sidebar
vibrancy on macOS and its solid fallback when Reduce Transparency is enabled.

## Shapes

Use `{rounded.control}` for standard controls and a 5-point theme radius on
Windows. Use `{rounded.icon-button}` for compact icon actions,
`{rounded.drop-target}` for the drag zone, and the larger flyout radii for the
outer window corners.

## Motion & Micro-interaction

Use the shared 130 ms color transition, 105 ms press feedback, and 205 ms
reveal where applicable. On macOS, replace the menu bar logo with a spinner
while an upload is active. Restore the logo when the upload ends. Honor the
system Reduce Motion setting and show a static loading glyph when it is enabled.

## Voice & Content Strategy

Use calm, direct language and sentence case. Use "image host" for a configured
destination and "Cloud files" for the view of objects at that destination. Write
action labels as verbs with an object, such as "Choose files" or "Copy latest
link." Name the destination before upload.

Say what belongs in empty lists. Show upload progress while work is active, and
explain what failed and how to retry when possible. In deletion confirmations,
identify whether the action removes local records or remote objects. Use
localized dates and counts. Keep translated strings in [locales/](locales/) and
check the layout with long translations.

## Components

### Link format controls

Place the default link format above the recent upload cards. Changing it updates
the list. A card's local selection controls the link preview and copy action
for that card.

### Tray actions

Use a copy glyph in recent rows and a same-size check mark for confirmation. Use
an open-window glyph and a power glyph in the footer for opening PicFlow and
quitting it. Each icon button needs a localized tooltip, an accessible name, and
a visible keyboard focus state.

### Menu bar drag flyout

Reveal the drop region below the icon while a Finder drag is in progress. Keep
Finder focused while the pointer crosses the gap. Change the dashed outline to
a solid outline and apply the active fill when a file is over the drop region.
Queue supported images on release and dismiss the flyout when the drag leaves.

## Do's and Don'ts

- Keep status readable through text and icon changes as well as color.
- Reserve filled primary buttons for the main action on a surface.
- Keep thumbnails and copy controls stable while content or state changes.
- Check narrow layouts in both themes and in languages with long labels.
