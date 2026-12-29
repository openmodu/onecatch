//go:build ios

#import <UIKit/UIKit.h>

int onecatchTablet(void) {
    return UIDevice.currentDevice.userInterfaceIdiom == UIUserInterfaceIdiomPad;
}

char *onecatchTimezone(int *offset) {
    @autoreleasepool {
        NSTimeZone *zone = NSTimeZone.localTimeZone;
        *offset = (int)zone.secondsFromGMT;
        return strdup(zone.name.UTF8String);
    }
}

// Draw the symbol into the caller's small alpha mask, preserving its aspect ratio.
int onecatchSymbol(const char *name, int pixels, void *rgba) {
    @autoreleasepool {
        if (@available(iOS 13.0, *)) {
            UIImageSymbolConfiguration *config = [UIImageSymbolConfiguration configurationWithPointSize:pixels weight:UIImageSymbolWeightRegular];
            UIImage *symbol = [UIImage systemImageNamed:[NSString stringWithUTF8String:name] withConfiguration:config];
            if (!symbol || symbol.size.width <= 0 || symbol.size.height <= 0) return 0;
            CGColorSpaceRef space = CGColorSpaceCreateDeviceRGB();
            CGContextRef ctx = CGBitmapContextCreate(rgba, pixels, pixels, 8, 4 * pixels, space, kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
            CGColorSpaceRelease(space);
            if (!ctx) return 0;
            CGFloat scale = pixels / MAX(symbol.size.width, symbol.size.height);
            CGFloat w = symbol.size.width * scale, h = symbol.size.height * scale;
            CGContextTranslateCTM(ctx, 0, pixels);
            CGContextScaleCTM(ctx, 1, -1);
            UIGraphicsPushContext(ctx);
            [symbol drawInRect:CGRectMake((pixels - w)/2, (pixels - h)/2, w, h)];
            UIGraphicsPopContext();
            CGContextRelease(ctx);
            return 1;
        }
        return 0;
    }
}
