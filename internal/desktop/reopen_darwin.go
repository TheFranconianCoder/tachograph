//go:build darwin

package desktop

import (
	"log"
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	reopenOnce     sync.Once
	reopenCallback atomic.Pointer[func()]
	reopenDelegate objc.ID
)

// InstallReopenHandler makes LaunchServices "open again" requests on a
// running .app bundle open or focus the GUI child instead of doing nothing.
// The tray NSApplication has no delegate from gogpu/systray, so it installs
// its own through the Objective-C runtime.
func InstallReopenHandler(open func()) {
	reopenCallback.Store(&open)
	reopenOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			log.Printf("macOS reopen handler: load AppKit: %v", err)
			return
		}
		appClass := objc.GetClass("NSApplication")
		super := objc.GetClass("NSObject")
		if appClass == 0 || super == 0 {
			log.Printf("macOS reopen handler: AppKit classes unavailable")
			return
		}
		cls, err := objc.RegisterClass("TachographTrayDelegate", super, nil, nil, []objc.MethodDef{
			{
				Cmd: objc.RegisterName("applicationShouldHandleReopen:hasVisibleWindows:"),
				Fn: func(self objc.ID, cmd objc.SEL, notification objc.ID, hasVisible bool) bool {
					if callback := reopenCallback.Load(); callback != nil {
						go (*callback)()
					}
					return true
				},
			},
		})
		if err != nil {
			log.Printf("macOS reopen handler: register delegate: %v", err)
			return
		}
		app := objc.ID(appClass).Send(objc.RegisterName("sharedApplication"))
		if app == 0 {
			log.Printf("macOS reopen handler: NSApplication unavailable")
			return
		}
		delegate := objc.ID(cls).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("init"))
		if delegate == 0 {
			log.Printf("macOS reopen handler: delegate allocation failed")
			return
		}
		app.Send(objc.RegisterName("setDelegate:"), delegate)
		// Keep the delegate alive; NSApplication's delegate property is weak.
		reopenDelegate = delegate
	})
}
