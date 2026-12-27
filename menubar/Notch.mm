#import "Notch.h"
#include "DisplaySelection.hpp"
#import "NotchSpace.h"
#import <QuartzCore/QuartzCore.h>
#include <algorithm>

@interface EmeraldPanel : NSPanel
@end
@implementation EmeraldPanel
- (BOOL)canBecomeKeyWindow {
  return YES;
}
@end

namespace {
constexpr NSUInteger threadsPerPage = 4;
constexpr CGFloat threadRowHeight = 20;

NSString *threadLabel(NSDictionary *entry) {
  NSString *provider = entry[@"provider"];
  NSString *title = entry[@"title"];
  return title.length ? [NSString stringWithFormat:@"%@: %@", provider, title]
                      : [provider stringByAppendingString:@" CLI"];
}

NSPanel *panel() {
  auto *p = [[EmeraldPanel alloc]
      initWithContentRect:NSZeroRect
                styleMask:NSWindowStyleMaskBorderless |
                          NSWindowStyleMaskNonactivatingPanel
                  backing:NSBackingStoreBuffered
                    defer:NO];
  p.opaque = NO;
  p.backgroundColor = NSColor.clearColor;
  p.hasShadow = NO;
  p.hidesOnDeactivate = NO;
  p.releasedWhenClosed = NO;
  p.level = NSStatusWindowLevel + 2;
  p.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                         NSWindowCollectionBehaviorFullScreenAuxiliary |
                         NSWindowCollectionBehaviorStationary;
  return p;
}

// The companion reports usage. Keep its missing and loading sentinels.
constexpr int remainingPercent(int used) {
  return used < 0 ? used : 100 - std::min(used, 100);
}
static_assert(remainingPercent(35) == 65 && remainingPercent(0) == 100 &&
              remainingPercent(100) == 0 && remainingPercent(-1) == -1 &&
              remainingPercent(-2) == -2);

NSColor *rgb(int hex) {
  return [NSColor colorWithSRGBRed:(hex >> 16) / 255.0
                             green:((hex >> 8) & 255) / 255.0
                              blue:(hex & 255) / 255.0
                             alpha:1];
}

void text(NSString *s, CGFloat x, CGFloat y, CGFloat size, NSColor *color) {
  NSDictionary *attrs = @{
    NSFontAttributeName : [NSFont systemFontOfSize:size
                                            weight:NSFontWeightMedium],
    NSForegroundColorAttributeName : color
  };
  [s drawAtPoint:NSMakePoint(x - [s sizeWithAttributes:attrs].width / 2, y)
      withAttributes:attrs];
}
void label(NSString *value, NSRect rect, CGFloat size, NSColor *color,
           BOOL wrap = NO) {
  NSMutableParagraphStyle *style = [NSMutableParagraphStyle new];
  style.lineBreakMode =
      wrap ? NSLineBreakByWordWrapping : NSLineBreakByTruncatingTail;
  [value drawWithRect:rect
              options:NSStringDrawingUsesLineFragmentOrigin |
                      NSStringDrawingTruncatesLastVisibleLine
           attributes:@{
             NSFontAttributeName : [NSFont systemFontOfSize:size
                                                     weight:NSFontWeightMedium],
             NSForegroundColorAttributeName : color,
             NSParagraphStyleAttributeName : style
           }];
}
// Retain position and velocity when a click reverses an in-flight transition.
struct Spring {
  double value = 0, velocity = 0;
  bool advance(double target, double response, double damping, double dt) {
    const double omega = 2 * M_PI / response;
    while (dt > 0) {
      const double step = std::min(dt, 1.0 / 480);
      velocity +=
          (omega * omega * (target - value) - 2 * damping * omega * velocity) *
          step;
      value += velocity * step;
      dt -= step;
    }
    if (std::abs(value - target) > 0.002 || std::abs(velocity) > 0.035)
      return true;
    value = target;
    velocity = 0;
    return false;
  }
};
} // namespace

@implementation EmeraldNotch {
  NSPanel *_panel, *_shadowPanel;
  NotchSpace *_space;
  CALayer *_shadow;
  Spring _reveal, _hover;
  BOOL _music;
  BOOL _inside;
  BOOL _suppressHoverOpen;
  id _motionTimer; // CADisplayLink on macOS 14+, NSTimer on Ventura.
  CFTimeInterval _lastTick;
  NSRect _compact;
  NSRect _screenFrame;
  id _outside;
  emerald::DashboardUsage _usage;
  NSUInteger _page;
  emerald::Activity _activity;
  CFTimeInterval _pulseEnd;
  NSTimer *_meterTimer;
}
- (BOOL)isFlipped {
  return YES;
}
- (BOOL)acceptsFirstResponder {
  return YES;
}
- (BOOL)acceptsFirstMouse:(NSEvent *)e {
  return YES;
}
- (void)showOnScreen:(NSScreen *)screen {
  [self hide];
  _screenFrame = screen.frame;
  emerald::DisplayInfo info;
  info.frame = {screen.frame.origin.x, screen.frame.origin.y,
                screen.frame.size.width, screen.frame.size.height};
  info.visible_frame = {
      screen.visibleFrame.origin.x, screen.visibleFrame.origin.y,
      screen.visibleFrame.size.width, screen.visibleFrame.size.height};
  info.aux_left = {screen.auxiliaryTopLeftArea.origin.x,
                   screen.auxiliaryTopLeftArea.origin.y,
                   screen.auxiliaryTopLeftArea.size.width,
                   screen.auxiliaryTopLeftArea.size.height};
  info.aux_right = {screen.auxiliaryTopRightArea.origin.x,
                    screen.auxiliaryTopRightArea.origin.y,
                    screen.auxiliaryTopRightArea.size.width,
                    screen.auxiliaryTopRightArea.size.height};
  info.safe_top = screen.safeAreaInsets.top;
  const auto compact = emerald::compute_compact_notch_rect(info);
  _compact = NSMakeRect(compact.x, compact.y, compact.width, compact.height);
  // Keep the soft edge outside the hit area, even with another screen above.
  _shadowPanel = panel();
  _shadowPanel.ignoresMouseEvents = YES;
  _shadowPanel.level = NSStatusWindowLevel + 1;
  NSRect shadowFrame = NSInsetRect(self.restingFrame, -16, -16);
  shadowFrame.size.height -= 16;
  [_shadowPanel setFrame:shadowFrame display:NO];
  _shadowPanel.contentView.wantsLayer = YES;
  _shadow = [CALayer layer];
  _shadow.frame = _shadowPanel.contentView.bounds;
  _shadow.shadowColor = NSColor.blackColor.CGColor;
  _shadow.shadowOffset = CGSizeZero;
  _shadow.shadowRadius = 4;
  [_shadowPanel.contentView.layer addSublayer:_shadow];
  _panel = panel();
  [_panel setFrame:self.restingFrame display:NO];
  self.wantsLayer = YES;
  _panel.contentView = self;
  [self syncMeter];

  [_panel orderFrontRegardless];
  _space = [[NotchSpace alloc] initWithPanel:_panel shadow:_shadowPanel];
  self.needsDisplay = YES;
}
- (void)hide {
  [self collapse];
  [self cancelHoverTasks];
  [self stopMotion];
  [_meterTimer invalidate];
  _meterTimer = nil;
  _reveal = {};
  _hover = {};
  _inside = NO;
  _suppressHoverOpen = NO;
  _space = nil;
  [_shadowPanel orderOut:nil];
  _shadowPanel = nil;
  _shadow = nil;
  [_panel orderOut:nil];
  _panel.contentView = nil;
  _panel = nil;
}
- (void)updateTrackingAreas {
  [super updateTrackingAreas];
  for (NSTrackingArea *a in self.trackingAreas)
    if (a.owner == self)
      [self removeTrackingArea:a];
  [self addTrackingArea:[[NSTrackingArea alloc]
                            initWithRect:NSZeroRect
                                 options:NSTrackingActiveAlways |
                                         NSTrackingInVisibleRect |
                                         NSTrackingMouseEnteredAndExited
                                   owner:self
                                userInfo:nil]];
}
- (void)resetCursorRects {
  NSRect clickable = self.bounds;
  if (_expanded && _music) {
    NSCursor *hand = NSCursor.pointingHandCursor;
    CGFloat h = _compact.size.height;
    [self addCursorRect:NSMakeRect(29, 0, 76, h) cursor:hand];
    NSDictionary *track = self.player.track;
    if ([track[@"seek"] boolValue] && [track[@"duration"] doubleValue] > 0)
      [self addCursorRect:NSInsetRect(self.timeline, 0, -8) cursor:hand];
    for (int k : {-1, 0, 1}) {
      NSString *action = [self.player actionForButton:k];
      if (action)
        [self addCursorRect:NSMakeRect(NSMidX(self.timeline) + k * 66 - 23,
                                       h + 120, 46, 46)
                     cursor:hand];
    }
    return;
  }
  if (_expanded)
    clickable.size.height = NSMaxY(self.gardenRect);
  [self addCursorRect:clickable cursor:NSCursor.pointingHandCursor];
}
- (NSRect)restingFrame {
  // Only the rounded shoulders extend beyond the compact body.
  return NSInsetRect(_compact, -5, 0);
}
- (void)cancelHoverTasks {
  [NSObject cancelPreviousPerformRequestsWithTarget:self
                                           selector:@selector(openAfterHover)
                                             object:nil];
  [NSObject cancelPreviousPerformRequestsWithTarget:self
                                           selector:@selector(endHover)
                                             object:nil];
}
- (void)mouseEntered:(NSEvent *)event {
  [self cancelHoverTasks];
  _inside = YES;
  if (_expanded)
    return;
  [self startMotion];
  if (!_suppressHoverOpen)
    [self performSelector:@selector(openAfterHover)
               withObject:nil
               afterDelay:0.3];
}
- (void)openAfterHover {
  if (_inside && !_expanded && !_suppressHoverOpen && _panel.visible &&
      NSPointInRect(NSEvent.mouseLocation, self.restingFrame))
    [self expand];
}
- (void)mouseExited:(NSEvent *)event {
  [self cancelHoverTasks];
  [self performSelector:@selector(endHover) withObject:nil afterDelay:0.1];
}
- (void)endHover {
  // Resizing the panel can send an exit for its previous tracking area.
  if (_expanded && NSPointInRect(NSEvent.mouseLocation, _panel.frame))
    return;
  _inside = NO;
  _suppressHoverOpen = NO;
  if (_expanded)
    [self collapse];
  else
    [self startMotion];
}
- (void)stopMotion {
  [_motionTimer invalidate];
  _motionTimer = nil;
}
- (void)startMotion {
  if (NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion) {
    _reveal = {double(_expanded), 0};
    _hover = {double(_inside && !_expanded), 0};
    [self finishMotion];
    return;
  }
  if (_motionTimer)
    return;
  _lastTick = CACurrentMediaTime();
  if (@available(macOS 14.0, *)) {
    CADisplayLink *link = [self displayLinkWithTarget:self
                                             selector:@selector(stepMotion:)];
    _motionTimer = link;
    [link addToRunLoop:NSRunLoop.mainRunLoop forMode:NSRunLoopCommonModes];
  } else {
    _motionTimer = [NSTimer timerWithTimeInterval:1.0 / 60
                                           target:self
                                         selector:@selector(stepMotion:)
                                         userInfo:nil
                                          repeats:YES];
    [NSRunLoop.mainRunLoop addTimer:_motionTimer forMode:NSRunLoopCommonModes];
  }
}
- (void)stepMotion:(id)sender {
  auto now = CACurrentMediaTime();
  double dt = std::clamp(now - _lastTick, 0.0, 0.1);
  _lastTick = now;
  bool moving = _reveal.advance(_expanded ? 1 : 0, _expanded ? 0.42 : 0.45,
                                _expanded ? 0.8 : 1.0, dt);
  moving |= _hover.advance(_inside && !_expanded ? 1 : 0, 0.38, 0.8, dt);
  self.needsDisplay = YES;
  if (!moving)
    [self finishMotion];
}
- (void)finishMotion {
  [self stopMotion];
  if (!_expanded && !NSEqualRects(_panel.frame, self.restingFrame)) {
    [_panel setFrame:self.restingFrame display:NO];
  }
  self.needsDisplay = YES;
}
- (NSRect)quotaRow:(int)row provider:(int)column {
  constexpr CGFloat gap = 22;
  CGFloat width = (NSWidth(self.bounds) - 56 - 2 * gap) / 3;
  return NSMakeRect(28 + column * (width + gap),
                    NSMaxY(self.gardenRect) + 28 + row * 22, width, 22);
}
- (void)expand {
  [self cancelHoverTasks];
  _expanded = YES;
  [self syncMeter];
  // The expanded panel includes 10 pt on each side for the curved shoulders.
  CGFloat width = MAX(640, _compact.size.width + 20);
  CGFloat x = floor(NSMidX(_compact) - width / 2);
  if (NSWidth(_screenFrame) >= width) {
    x = std::clamp(x, NSMinX(_screenFrame), NSMaxX(_screenFrame) - width);
  }
  NSRect frame =
      NSMakeRect(x, NSMinY(_compact) - 205, width, _compact.size.height + 205);
  [_panel setFrame:frame display:NO];
  self.toolTip = nil;
  _page = 0;
  for (NSUInteger row = 0; row < threadsPerPage; ++row) {
    NSRect rect = self.threadRect;
    rect.origin.y += row * threadRowHeight;
    rect.size.height = threadRowHeight;
    [self addToolTipRect:rect owner:self userData:nullptr];
  }
  for (int column = 0; column < 3; column++)
    for (int row = 0; row < 2; row++)
      [self addToolTipRect:[self quotaRow:row provider:column]
                     owner:self
                  userData:nullptr];
  [_panel makeKeyAndOrderFront:nil];
  [_panel makeFirstResponder:self];
  __weak EmeraldNotch *weak = self;
  _outside =
      [NSEvent addGlobalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown |
                                                     NSEventMaskRightMouseDown |
                                                     NSEventMaskOtherMouseDown
                                             handler:^(NSEvent *event) {
                                               [weak collapse];
                                             }];
  self.onExpand(YES);
  [self startMotion];
}
- (void)collapse {
  [self cancelHoverTasks];
  if (!_expanded)
    return;
  _expanded = NO;
  [self syncMeter];
  if (_outside) {
    [NSEvent removeMonitor:_outside];
    _outside = nil;
  }
  [self removeAllToolTips];
  [_panel resignKeyWindow];
  _inside = NSPointInRect(NSEvent.mouseLocation, self.restingFrame);
  // Esc can trigger a new tracking area while the pointer is still here.
  _suppressHoverOpen = _inside;
  self.onExpand(NO);
  [self startMotion];
}
- (void)cancelOperation:(id)sender {
  [self collapse];
}
- (void)keyDown:(NSEvent *)e {
  if (e.keyCode == 53)
    [self collapse];
  else
    [super keyDown:e];
}
- (void)rightMouseDown:(NSEvent *)event {
  [self collapse];
  self.onMenu();
}
- (NSRect)gardenRect {
  return NSMakeRect(28, _compact.size.height + 4, 106, 108);
}
- (NSRect)threadRect {
  CGFloat x = NSMaxX(self.gardenRect) + 14;
  return NSMakeRect(x, NSMinY(self.gardenRect) + 28,
                    self.bounds.size.width - x - 28,
                    threadsPerPage * threadRowHeight);
}
- (NSUInteger)threadPageCount {
  return (self.threads.count + threadsPerPage - 1) / threadsPerPage;
}
- (void)setThreads:(NSArray<NSDictionary *> *)threads {
  if ([_threads isEqual:threads])
    return;
  _threads = [threads copy];
  if (_page >= self.threadPageCount)
    _page = 0;
  self.needsDisplay = YES;
}
- (NSRange)visibleThreads {
  NSUInteger first = _page * threadsPerPage;
  return NSMakeRange(first, MIN(threadsPerPage, self.threads.count - first));
}
- (void)mouseDown:(NSEvent *)e {
  if (e.modifierFlags & NSEventModifierFlagControl) {
    [self rightMouseDown:e];
    return;
  }
  if (!_expanded) {
    [self expand];
    return;
  }
  NSPoint p = [self convertPoint:e.locationInWindow fromView:nil];
  if (p.y < _compact.size.height && p.x >= 29 && p.x <= 105) {
    _music = p.x >= 67;
    [_panel invalidateCursorRectsForView:self];
    self.needsDisplay = YES;
    return;
  }
  if (_music) {
    [self musicClick:p];
    return;
  }
  NSRect garden = self.gardenRect;
  if (NSPointInRect(p, garden)) {
    if (p.y < NSMinY(garden) + 26) {
      [self collapse];
      self.onRename();
    } else {
      self.onPet();
    }
  } else if (p.y < NSMaxY(garden) && p.x >= NSMaxX(garden)) {
    if (p.y < NSMinY(garden) + 28 && p.x > self.bounds.size.width - 56)
      self.onReload();
    else if (self.threadPageCount > 1) {
      _page = (_page + 1) % self.threadPageCount;
      self.needsDisplay = YES;
    }
  } else if (p.y < NSMaxY(garden))
    [self collapse];
}
- (NSString *)view:(NSView *)view
    stringForToolTip:(NSToolTipTag)tag
               point:(NSPoint)p
            userData:(void *)data {
  if (_music)
    return nil;
  if (NSPointInRect(p, self.threadRect)) {
    NSRange range = self.visibleThreads;
    NSUInteger row = (p.y - NSMinY(self.threadRect)) / threadRowHeight;
    if (row >= range.length)
      return nil;
    NSDictionary *entry = self.threads[range.location + row];
    NSString *title = threadLabel(entry);
    return [entry[@"state"] isEqual:@"waiting"]
               ? [title stringByAppendingString:@" · Waiting"]
               : title;
  }
  const emerald::ProviderUsage *providers[] = {&_usage.codex, &_usage.claude,
                                               &_usage.antigravity};
  for (int column = 0; column < 3; column++) {
    const auto &provider = *providers[column];
    for (int row = 0; row < 2; row++) {
      if (!NSPointInRect(p, [self quotaRow:row provider:column]))
        continue;
      const auto &window = row ? provider.secondary : provider.primary;
      if (_usage.offline || window.resets_at <= 0 || !provider.available ||
          window.used_percent < 0)
        return nil;
      NSDate *date = [NSDate dateWithTimeIntervalSince1970:window.resets_at];
      NSString *reset =
          [NSDateFormatter localizedStringFromDate:date
                                         dateStyle:NSDateFormatterShortStyle
                                         timeStyle:NSDateFormatterShortStyle];
      return [NSString
          stringWithFormat:@"%@ · Resets %@", row ? @"Weekly" : @"5h", reset];
    }
  }
  return nil;
}

- (void)syncMeter {
  BOOL animate =
      self.window && !self.expanded && !_activity.waiting &&
      (_activity.running || self.codingPreview) &&
      !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
  if (!animate) {
    [_meterTimer invalidate];
    _meterTimer = nil;
  } else if (!_meterTimer) {
    __weak EmeraldNotch *weak = self;
    _meterTimer = [NSTimer scheduledTimerWithTimeInterval:0.125
                                                  repeats:YES
                                                    block:^(NSTimer *timer) {
                                                      weak.needsDisplay = YES;
                                                    }];
  }
}
- (void)setCodingPreview:(BOOL)preview {
  _codingPreview = preview;
  [self syncMeter];
  self.needsDisplay = YES;
}
- (NSString *)activitySummary {
  if (!_activity.available)
    return @"Activity unavailable";
  if (_activity.providers.empty())
    return @"No active agents";
  NSMutableArray *parts = [NSMutableArray array];
  for (const auto &[name, count] : _activity.providers)
    [parts
        addObject:[NSString stringWithFormat:@"%s × %d", name.c_str(), count]];
  return [NSString stringWithFormat:@"%d active · %d waiting  —  %@",
                                    _activity.running, _activity.waiting,
                                    [parts componentsJoinedByString:@", "]];
}
- (void)updateActivity:(const emerald::Activity &)activity {
  auto pulse = activity.pulse;
  if (!activity.available || activity.running || activity.waiting) {
    pulse = emerald::Pulse::None;
    _pulseEnd = 0;
  } else if (pulse != emerald::Pulse::None)
    _pulseEnd = CACurrentMediaTime() + 3;
  else if (CACurrentMediaTime() < _pulseEnd && !activity.running &&
           !activity.waiting)
    pulse = _activity.pulse;
  if (_activity.available == activity.available &&
      _activity.providers == activity.providers &&
      _activity.running == activity.running &&
      _activity.waiting == activity.waiting && _activity.pulse == pulse)
    return;
  _activity = activity;
  _activity.pulse = pulse;
  [self syncMeter];
  self.needsDisplay = YES;
}
- (void)updateUsage:(const emerald::DashboardUsage &)usage {
  _usage = usage;
  self.needsDisplay = YES;
}
- (void)updateShadow:(CGContextRef)ctx opacity:(CGFloat)opacity {
  if (opacity <= 0) {
    if (_shadowPanel.visible)
      [_shadowPanel orderOut:nil];
    return;
  }
  // Convert the flipped outline to the passive layer's bottom-left origin.
  CGAffineTransform transform = CGAffineTransformMake(
      1, 0, 0, -1, (_shadow.bounds.size.width - self.bounds.size.width) / 2,
      _shadow.bounds.size.height);
  CGPathRef outline = CGContextCopyPath(ctx);
  CGPathRef path = CGPathCreateCopyByTransformingPath(outline, &transform);
  [CATransaction begin];
  [CATransaction setDisableActions:YES];
  _shadow.shadowPath = path;
  _shadow.shadowOpacity = 0.7 * opacity;
  [CATransaction commit];
  CGPathRelease(path);
  CGPathRelease(outline);
  if (!_shadowPanel.visible)
    [_shadowPanel orderFrontRegardless];
}

- (void)drawSymbol:(NSString *)symbol
                 x:(CGFloat)x
                 y:(CGFloat)y
              size:(CGFloat)size
             color:(NSColor *)color {
  NSImage *image = [NSImage imageWithSystemSymbolName:symbol
                             accessibilityDescription:nil];
  if (!image)
    return;
  NSImage *icon =
      [image imageWithSymbolConfiguration:[NSImageSymbolConfiguration
                                              configurationWithPaletteColors:@[
                                                color
                                              ]]];
  CGFloat k = size / MAX(icon.size.width, icon.size.height);
  [icon drawInRect:NSMakeRect(x - icon.size.width * k / 2,
                              y - icon.size.height * k / 2, icon.size.width * k,
                              icon.size.height * k)
            fromRect:NSZeroRect
           operation:NSCompositingOperationSourceOver
            fraction:1
      respectFlipped:YES
               hints:nil];
}
- (void)drawTabs {
  for (int i = 0; i < 2; i++) {
    CGFloat x = 48 + i * 38, y = _compact.size.height / 2;
    if (i == _music) {
      [rgb(0x18342d) setFill];
      [[NSBezierPath
          bezierPathWithRoundedRect:NSMakeRect(x - 17, y - 12, 34, 24)
                            xRadius:12
                            yRadius:12] fill];
    }
    [self drawSymbol:i ? @"music.note" : @"house.fill"
                   x:x
                   y:y
                size:14
               color:i == _music ? rgb(0x73ffc5) : rgb(0xb2b2bd)];
  }
}
- (void)drawCover:(NSRect)rect {
  [NSGraphicsContext saveGraphicsState];
  NSGraphicsContext.currentContext.imageInterpolation =
      NSImageInterpolationHigh;
  CGFloat radius = MIN(15, rect.size.height / 4);
  [[NSBezierPath bezierPathWithRoundedRect:rect xRadius:radius
                                   yRadius:radius] addClip];
  NSImage *art = self.player.art;
  if (art.size.width > 0 && art.size.height > 0) {
    CGFloat ratio = MIN(art.size.width / rect.size.width,
                        art.size.height / rect.size.height);
    NSSize size = NSMakeSize(rect.size.width * ratio, rect.size.height * ratio);
    [art drawInRect:rect
              fromRect:NSMakeRect((art.size.width - size.width) / 2,
                                  (art.size.height - size.height) / 2,
                                  size.width, size.height)
             operation:NSCompositingOperationSourceOver
              fraction:1
        respectFlipped:YES
                 hints:nil];
  } else {
    [rgb(0x172c26) setFill];
    NSRectFill(rect);
    [self drawSymbol:@"music.note"
                   x:NSMidX(rect)
                   y:NSMidY(rect)
                size:rect.size.height * .32
               color:rgb(0x73ffc5)];
  }
  [NSGraphicsContext restoreGraphicsState];
}
static NSString *clockLabel(double seconds) {
  NSInteger s = (NSInteger)std::clamp(seconds, 0., 3599999.);
  return s >= 3600 ? [NSString stringWithFormat:@"%ld:%02ld:%02ld", s / 3600,
                                                s / 60 % 60, s % 60]
                   : [NSString stringWithFormat:@"%ld:%02ld", s / 60, s % 60];
}
- (NSRect)timeline {
  return NSMakeRect(298, _compact.size.height + 88, NSWidth(self.bounds) - 330,
                    6);
}
- (void)drawMusic {
  CGFloat h = _compact.size.height, w = NSWidth(self.bounds);
  NSDictionary *track = self.player.track;
  if (!track) {
    [self drawSymbol:@"music.note"
                   x:w / 2
                   y:h + 40
                size:30
               color:rgb(0x73ffc5)];
    text(self.player.unavailable ? @"Now Playing unavailable"
                                 : @"Nothing playing",
         w / 2, h + 68, 16, NSColor.whiteColor);
    if (!self.player.unavailable)
      text(@"Play music or a video on your Mac.", w / 2, h + 94, 13,
           rgb(0xaaaab4));
    return;
  }
  [self drawCover:NSMakeRect(28, h + 20, 248, 140)];
  label(track[@"title"], NSMakeRect(298, h + 9, w - 330, 44), 16,
        NSColor.whiteColor, YES);
  label(track[@"artist"], NSMakeRect(298, h + 56, w - 330, 20), 13,
        rgb(0xb5b5bf));
  double position = self.player.position,
         duration = [track[@"duration"] doubleValue];
  NSRect rail = self.timeline;
  [rgb(0x323238) setFill];
  [[NSBezierPath bezierPathWithRoundedRect:rail xRadius:3 yRadius:3] fill];
  if (duration > 0) {
    rail.size.width *= std::clamp(position / duration, 0., 1.);
    [rgb(0x73ffc5) setFill];
    [[NSBezierPath bezierPathWithRoundedRect:rail xRadius:3 yRadius:3] fill];
  }
  text(clockLabel(position), 318, h + 101, 11, rgb(0xb5b5bf));
  text(duration > 0 ? clockLabel(duration) : @"–:––", w - 52, h + 101, 11,
       rgb(0xb5b5bf));
  CGFloat mid = NSMidX(self.timeline);
  [([track[@"toggle"] boolValue] ? NSColor.whiteColor : rgb(0x56565c)) setFill];
  [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(mid - 22, h + 121, 44, 44)]
      fill];
  [self drawSymbol:[track[@"playing"] boolValue] ? @"pause.fill" : @"play.fill"
                 x:mid
                 y:h + 143
              size:19
             color:NSColor.blackColor];
  for (int k : {-1, 1}) {
    NSString *action = [self.player actionForButton:k];
    NSString *symbol = k < 0 ? @"backward.end.fill" : @"forward.end.fill";
    if ([action isEqual:@"rewind"])
      symbol = @"gobackward.15";
    if ([action isEqual:@"forward"])
      symbol = @"goforward.15";
    [self drawSymbol:symbol
                   x:mid + k * 66
                   y:h + 143
                size:20
               color:action ? NSColor.whiteColor : rgb(0x56565c)];
  }
}
- (void)musicClick:(NSPoint)p {
  CGFloat h = _compact.size.height;
  NSDictionary *track = self.player.track;
  if (!track)
    return;
  NSRect rail = self.timeline;
  if (NSPointInRect(p, NSInsetRect(rail, 0, -8)) &&
      [track[@"duration"] doubleValue] > 0)
    [self.player command:@"seek"
                fraction:(p.x - rail.origin.x) / NSWidth(rail)];
  if (fabs(p.y - h - 143) > 23)
    return;
  for (int k : {-1, 0, 1}) {
    if (fabs(p.x - NSMidX(rail) - 66 * k) > 23)
      continue;
    NSString *action = [self.player actionForButton:k];
    if (action)
      [self.player command:action fraction:0];
  }
}

- (void)drawRect:(NSRect)dirty {
  const CGFloat h = _compact.size.height;
  const CGFloat t = _reveal.value;
  CGFloat w = _compact.size.width +
              (self.bounds.size.width - 20 - _compact.size.width) * t;
  CGFloat height = h + 200 * t;
  CGFloat l = (self.bounds.size.width - w) / 2, r = l + w;
  CGFloat top = 5 + 3 * t, bottom = 13 + 13 * t;
  CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
  CGContextClearRect(ctx, NSRectToCGRect(self.bounds));
  CGContextMoveToPoint(ctx, l - top, 0);
  CGContextAddQuadCurveToPoint(ctx, l, 0, l, top);
  CGContextAddLineToPoint(ctx, l, height - bottom);
  CGContextAddQuadCurveToPoint(ctx, l, height, l + bottom, height);
  CGContextAddLineToPoint(ctx, r - bottom, height);
  CGContextAddQuadCurveToPoint(ctx, r, height, r, height - bottom);
  CGContextAddLineToPoint(ctx, r, top);
  CGContextAddQuadCurveToPoint(ctx, r, 0, r + top, 0);
  CGContextClosePath(ctx);
  [self
      updateShadow:ctx
           opacity:std::clamp(_hover.value, 0., 1.) * std::max(0., 1 - 10 * t)];
  CGContextClip(ctx);
  [NSColor.blackColor setFill];
  NSRectFill(self.bounds);
  NSGraphicsContext.currentContext.imageInterpolation =
      NSImageInterpolationNone;
  if (t < 0.35) {
    CGContextSaveGState(ctx);
    CGContextTranslateCTM(ctx, l, 0);
    CGContextSetAlpha(ctx, 1 - t / 0.35);
    CGContextBeginTransparencyLayer(ctx, nullptr);
    BOOL musicIdle =
        self.player.art && [self.player.track[@"playing"] boolValue] &&
        !_activity.running && !_activity.waiting &&
        _activity.pulse == emerald::Pulse::None && !self.codingPreview;
    if (musicIdle)
      [self drawCover:NSMakeRect(7, (h - 22) / 2, 23, 22)];
    else
      [self.sprite drawInRect:NSMakeRect(3, (h - 32) / 2, 32, 32)
                     fromRect:NSZeroRect
                    operation:NSCompositingOperationSourceOver
                     fraction:1
               respectFlipped:YES
                        hints:nil];
    if (!musicIdle && (self.codingPreview || _activity.running)) {
      [rgb(0xb5b6ec) setFill];
      NSRectFill(NSMakeRect(6, h / 2, 3, 7));
      NSRectFill(NSMakeRect(29, h / 2, 3, 7));
    }
    if (_activity.waiting) {
      text([NSString stringWithFormat:@"%d ?", _activity.waiting], w - 19,
           h / 2 - 8, 13, rgb(0xffcd79));
    } else if (self.codingPreview || _activity.running) {
      int count = self.codingPreview ? 3 : _activity.running;
      text(count > 9 ? @"9+" : [NSString stringWithFormat:@"%d", count], w - 28,
           h / 2 - 7, 11, rgb(0x73ffc5));
      [rgb(0x73ffc5) setFill];
      int phase =
          NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion
              ? 0
              : static_cast<int>(fmod(CACurrentMediaTime() * 8, 9));
      for (int i = 0; i < 3; ++i) {
        CGFloat bar = 4 + (i * 4 + phase * 2) % 9;
        NSRectFill(NSMakeRect(w - 18 + i * 4, floor((h - bar) / 2), 2, bar));
      }
    } else if (musicIdle) {
      [self drawSymbol:@"waveform"
                     x:w - 19
                     y:h / 2
                  size:17
                 color:rgb(0x73ffc5)];
    } else if (_activity.pulse != emerald::Pulse::None) {
      BOOL failed = _activity.pulse == emerald::Pulse::Failed;
      text(failed ? @"!" : @"✓", w - 19, h / 2 - 10, 16,
           rgb(failed ? 0xff8591 : 0x73ffc5));
    } else {
      [rgb(0x65efb9) setFill];
      [[NSBezierPath
          bezierPathWithOvalInRect:NSMakeRect(w - 22, h / 2 - 3, 6, 6)] fill];
    }
    CGContextEndTransparencyLayer(ctx);
    CGContextRestoreGState(ctx);
  }
  if (t <= 0.22)
    return;
  const CGFloat opacity = std::clamp((t - 0.22) / 0.78, 0., 1.);
  CGContextSetAlpha(ctx, opacity);
  // Fade the image and labels together, anchored below the camera.
  CGContextBeginTransparencyLayer(ctx, nullptr);
  CGFloat scale = 0.84 + 0.16 * opacity;
  CGContextTranslateCTM(ctx, NSMidX(self.bounds) * (1 - scale),
                        h * (1 - scale));
  CGContextScaleCTM(ctx, scale, scale);
  w = self.bounds.size.width;
  [self drawTabs];
  if (_music) {
    [self drawMusic];
    CGContextEndTransparencyLayer(ctx);
    return;
  }
  NSRect garden = self.gardenRect;
  [NSGraphicsContext saveGraphicsState];
  [[NSBezierPath bezierPathWithRoundedRect:garden xRadius:14
                                   yRadius:14] addClip];
  // Crop the center of the LVGL scene to preserve the pet's proportions.
  NSRect crop = NSMakeRect((self.garden.size.width - NSWidth(garden)) / 2, 0,
                           NSWidth(garden), self.garden.size.height);
  [self.garden drawInRect:garden
                 fromRect:crop
                operation:NSCompositingOperationSourceOver
                 fraction:1
           respectFlipped:YES
                    hints:nil];
  NSGradient *shade = [[NSGradient alloc]
      initWithStartingColor:[NSColor colorWithWhite:0 alpha:0.60]
                endingColor:NSColor.clearColor];
  [shade drawInRect:NSMakeRect(28, h + 4, NSWidth(garden), 32) angle:90];
  [NSGraphicsContext restoreGraphicsState];
  label(self.petName, NSMakeRect(38, h + 10, 86, 17), 12, NSColor.whiteColor);

  NSRect list = self.threadRect;
  CGFloat x = NSMinX(list), width = NSWidth(list);
  NSRange range = self.visibleThreads;
  NSString *heading = @"Threads";
  if (self.threadPageCount > 1)
    heading = [NSString stringWithFormat:@"Threads   %lu/%lu  ›", _page + 1,
                                         self.threadPageCount];
  label(heading, NSMakeRect(x, h + 10, width - 30, 17), 12, rgb(0xccccd3));
  NSString *status = !_usage.live       ? @"DEMO"
                     : _usage.offline   ? @"OFFLINE"
                     : _usage.reloading ? @"SYNC"
                                        : @"";
  if (status.length)
    text(status, w - 81, h + 12, 9, rgb(0xa8a8b1));
  text(@"↻", w - 40, h + 6, 18, NSColor.whiteColor);
  if (!range.length)
    label(@"No active threads", NSMakeRect(x, h + 58, width, 18), 13,
          rgb(0x93939d));
  NSArray *names = @[ @"Codex", @"Claude", @"Antigravity" ];
  NSDictionary *colors = @{
    @"Codex" : rgb(0xc7c7cc),
    @"Claude" : rgb(0xffb488),
    @"Antigravity" : rgb(0xc4a2ff)
  };
  for (NSUInteger i = 0; i < range.length; i++) {
    NSDictionary *entry = self.threads[range.location + i];
    NSColor *titleColor = colors[entry[@"provider"]] ?: NSColor.whiteColor;
    BOOL waiting = [entry[@"state"] isEqual:@"waiting"];
    NSColor *accent = rgb(waiting ? 0xffcd79 : 0x73ffc5);
    CGFloat y = NSMinY(list) + i * threadRowHeight;
    [accent setFill];
    [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(x, y + 7, 6, 6)] fill];
    label(threadLabel(entry), NSMakeRect(x + 12, y + 1, width - 12, 19), 13,
          titleColor);
  }
  const emerald::ProviderUsage providers[] = {_usage.codex, _usage.claude,
                                              _usage.antigravity};
  for (int column = 0; column < 3; column++) {
    const auto &provider = providers[column];
    NSColor *accent = colors[names[column]];
    NSRect first = [self quotaRow:0 provider:column];
    label(names[column],
          NSMakeRect(NSMinX(first), NSMinY(first) - 18, NSWidth(first), 17), 12,
          NSColor.whiteColor);
    for (int row = 0; row < 2; row++) {
      NSRect cell = [self quotaRow:row provider:column];
      int value = remainingPercent(
          (row ? provider.secondary : provider.primary).used_percent);
      CGFloat y = NSMidY(cell);
      label(row ? @"Weekly" : @"5h", NSMakeRect(NSMinX(cell), y - 7, 43, 15),
            11, rgb(0xb8b8c2));
      NSRect track =
          NSMakeRect(NSMinX(cell) + 46, y - 3, NSWidth(cell) - 103, 6);
      [rgb(value < 0 ? 0x1b1b20 : 0x2c2c33) setFill];
      [[NSBezierPath bezierPathWithRoundedRect:track xRadius:3 yRadius:3] fill];
      if (value > 0) {
        track.size.width *= value / 100.;
        [accent setFill];
        [[NSBezierPath bezierPathWithRoundedRect:track xRadius:3
                                         yRadius:3] fill];
      }
      NSString *percent = value == -2 ? @"…"
                          : value < 0
                              ? @"–"
                              : [NSString stringWithFormat:@"%d%% left", value];
      NSDictionary *attrs = @{
        NSFontAttributeName :
            [NSFont monospacedDigitSystemFontOfSize:11
                                             weight:NSFontWeightMedium],
        NSForegroundColorAttributeName : value < 0 || !provider.available
            ? NSColor.lightGrayColor
            : NSColor.whiteColor
      };
      [percent drawAtPoint:NSMakePoint(
                               NSMaxX(cell) -
                                   [percent sizeWithAttributes:attrs].width,
                               y - 7)
            withAttributes:attrs];
    }
  }
  CGContextEndTransparencyLayer(ctx);
}
@end
