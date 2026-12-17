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

int zwaiVerifyRecoveryImage(uint64_t request, CGImageRef source) {
    if (!source || CGImageGetWidth(source) < 256 || CGImageGetHeight(source) < 2) return 0;
    CGImageRef edge = CGImageCreateWithImageInRect(source, CGRectMake(0, 0, CGImageGetWidth(source), 1));
    if (!edge) return 0;
    unsigned char pixels[256 * 4] = {0};
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    CGContextRef context = CGBitmapContextCreate(pixels, 256, 1, 8, sizeof(pixels), space,
        kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
    CGColorSpaceRelease(space);
    if (context) {
        CGContextSetInterpolationQuality(context, kCGInterpolationNone);
        CGContextDrawImage(context, CGRectMake(0, 0, 256, 1), edge);
        CGContextRelease(context);
    }
    CGImageRelease(edge);
    if (!context) return 0;
    unsigned char *body = NULL;
    int width, height;
    if (!zwaiCopyPresentedSamples(source, &body, &width, &height)) return 0;
    int verified = desktopSnapshotPaint(request, pixels, body);
    free(body);
    return verified;
}

void zwaiRecoverySnapshot(void *native, uint64_t request) {
    if (native == NULL) { desktopSnapshotResult(request, 1); return; }
    WKWebView *view = zwaiFindWebView(((NSWindow *)native).contentView);
    if (view == nil || NSWidth(view.bounds) < 64 || NSHeight(view.bounds) < 64) {
        desktopSnapshotResult(request, 2); return;
    }
    WKSnapshotConfiguration *configuration = [[WKSnapshotConfiguration alloc] init];
    configuration.rect = view.bounds;
    configuration.afterScreenUpdates = YES;
    [view takeSnapshotWithConfiguration:configuration completionHandler:^(NSImage *image, NSError *error) {
        if (error != nil || image == nil) { desktopSnapshotResult(request, 3); return; }
        CGImageRef source = [image CGImageForProposedRect:NULL context:nil hints:nil];
        if (source == NULL || CGImageGetWidth(source) == 0 || CGImageGetHeight(source) == 0) {
            desktopSnapshotResult(request, 4); return;
        }
        if (!zwaiVerifyRecoveryImage(request, source)) {
            desktopSnapshotResult(request, 0);
            return;
        }
        zwaiPresentedFrameAfterProbe(native, request);
    }];
    [configuration release];
}
