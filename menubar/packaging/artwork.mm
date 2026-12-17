// Build the Finder artwork from the same pixel grid as the pet.
#include "pet_sprite.hpp"
#import <AppKit/AppKit.h>
#include <cmath>

static NSColor *color(unsigned c) {
  return [NSColor colorWithSRGBRed:(c >> 16) / 255.
                             green:((c >> 8) & 255) / 255.
                              blue:(c & 255) / 255.
                             alpha:1];
}

static void rect(int x, int y, int w, int h, unsigned c) {
  [color(c) setFill];
  NSRectFill(NSMakeRect(x, y, w, h));
}

static void pet(int x, int y, int scale) {
  auto grid = emerald::compose_pet_sprite();
  for (int row = 0; row < 32; row++)
    for (int col = 0; col < 32; col++) {
      uint32_t c;
      if (emerald::pet_palette_rgb(grid[row][col], c))
        rect(x + col * scale, y + row * scale, scale, scale, c);
    }
}

static void star(int x, int y, int r, unsigned c) {
  rect(x - r, y, 3 * r, r, c);
  rect(x, y - r, r, 3 * r, c);
}

static void icon() {
  NSRect tile = NSMakeRect(100, 100, 824, 824);
  [[NSBezierPath bezierPathWithRoundedRect:tile xRadius:188
                                   yRadius:188] addClip];
  [[[NSGradient alloc] initWithStartingColor:color(0x224967)
                                 endingColor:color(0x101930)] drawInRect:tile
                                                                   angle:90];
  CGContextSetShouldAntialias(NSGraphicsContext.currentContext.CGContext,
                              false);
  star(252, 310, 17, 0x8ad6db);
  star(747, 364, 12, 0xc4fff1);
  rect(767, 267, 14, 14, 0x85adc9);
  pet(160, 160, 22);
}

static void background() {
  NSRect bounds = NSMakeRect(0, 0, 600, 360);
  [[[NSGradient alloc] initWithStartingColor:color(0x10162f)
                                 endingColor:color(0x395c83)] drawInRect:bounds
                                                                   angle:90];
  for (int i = 0; i < 78; i++) {
    int x = (i * 151 + 43) % 600, y = (i * i * 53 + i * 7 + 27) % 270;
    if (y < 92 && x > 100 && x < 500)
      continue;
    if (i % 9 == 0)
      star(x, y, 2, 0x91c6ce);
    else
      rect(x, y, 2, 2, 0x57769b);
  }
  // Layered hills, with a clearing around the two Finder labels.
  for (int x = 0; x < 600; x += 4) {
    int y = 4 * int(66 + 4 * sin(x / 47.) - 9 * cos(x / 103.));
    rect(x, y, 4, 360 - y, 0x264365);
    y = 4 * int(75 + 3 * cos(x / 33.) - 6 * cos(x / 88.));
    rect(x, y, 4, 360 - y, 0x152f49);
    y = 4 * int(82 + 2 * sin(x / 29.) - 2 * cos(x / 76.));
    rect(x, y, 4, 360 - y, 0x0c2236);
    rect(x, y, 4, 3, 0x2a7467);
  }
  for (int x : {16, 48, 78, 515, 551, 580}) {
    int y = 225 + (x * 9) % 62;
    for (int i = 0; i < 8; i++)
      rect(x - i * 3, y + i * 8, 6 + i * 6, 9, 0x10283e);
    rect(x, y + 62, 6, 64, 0x10283e);
  }
  for (int x : {56, 112, 194, 239, 356, 457, 533})
    star(x, 289 + x % 28, 2, 0xffdc85);
  pet(268, 274, 2);
  // Finder draws dark filenames over a custom background.
  for (int x : {155, 445}) {
    rect(x - 62, 227, 124, 28, 0x193951);
    rect(x - 66, 231, 132, 20, 0x193951);
    rect(x - 62, 224, 124, 28, 0xb7dae6);
    rect(x - 66, 228, 132, 20, 0xb7dae6);
    rect(x - 58, 224, 116, 2, 0xe3f8ff);
  }
  // Finder positions both icon centres on this line.
  rect(270, 166, 60, 6, 0x83ffca);
  for (int i = 0; i < 5; i++) {
    rect(308 + i * 5, 146 + i * 5, 7, 7, 0x83ffca);
    rect(308 + i * 5, 185 - i * 5, 7, 7, 0x83ffca);
  }
  auto heading = [](NSString *text, CGFloat y, CGFloat size, CGFloat weight,
                    unsigned c) {
    NSDictionary *style = @{
      NSFontAttributeName : [NSFont systemFontOfSize:size weight:weight],
      NSForegroundColorAttributeName : color(c)
    };
    [text drawAtPoint:NSMakePoint(
                          round((600 - [text sizeWithAttributes:style].width) /
                                2),
                          y)
        withAttributes:style];
  };
  heading(@"emerald", 26, 28, NSFontWeightBold, 0x85ffcd);
  heading(@"Drag emerald to Applications", 66, 15, NSFontWeightMedium,
          0xe6f2ff);
}

static void render(NSString *path, int w, int h, double scale, void (*draw)()) {
  auto rep =
      [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:nil
                                              pixelsWide:w
                                              pixelsHigh:h
                                           bitsPerSample:8
                                         samplesPerPixel:4
                                                hasAlpha:YES
                                                isPlanar:NO
                                          colorSpaceName:NSDeviceRGBColorSpace
                                             bytesPerRow:0
                                            bitsPerPixel:0];
  [NSGraphicsContext saveGraphicsState];
  NSGraphicsContext *ctx =
      [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
  NSGraphicsContext.currentContext =
      [NSGraphicsContext graphicsContextWithCGContext:ctx.CGContext
                                              flipped:YES];
  CGContextTranslateCTM(ctx.CGContext, 0, h);
  CGContextScaleCTM(ctx.CGContext, scale, -scale);
  draw();
  [NSGraphicsContext restoreGraphicsState];
  if (![[rep representationUsingType:NSBitmapImageFileTypePNG
                          properties:@{}] writeToFile:path atomically:YES])
    exit(1);
}

int main() {
  @autoreleasepool {
    for (int factor : {1, 2}) {
      NSString *suffix = factor == 1 ? @"" : @"@2x";
      for (int size : {16, 32, 128, 256, 512}) {
        int px = size * factor;
        render([NSString
                   stringWithFormat:@"build/emerald.iconset/icon_%dx%d%@.png",
                                    size, size, suffix],
               px, px, px / 1024., icon);
      }
      render([NSString stringWithFormat:@"build/garden%@.png", suffix],
             600 * factor, 360 * factor, factor, background);
    }
  }
}
