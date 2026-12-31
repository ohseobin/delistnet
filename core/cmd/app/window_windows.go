package main

import (
	"os"
	"path/filepath"
	"runtime"

	webview2 "github.com/jchv/go-webview2"
)

// The window must be created and pumped on the main thread.
func init() { runtime.LockOSThread() }

// showWindow shows the control screen in the app's own window and returns
// when it is closed or quit fires. Without the WebView2 runtime it falls back
// to openBrowser.
func showWindow(url string, quit chan os.Signal) {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus:     true,
		DataPath:      filepath.Join(filepath.Dir(backupPath()), "webview"),
		WindowOptions: webview2.WindowOptions{Title: "DelistNet", Width: 440, Height: 820, Center: true},
	})
	if w == nil {
		openBrowser(url)
		if quit != nil {
			<-quit
		}
		return
	}
	defer w.Destroy()
	if quit != nil {
		go func() {
			<-quit
			w.Dispatch(w.Terminate)
		}()
	}
	w.Navigate(url)
	w.Run()
}
