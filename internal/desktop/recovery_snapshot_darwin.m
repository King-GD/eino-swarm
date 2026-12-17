#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include "recovery_snapshot_darwin.h"

static WKWebView *zwaiFindWebView(NSView *view) {
    if ([view isKindOfClass:[WKWebView class]]) return (WKWebView *)view;
    for (NSView *child in view.subviews) {
        WKWebView *found = zwaiFindWebView(child);
        if (found != nil) return found;
    }
    return nil;
}

void zwaiRecoveryEvaluate(void *native, const char *script) {
    if (native == NULL || script == NULL) return;
    WKWebView *view = zwaiFindWebView(((NSWindow *)native).contentView);
    if (view == nil) return;
    [view evaluateJavaScript:[NSString stringWithUTF8String:script] completionHandler:nil];
}

void zwaiRecoverySnapshot(void *native, uint64_t request) {
    if (native == NULL) { desktopSnapshotResult(request, 1); return; }
    WKWebView *view = zwaiFindWebView(((NSWindow *)native).contentView);
    if (view == nil || NSWidth(view.bounds) < 64 || NSHeight(view.bounds) < 64) {
        desktopSnapshotResult(request, 2); return;
    }
    WKSnapshotConfiguration *configuration = [[WKSnapshotConfiguration alloc] init];
    CGFloat y = view.isFlipped ? 0 : NSHeight(view.bounds) - 64;
    configuration.rect = CGRectMake(0, y, 64, 64);
    configuration.snapshotWidth = @64;
    configuration.afterScreenUpdates = YES;
    [view takeSnapshotWithConfiguration:configuration completionHandler:^(NSImage *image, NSError *error) {
        if (error != nil || image == nil) { desktopSnapshotResult(request, 3); return; }
        CGImageRef source = [image CGImageForProposedRect:NULL context:nil hints:nil];
        if (source == NULL || CGImageGetWidth(source) == 0 || CGImageGetHeight(source) == 0) {
            desktopSnapshotResult(request, 4); return;
        }
        zwaiPresentedFrameAfterProbe(native, request);
    }];
    [configuration release];
}
