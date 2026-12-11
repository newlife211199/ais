//go:build darwin && qa

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

static WKWebView* findWKWebView(NSView* view) {
    if ([view isKindOfClass:[WKWebView class]]) {
        return (WKWebView*)view;
    }
    for (NSView* sub in [view subviews]) {
        WKWebView* found = findWKWebView(sub);
        if (found != nil) return found;
    }
    return nil;
}

static void captureWKSnapshot(void* nsWinPtr, const char* outPath) {
    NSWindow* win = (__bridge NSWindow*)nsWinPtr;
    if (win == nil) return;
    NSString* path = [NSString stringWithUTF8String:outPath];
    dispatch_async(dispatch_get_main_queue(), ^{
        WKWebView* wv = findWKWebView([win contentView]);
        if (wv == nil) return;
        WKSnapshotConfiguration* cfg = [[WKSnapshotConfiguration alloc] init];
        [wv takeSnapshotWithConfiguration:cfg completionHandler:^(NSImage* image, NSError* error) {
            if (image == nil || error != nil) return;
            NSData* tiff = [image TIFFRepresentation];
            NSBitmapImageRep* rep = [NSBitmapImageRep imageRepWithData:tiff];
            NSData* png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
            [png writeToFile:path atomically:YES];
        }];
    });
}
*/
import "C"

import (
	"os"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func init() {
	qaHook = runQASnapshotIfRequested
}

func runQASnapshotIfRequested(app *application.App, win *application.WebviewWindow, svc *AISDesktopService) {
	out := os.Getenv("AIS_QA_SNAPSHOT_PATH")
	if out == "" {
		return
	}
	go func() {
		time.Sleep(900 * time.Millisecond)
		nw := win.NativeWindow()
		if nw != nil {
			cPath := C.CString(out)
			defer C.free(unsafe.Pointer(cPath))
			C.captureWKSnapshot(nw, cPath)
			time.Sleep(500 * time.Millisecond)
		}
		svc.CloseApp()
	}()
}
