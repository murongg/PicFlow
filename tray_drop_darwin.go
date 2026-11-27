package main

import (
	"errors"

	"github.com/ebitengine/purego/objc"
)

const dragCopy = 1 // NSDragOperationCopy

type trayDrop struct {
	button objc.ID
	hover  func(bool)
	upload func([]string)
}

func (drop trayDrop) setHover(over bool) {
	traySend(drop.button, "highlight:", over)
	if drop.hover != nil {
		drop.hover(over)
	}
}

// Registration, callbacks, and cleanup all run on AppKit's main thread.
var trayDrops = map[objc.ID]trayDrop{}

func registerTrayDrop(tooltip string, hover func(bool), upload func([]string)) (func(), error) {
	// MyGo owns the status item. Find its button among this process's windows
	// using the same tooltip set by startTray, without reading MyGo internals.
	app := traySend(trayClass("NSApplication"), "sharedApplication")
	nativeTooltip := trayString(tooltip)
	for _, window := range trayArray(traySend(app, "windows")) {
		if button := findTrayButton(traySend(window, "contentView"), nativeTooltip); button != 0 {
			return bindTrayDrop(window, trayDrop{button: button, hover: hover, upload: upload})
		}
	}
	return nil, errors.New("PicFlow status button not found")
}

func findTrayButton(view, tooltip objc.ID) objc.ID {
	if objc.Send[bool](view, objc.RegisterName("isKindOfClass:"), trayClass("NSStatusBarButton")) &&
		objc.Send[bool](traySend(view, "toolTip"), objc.RegisterName("isEqualToString:"), tooltip) {
		return view
	}
	for _, child := range trayArray(traySend(view, "subviews")) {
		if button := findTrayButton(child, tooltip); button != 0 {
			return button
		}
	}
	return 0
}

func bindTrayDrop(window objc.ID, drop trayDrop) (func(), error) {
	if traySend(window, "delegate") != 0 {
		return nil, errors.New("status window already has a delegate")
	}
	class, err := trayDropClass()
	if err != nil {
		return nil, err
	}
	delegate := traySend(objc.ID(class), "new")
	trayDrops[delegate] = drop
	// NSWindow forwards drag messages to its weak delegate. Retain both
	// native objects until cleanup, which runs before MyGo removes the tray.
	traySend(window, "retain")
	traySend(window, "setDelegate:", delegate)
	traySend(window, "registerForDraggedTypes:", traySend(trayClass("NSArray"), "arrayWithObject:", trayString("public.file-url")))
	return func() {
		if traySend(window, "delegate") == delegate {
			traySend(window, "unregisterDraggedTypes")
			traySend(window, "setDelegate:", objc.ID(0))
		}
		delete(trayDrops, delegate)
		traySend(delegate, "release")
		traySend(window, "release")
	}, nil
}

func trayDropClass() (objc.Class, error) {
	const name = "PicFlowTrayDropDelegate"
	if class := objc.GetClass(name); class != 0 {
		return class, nil
	}
	return objc.RegisterClass(name, objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("draggingEntered:"), Fn: func(self objc.ID, _ objc.SEL, info objc.ID) uint {
			drop := trayDrops[self]
			accepted := traySend(info, "draggingSourceOperationMask")&dragCopy != 0 && len(trayImagePaths(info)) > 0
			drop.setHover(accepted)
			if accepted {
				return dragCopy
			}
			return 0
		}},
		{Cmd: objc.RegisterName("draggingExited:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			trayDrops[self].setHover(false)
		}},
		{Cmd: objc.RegisterName("prepareForDragOperation:"), Fn: func(_ objc.ID, _ objc.SEL, info objc.ID) bool {
			return traySend(info, "draggingSourceOperationMask")&dragCopy != 0
		}},
		{Cmd: objc.RegisterName("performDragOperation:"), Fn: func(self objc.ID, _ objc.SEL, info objc.ID) bool {
			drop := trayDrops[self]
			drop.setHover(false)
			paths := trayImagePaths(info)
			if len(paths) == 0 || drop.upload == nil {
				return false
			}
			drop.upload(paths)
			return true
		}},
	})
}

func trayImagePaths(info objc.ID) []string {
	classes := traySend(trayClass("NSArray"), "arrayWithObject:", trayClass("NSURL"))
	options := traySend(trayClass("NSDictionary"), "dictionaryWithObject:forKey:",
		traySend(trayClass("NSNumber"), "numberWithBool:", true), trayString("NSPasteboardURLReadingFileURLsOnlyKey"))
	pasteboard := traySend(info, "draggingPasteboard")
	urls := trayArray(traySend(pasteboard, "readObjectsForClasses:options:", classes, options))
	paths := make([]string, 0, len(urls))
	for _, url := range urls {
		path := traySend(traySend(url, "filePathURL"), "path")
		paths = append(paths, objc.Send[string](path, objc.RegisterName("UTF8String")))
	}
	return menuBarImageFiles(paths)
}

func trayClass(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func traySend(receiver objc.ID, selector string, args ...any) objc.ID {
	return receiver.Send(objc.RegisterName(selector), args...)
}

func trayString(value string) objc.ID {
	return traySend(trayClass("NSString"), "stringWithUTF8String:", value)
}

func trayArray(array objc.ID) []objc.ID {
	objects := make([]objc.ID, int(traySend(array, "count")))
	for i := range objects {
		objects[i] = traySend(array, "objectAtIndex:", i)
	}
	return objects
}
