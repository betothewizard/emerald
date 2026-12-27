#import "AgentMonitor.h"
#import "Integrations.h"
#import "Notch.h"
#import <Cocoa/Cocoa.h>
#ifdef EMERALD_UPDATES
#import <Sparkle/Sparkle.h>
#endif

#include "DisplaySelection.hpp"
#include "defaults.hpp"
#include "pet_sprite.hpp"
#include "scene.hpp"
#include "usage_client.h"
#include "usage_json.hpp"
#include <array>
#include <chrono>
#include <condition_variable>
#include <cstdio>
#include <cstdlib>
#include <ctime>
#include <fstream>
#include <lvgl.h>
#include <mutex>
#include <string>
#include <sys/stat.h>
#include <thread>
#include <vector>

namespace {
using namespace emerald;

using Frame565 = std::array<uint16_t, width * height>;
alignas(4) Frame565 g_frame565;
std::array<uint8_t, width * height * 4> g_rgba;
bool g_dirty = false;
auto g_start_time = std::chrono::steady_clock::now();

uint32_t elapsed_ms() {
  auto now = std::chrono::steady_clock::now();
  return static_cast<uint32_t>(
      std::chrono::duration_cast<std::chrono::milliseconds>(now - g_start_time)
          .count());
}

void lvgl_flush(lv_display_t *display, const lv_area_t *, uint8_t *) {
  g_dirty = true;
  lv_display_flush_ready(display);
}

void rgb565_to_rgba32(const Frame565 &src,
                      std::array<uint8_t, width * height * 4> &dst) {
  for (size_t i = 0; i < src.size(); ++i) {
    uint16_t p = src[i];
    uint8_t r5 = static_cast<uint8_t>((p >> 11) & 0x1F);
    uint8_t g6 = static_cast<uint8_t>((p >> 5) & 0x3F);
    uint8_t b5 = static_cast<uint8_t>(p & 0x1F);
    dst[i * 4 + 0] = static_cast<uint8_t>((r5 << 3) | (r5 >> 2));
    dst[i * 4 + 1] = static_cast<uint8_t>((g6 << 2) | (g6 >> 4));
    dst[i * 4 + 2] = static_cast<uint8_t>((b5 << 3) | (b5 >> 2));
    dst[i * 4 + 3] = 255;
  }
}

int local_minutes_now() {
  std::time_t t = std::time(nullptr);
  std::tm tm_local{};
  localtime_r(&t, &tm_local);
  return tm_local.tm_hour * 60 + tm_local.tm_min;
}

std::string pet_name_path() {
  const char *home = std::getenv("HOME");
  if (!home)
    return "";
  return std::string(home) +
         "/Library/Application Support/emerald/simulator/pet.txt";
}

void ensure_parent_dirs(const std::string &path) {
  auto slash = path.find('/');
  while (slash != std::string::npos) {
    if (slash > 0) {
      std::string prefix = path.substr(0, slash);
      ::mkdir(prefix.c_str(), 0700);
    }
    slash = path.find('/', slash + 1);
  }
}

std::string load_pet_name() {
  std::string path = pet_name_path();
  if (path.empty())
    return std::string(default_pet_name);
  std::string name;
  std::getline(std::ifstream(path), name);
  return valid_pet_name(name) ? name : std::string(default_pet_name);
}

bool save_pet_name(const std::string &name) {
  if (!valid_pet_name(name))
    return false;
  std::string path = pet_name_path();
  if (path.empty())
    return false;
  ensure_parent_dirs(path);
  std::ofstream out(path);
  return static_cast<bool>(out << name << std::flush);
}

DashboardUsage demo_usage() {
  DashboardUsage u;
  u.codex = {{35}, {60}, true};
  u.claude = {{72}, {24}, true};
  u.antigravity = {{48}, {16}, true};
  u.live = false;
  return u;
}

struct SkyPreset {
  const char *title;
  int minutes; // -1 = live local clock
};

constexpr SkyPreset kSkyPresets[] = {
    {"Auto (Local Clock)", -1},    {"Dawn (06:15)", 6 * 60 + 15},
    {"Day (12:30)", 12 * 60 + 30}, {"Sunset (18:15)", 18 * 60 + 15},
    {"Night (01:00)", 1 * 60},
};

struct LivePoller {
  std::string host;
  int port = 8787;
  bool enabled = false;

  std::mutex mu;
  std::condition_variable cv;
  bool stop = false;
  bool force_refresh = false;
  bool fast_poll = false;
  bool has_update = false;
  DashboardUsage latest;
  std::thread worker;

  void start(const std::string &addr) {
    if (!sim::parse_host_port(addr, host, port))
      return;
    enabled = true;
    latest.live = true;
    latest.reloading = true;
    worker = std::thread([this] { loop(); });
  }

  void set_popover_visible(bool visible) {
    if (!enabled)
      return;
    {
      std::lock_guard<std::mutex> lock(mu);
      fast_poll = visible;
    }
    if (visible)
      cv.notify_one();
  }

  void trigger_reload() {
    if (!enabled)
      return;
    {
      std::lock_guard<std::mutex> lock(mu);
      force_refresh = true;
      latest.reloading = true;
      has_update = true;
    }
    cv.notify_one();
  }

  bool take_update(DashboardUsage &out) {
    std::lock_guard<std::mutex> lock(mu);
    if (!has_update)
      return false;
    out = latest;
    has_update = false;
    return true;
  }

  void shutdown() {
    if (!enabled)
      return;
    {
      std::lock_guard<std::mutex> lock(mu);
      stop = true;
    }
    cv.notify_one();
    if (worker.joinable())
      worker.join();
    enabled = false;
  }

  ~LivePoller() { shutdown(); }

private:
  void loop() {
    bool first = true;
    int warmup_polls = 0;
    for (;;) {
      bool do_refresh = false;
      {
        std::unique_lock<std::mutex> lock(mu);
        if (!first && !force_refresh && !stop) {
          auto interval = (warmup_polls > 0 && warmup_polls < 15)
                              ? std::chrono::seconds(1)
                              : (fast_poll ? std::chrono::seconds(5)
                                           : std::chrono::seconds(30));
          cv.wait_for(lock, interval,
                      [this] { return stop || force_refresh || fast_poll; });
          if (!stop && !force_refresh && fast_poll) {
            // Avoid tight loop while popover stays open.
            cv.wait_for(lock, std::chrono::seconds(5),
                        [this] { return stop || force_refresh; });
          }
        }
        if (stop)
          return;
        do_refresh = force_refresh;
        force_refresh = false;
        first = false;
      }

      std::string body;
      bool ok = do_refresh ? sim::http_request_loopback(host, port, "POST",
                                                        "/v1/refresh", 20, body)
                           : sim::http_request_loopback(host, port, "GET",
                                                        "/v1/usage", 5, body);

      DashboardUsage parsed;
      int64_t now_unix = static_cast<int64_t>(std::time(nullptr));
      bool parsed_ok = ok && parse_bundle_json(body, now_unix, parsed);

      const bool all_empty = parsed_ok && !parsed.codex.available &&
                             !parsed.claude.available &&
                             !parsed.antigravity.available &&
                             parsed.codex.primary.used_percent == -1 &&
                             parsed.claude.primary.used_percent == -1 &&
                             parsed.antigravity.primary.used_percent == -1;

      std::lock_guard<std::mutex> lock(mu);
      if (parsed_ok) {
        latest = parsed;
        latest.live = true;
        latest.offline = false;
        if (all_empty && warmup_polls < 15) {
          warmup_polls++;
          latest.reloading = true;
        } else {
          warmup_polls = 15;
          latest.reloading = force_refresh;
        }
      } else {
        latest.live = true;
        latest.offline = true;
        latest.reloading = force_refresh;
      }
      has_update = true;
    }
  }
};

// Renders the shared 32x32 Mầm lá sprite at 1:1 Retina pixels (16x16pt @2x) so
// the Menu Bar icon matches the pet inside the popover pixel-for-pixel.
NSImage *make_menubar_icon() {
  constexpr int px = emerald::pet_sprite_size;
  constexpr CGFloat pt = static_cast<CGFloat>(px) / 2.0;

  NSBitmapImageRep *rep = [[NSBitmapImageRep alloc]
      initWithBitmapDataPlanes:nil
                    pixelsWide:px
                    pixelsHigh:px
                 bitsPerSample:8
               samplesPerPixel:4
                      hasAlpha:YES
                      isPlanar:NO
                colorSpaceName:NSCalibratedRGBColorSpace
                   bytesPerRow:px * 4
                  bitsPerPixel:32];
  uint8_t *buf = [rep bitmapData];
  std::memset(buf, 0, px * px * 4);

  const emerald::PetGrid sprite = emerald::compose_pet_sprite();
  for (int y = 0; y < px; ++y) {
    for (int x = 0; x < px; ++x) {
      uint32_t rgb = 0;
      if (!emerald::pet_palette_rgb(sprite[y][x], rgb))
        continue;
      size_t idx = static_cast<size_t>(y * px + x) * 4;
      buf[idx + 0] = static_cast<uint8_t>((rgb >> 16) & 0xFF);
      buf[idx + 1] = static_cast<uint8_t>((rgb >> 8) & 0xFF);
      buf[idx + 2] = static_cast<uint8_t>(rgb & 0xFF);
      buf[idx + 3] = 255;
    }
  }

  NSImage *img = [[NSImage alloc] initWithSize:NSMakeSize(pt, pt)];
  [img addRepresentation:rep];
  [img setTemplate:NO];
  return img;
}

// Scale the same pet for the alert without smoothing the pixel art.
NSImage *make_rename_icon() {
  NSImage *pet = make_menubar_icon();
  return [NSImage imageWithSize:NSMakeSize(64, 64)
                        flipped:NO
                 drawingHandler:^BOOL(NSRect bounds) {
                   NSGraphicsContext.currentContext.imageInterpolation =
                       NSImageInterpolationNone;
                   [pet drawInRect:bounds];
                   return YES;
                 }];
}

int run_headless_test() {
  lv_init();
  lv_tick_set_cb(elapsed_ms);
  auto *d = lv_display_create(width, height);
  lv_display_set_buffers(d, g_frame565.data(), nullptr, sizeof(g_frame565),
                         LV_DISPLAY_RENDER_MODE_FULL);
  lv_display_set_flush_cb(d, lvgl_flush);

  mount(demo_usage());
  set_local_minutes(12 * 60 + 30);
  tick(1000);
  lv_refr_now(nullptr);
  if (!g_dirty)
    return 1;
  rgb565_to_rgba32(g_frame565, g_rgba);
  if (g_rgba[3] != 255)
    return 1;
  if (tap(160, 120, 1000) != Action::Pet)
    return 1;
  if (tap(300, 14, 1000) != Action::Reload)
    return 1;
  lv_deinit();
  return 0;
}

emerald::DisplayInfo describeScreen(NSScreen *screen) {
  emerald::DisplayInfo info;
  NSNumber *num = screen.deviceDescription[@"NSScreenNumber"];
  CGDirectDisplayID display_id =
      num ? static_cast<CGDirectDisplayID>(num.unsignedIntValue) : 0;
  if (display_id != 0 && CGDisplayIsBuiltin(display_id)) {
    info.id = "builtin";
  } else if (display_id != 0) {
    uint32_t vendor = CGDisplayVendorNumber(display_id);
    uint32_t model = CGDisplayModelNumber(display_id);
    uint32_t serial = CGDisplaySerialNumber(display_id);
    char buf[64];
    if (serial != 0) {
      std::snprintf(buf, sizeof(buf), "%x:%x:%x", vendor, model, serial);
    } else {
      std::snprintf(buf, sizeof(buf), "%x:%x:id-%u", vendor, model, display_id);
    }
    info.id = buf;
  }
  NSString *name = screen.localizedName ?: @"Display";
  info.name = name.UTF8String;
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
  return info;
}

emerald::DisplayPreference loadDisplayPreference() {
  NSUserDefaults *defaults = NSUserDefaults.standardUserDefaults;
  NSString *mode = [defaults stringForKey:@"notchDisplayMode"] ?: @"auto";
  NSString *target_id = [defaults stringForKey:@"notchDisplayId"] ?: @"";
  NSString *target_name = [defaults stringForKey:@"notchDisplayName"] ?: @"";
  return emerald::parse_display_preference(
      mode.UTF8String, target_id.UTF8String, target_name.UTF8String);
}

void saveDisplayPreference(const emerald::DisplayPreference &pref) {
  NSUserDefaults *defaults = NSUserDefaults.standardUserDefaults;
  std::string mode = emerald::serialize_display_mode(pref.mode);
  [defaults setObject:[NSString stringWithUTF8String:mode.c_str()]
               forKey:@"notchDisplayMode"];
  if (pref.mode == emerald::DisplayMode::Specific) {
    [defaults setObject:[NSString stringWithUTF8String:pref.target_id.c_str()]
                 forKey:@"notchDisplayId"];
    [defaults setObject:[NSString stringWithUTF8String:pref.target_name.c_str()]
                 forKey:@"notchDisplayName"];
  } else {
    [defaults removeObjectForKey:@"notchDisplayId"];
    [defaults removeObjectForKey:@"notchDisplayName"];
  }
}

} // namespace

@interface EmeraldSceneView : NSView
@property(nonatomic, copy) void (^onTap)(int x, int y);
@end

@implementation EmeraldSceneView

- (BOOL)isFlipped {
  return YES;
}

- (void)drawRect:(NSRect)dirtyRect {
  (void)dirtyRect;
  CGContextRef ctx = [[NSGraphicsContext currentContext] CGContext];
  if (!ctx)
    return;

  CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
  CGDataProviderRef provider = CGDataProviderCreateWithData(
      nullptr, g_rgba.data(), g_rgba.size(), nullptr);
  CGImageRef img = CGImageCreate(
      emerald::width, emerald::height, 8, 32, emerald::width * 4, cs,
      kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big, provider,
      nullptr, false, kCGRenderingIntentDefault);
  if (img) {
    CGContextSaveGState(ctx);
    CGContextSetInterpolationQuality(ctx, kCGInterpolationNone);
    CGContextTranslateCTM(ctx, 0, self.bounds.size.height);
    CGContextScaleCTM(ctx, 1.0, -1.0);
    CGContextDrawImage(ctx, self.bounds, img);
    CGContextRestoreGState(ctx);
    CGImageRelease(img);
  }
  CGDataProviderRelease(provider);
  CGColorSpaceRelease(cs);
}

- (void)updateTrackingAreas {
  [super updateTrackingAreas];
  for (NSTrackingArea *area in self.trackingAreas)
    if (area.owner == self)
      [self removeTrackingArea:area];
  [self addTrackingArea:[[NSTrackingArea alloc]
                            initWithRect:NSZeroRect
                                 options:NSTrackingMouseMoved |
                                         NSTrackingMouseEnteredAndExited |
                                         NSTrackingCursorUpdate |
                                         NSTrackingActiveAlways |
                                         NSTrackingInVisibleRect
                                   owner:self
                                userInfo:nil]];
}

- (void)mouseEntered:(NSEvent *)event {
  [self mouseMoved:event];
}
- (void)cursorUpdate:(NSEvent *)event {
  [self mouseMoved:event];
}
- (void)mouseExited:(NSEvent *)event {
  emerald::hover(-1, -1, elapsed_ms());
  [NSCursor.arrowCursor set];
}
- (void)mouseMoved:(NSEvent *)event {
  NSPoint pt = [self scenePoint:event];
  auto action = emerald::hover(pt.x, pt.y, elapsed_ms());
  [(action == emerald::Action::None ? NSCursor.arrowCursor
                                    : NSCursor.pointingHandCursor) set];
}

- (NSPoint)scenePoint:(NSEvent *)event {
  NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
  if (self.bounds.size.width <= 0 || self.bounds.size.height <= 0)
    return NSMakePoint(-1, -1);
  return NSMakePoint(pt.x * emerald::width / self.bounds.size.width,
                     pt.y * emerald::height / self.bounds.size.height);
}

- (void)mouseDown:(NSEvent *)event {
  NSPoint pt = [self scenePoint:event];
  if (self.onTap)
    self.onTap(pt.x, pt.y);
}

@end

@interface EmeraldAppDelegate
    : NSObject <NSApplicationDelegate, NSPopoverDelegate>
@property(nonatomic, strong) EmeraldNotch *notch;
@property(nonatomic) BOOL forceMenu;
@property(nonatomic, strong) NSStatusItem *statusItem;
@property(nonatomic, strong) NSPopover *popover;
@property(nonatomic, strong) EmeraldSceneView *sceneView;
@property(nonatomic, strong) NSTimer *renderTimer;
@property(nonatomic, strong) NSTask *companionTask;
#ifdef EMERALD_UPDATES
@property(nonatomic, strong) SPUStandardUpdaterController *updates;
#endif
@property(nonatomic, assign) BOOL demoMode;
@property(nonatomic, assign) int skyIndex;
@property(nonatomic, copy) NSString *companionAddr;
@end

@implementation EmeraldAppDelegate {
  LivePoller _poller;
  NSSound *_doneSound;
  AgentMonitor *_monitor;
  BOOL _t3Available;
  DashboardUsage _usage;
}

- (NSArray<CLIIntegration *> *)integrations {
  return [CLIIntegration providersAtHome:NSHomeDirectory()
                             environment:NSProcessInfo.processInfo.environment];
}

- (void)configureIntegrations:(NSArray<CLIIntegration *> *)items
                      enabled:(BOOL)enabled {
  NSMutableArray *messages = [NSMutableArray array];
  for (CLIIntegration *item in items) {
    NSString *problem = [item setEnabled:enabled
                               resources:NSBundle.mainBundle.resourcePath];
    if (problem)
      [messages
          addObject:[NSString
                        stringWithFormat:
                            @"%@ — %@\n%@", item.name, problem,
                            item.config.stringByAbbreviatingWithTildeInPath]];
    else if (enabled && [item.name isEqual:@"Codex CLI"])
      [messages addObject:@"In Codex, open /hooks and trust the emerald "
                          @"hooks to enable CLI tracking."];
  }
  if (!messages.count)
    return;
  NSAlert *notice = [NSAlert new];
  notice.icon = make_rename_icon();
  notice.messageText = @"CLI integrations";
  notice.informativeText = [messages componentsJoinedByString:@"\n\n"];
  [NSApp activateIgnoringOtherApps:YES];
  [notice runModal];
}

- (void)toggleIntegration:(NSMenuItem *)sender {
  CLIIntegration *item = sender.representedObject;
  [self configureIntegrations:@[ item ]
                      enabled:sender.state != NSControlStateValueOn];
}

- (void)offerIntegrations {
  NSUserDefaults *prefs = NSUserDefaults.standardUserDefaults;
  if (self.demoMode || [prefs boolForKey:@"cliSetupShown"])
    return;
  NSStackView *stack = [NSStackView new];
  stack.orientation = NSUserInterfaceLayoutOrientationVertical;
  stack.alignment = NSLayoutAttributeLeading;
  stack.spacing = 8;
  NSMutableArray *choices = [NSMutableArray array];
  for (CLIIntegration *item in self.integrations) {
    if (!item.detected || item.installed)
      continue;
    NSButton *box = [NSButton checkboxWithTitle:item.name
                                         target:nil
                                         action:nil];
    box.state = NSControlStateValueOn;
    box.toolTip = item.config;
    [stack addArrangedSubview:box];
    [choices addObject:item];
  }
  if (!choices.count)
    return;
  stack.frame = NSMakeRect(0, 0, 240, stack.fittingSize.height);
  NSAlert *alert = [NSAlert new];
  alert.icon = make_rename_icon();
  alert.messageText = @"Show your agents on the notch?";
  alert.informativeText = @"emerald adds activity hooks to the selected CLIs. "
                          @"Chimes work even when "
                          @"emerald is closed. Manage them in Integrations.";
  alert.accessoryView = stack;
  [alert addButtonWithTitle:@"Enable"];
  [alert addButtonWithTitle:@"Skip"];
  [NSApp activateIgnoringOtherApps:YES];
  NSModalResponse response = [alert runModal];
  if (response != NSAlertFirstButtonReturn &&
      response != NSAlertSecondButtonReturn)
    return;
  [prefs setBool:YES forKey:@"cliSetupShown"];
  if (response == NSAlertFirstButtonReturn) {
    NSMutableArray *selected = [NSMutableArray array];
    for (NSUInteger i = 0; i < choices.count; ++i)
      if (((NSButton *)stack.arrangedSubviews[i]).state ==
          NSControlStateValueOn)
        [selected addObject:choices[i]];
    [self configureIntegrations:selected enabled:YES];
  }
}

- (void)toggleT3:(NSMenuItem *)sender {
  [NSUserDefaults.standardUserDefaults
      setBool:sender.state == NSControlStateValueOn
       forKey:@"disableT3Activity"];
}
- (void)receiveActivity:(NSDictionary *)summary {
  _t3Available = [summary[@"t3"] boolValue];
  emerald::Activity state;
  state.available = true;
  state.running = [summary[@"running"] intValue];
  state.waiting = [summary[@"waiting"] intValue];
  NSDictionary *names =
      @{@"codex" : @"Codex", @"agy" : @"Antigravity", @"claude" : @"Claude"};
  for (NSString *key in summary[@"providers"]) {
    NSString *name = names[key] ?: @"Other";
    state.providers[name.UTF8String] += [summary[@"providers"][key] intValue];
  }
  // Standalone hooks report provider and state but have no thread title.
  NSMutableArray *threads = [NSMutableArray array];
  NSMutableDictionary *remaining = [summary[@"providers"] mutableCopy];
  for (NSDictionary *thread in summary[@"threads"]) {
    NSString *key = thread[@"provider"];
    remaining[key] = @([remaining[key] intValue] - 1);
    [threads addObject:@{
      @"title" : thread[@"title"],
      @"provider" : names[key] ?: key,
      @"state" : thread[@"state"]
    }];
  }
  for (NSString *key in
       [remaining.allKeys sortedArrayUsingSelector:@selector(compare:)]) {
    for (int i = 0; i < [remaining[key] intValue]; i++) {
      NSString *name = names[key] ?: key;
      [threads addObject:@{@"provider" : name, @"state" : @"running"}];
    }
  }
  self.notch.threads = threads;
  int done = [summary[@"done"] intValue];
  if (done)
    state.pulse = emerald::Pulse::Completed;
  if ([summary[@"failed"] boolValue])
    state.pulse = emerald::Pulse::Failed;
  if (state.running || state.waiting || done)
    self.notch.codingPreview = NO;
  [self.notch updateActivity:state];
  for (int i = 0; i < done; i++) {
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)i * NSEC_PER_SEC),
                   dispatch_get_main_queue(), ^{
                     [self playDoneSound:NO];
                   });
  }
}
- (void)addIntegrationsToMenu:(NSMenu *)menu {
  NSMenu *submenu = [[NSMenu alloc] initWithTitle:@"Integrations"];
  [menu addItemWithTitle:self.notch.activitySummary
                  action:nil
           keyEquivalent:@""];
  NSMenuItem *t3 = [submenu addItemWithTitle:@"T3 Code"
                                      action:@selector(toggleT3:)
                               keyEquivalent:@""];
  t3.target = self;
  t3.state =
      [NSUserDefaults.standardUserDefaults boolForKey:@"disableT3Activity"]
          ? NSControlStateValueOff
          : NSControlStateValueOn;
  t3.toolTip =
      _t3Available
          ? @"Reading local run status"
          : @"Requires T3 Code desktop and a compatible local database";
  [submenu addItem:NSMenuItem.separatorItem];
  for (CLIIntegration *item in self.integrations) {
    NSMenuItem *toggle = [submenu addItemWithTitle:item.name
                                            action:@selector(toggleIntegration:)
                                     keyEquivalent:@""];
    toggle.target = self;
    toggle.representedObject = item;
    toggle.state =
        item.installed ? NSControlStateValueOn : NSControlStateValueOff;
    toggle.toolTip = item.config;
  }
  [menu addItemWithTitle:@"Integrations" action:nil keyEquivalent:@""].submenu =
      submenu;
  NSString *selected = [self soundOutput];
  NSMenu *sounds = [[NSMenu alloc] initWithTitle:@"Sound Effects"];
  for (NSString *choice in @[ @"Mac", @"ESP32", @"Off" ]) {
    NSMenuItem *item = [sounds addItemWithTitle:choice
                                         action:@selector(setSoundOutput:)
                                  keyEquivalent:@""];
    item.target = self;
    item.state = [choice isEqual:selected] ? NSControlStateValueOn
                                           : NSControlStateValueOff;
  }
  [sounds addItem:NSMenuItem.separatorItem];
  NSMenuItem *test = [sounds addItemWithTitle:@"Test Sound"
                                       action:@selector(testSound:)
                                keyEquivalent:@""];
  test.target = self;
  sounds.autoenablesItems = NO;
  test.enabled = ![selected isEqual:@"Off"];
  [menu addItemWithTitle:@"Sound Effects" action:nil keyEquivalent:@""]
      .submenu = sounds;
}

- (NSString *)soundOutput {
  NSUserDefaults *prefs = NSUserDefaults.standardUserDefaults;
  if ([prefs boolForKey:@"esp32DoneSound"])
    return @"ESP32";
  return [prefs boolForKey:@"muteDoneSound"] ? @"Off" : @"Mac";
}

- (void)setSoundOutput:(NSMenuItem *)item {
  NSUserDefaults *prefs = NSUserDefaults.standardUserDefaults;
  [_doneSound stop];
  // Older helpers only understand mute. Keep them quiet on the ESP32 route.
  [prefs setBool:![item.title isEqual:@"Mac"] forKey:@"muteDoneSound"];
  [prefs setBool:[item.title isEqual:@"ESP32"] forKey:@"esp32DoneSound"];
  if ([item.title isEqual:@"ESP32"])
    [self updateSoundHelper];
}

- (void)updateSoundHelper {
  for (CLIIntegration *item in self.integrations) {
    if (item.installed) {
      NSString *problem =
          [item installSoundHelper:NSBundle.mainBundle.resourcePath];
      if (problem)
        NSLog(@"%@", problem);
      break; // All integrations share one helper.
    }
  }
}

- (void)testSound:(id)sender {
  [self playDoneSound:YES];
}

- (void)playDoneSound:(BOOL)preview {
  NSString *output = [self soundOutput];
  if ([output isEqual:@"Off"])
    return;
  if ([output isEqual:@"Mac"]) {
    if (!_doneSound)
      _doneSound = [NSSound soundNamed:@"done"];
    [_doneSound play];
    return;
  }
  // Send a payload-free local signal. The LAN companion owns the board
  // connection.
  dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
    NSTask *task = [NSTask new];
    task.executableURL = [NSURL fileURLWithPath:@"/bin/sh"];
    task.arguments = @[
      [NSBundle.mainBundle.resourcePath
          stringByAppendingPathComponent:@"chime"],
      @"--esp32"
    ];
    task.standardInput = NSFileHandle.fileHandleWithNullDevice;
    task.standardOutput = NSFileHandle.fileHandleWithNullDevice;
    task.standardError = NSFileHandle.fileHandleWithNullDevice;
    BOOL sent = [task launchAndReturnError:nil];
    if (sent) {
      [task waitUntilExit];
      sent = task.terminationStatus == 0;
    }
    if (!sent && preview) {
      dispatch_async(dispatch_get_main_queue(), ^{
        NSAlert *alert = [NSAlert new];
        alert.icon = make_rename_icon();
        alert.messageText = @"ESP32 unavailable";
        alert.informativeText =
            @"Check that the board is online and the LAN companion is running. "
            @"Both need speaker support.";
        [NSApp activateIgnoringOtherApps:YES];
        [alert runModal];
      });
    }
  });
}

- (void)startCompanionIfNeeded {
  if (self.demoMode)
    return;
  std::string host;
  int port = 8787;
  if (!emerald::sim::parse_host_port(self.companionAddr.UTF8String, host, port))
    return;
  std::string health;
  if (emerald::sim::http_request_loopback(host, port, "GET", "/v1/health", 1,
                                          health)) {
    return; // Already running (e.g. LaunchAgent or terminal).
  }

  NSFileManager *fm = [NSFileManager defaultManager];
  NSString *execDir = [[[NSBundle mainBundle] executablePath]
      stringByDeletingLastPathComponent];
  NSString *home = NSHomeDirectory();
  NSArray<NSString *> *candidates = @[
    [execDir stringByAppendingPathComponent:@"emerald"],
    [home stringByAppendingPathComponent:@".local/bin/emerald"],
    @"build/emerald",
  ];
  NSString *binPath = nil;
  for (NSString *candidate in candidates) {
    if ([fm isExecutableFileAtPath:candidate]) {
      binPath = candidate;
      break;
    }
  }
  if (!binPath)
    return;

  NSTask *task = [[NSTask alloc] init];
  task.executableURL = [NSURL fileURLWithPath:binPath];
  task.arguments = @[ @"serve", @"--addr", self.companionAddr ];

  NSMutableDictionary<NSString *, NSString *> *env =
      [[[NSProcessInfo processInfo] environment] mutableCopy];
  NSString *curPath = env[@"PATH"] ?: @"/usr/bin:/bin";
  NSString *extraPath =
      [NSString stringWithFormat:@"%@/.vite-plus/bin:%@/.local/bin:/opt/"
                                 @"homebrew/bin:/usr/local/bin:%@",
                                 home, home, curPath];
  env[@"PATH"] = extraPath;
  task.environment = env;
  task.standardOutput = [NSFileHandle fileHandleWithNullDevice];
  task.standardError = [NSFileHandle fileHandleWithNullDevice];

  NSError *err = nil;
  if ([task launchAndReturnError:&err]) {
    self.companionTask = task;
  }
}

- (void)renderNow {
  if (self.skyIndex == 0) {
    emerald::set_local_minutes(local_minutes_now());
  }
  emerald::DashboardUsage updated;
  if (_poller.take_update(updated)) {
    _usage = updated;
    emerald::update_usage(updated);
  }
  emerald::tick(elapsed_ms());
  lv_refr_now(nullptr);
  if (g_dirty) {
    rgb565_to_rgba32(g_frame565, g_rgba);
    g_dirty = false;
    if (self.notch.expanded) {
      // Crop away the desktop header and quota grid. Copy the frame before LVGL
      // reuses it.
      NSBitmapImageRep *image = [[NSBitmapImageRep alloc]
          initWithBitmapDataPlanes:nil
                        pixelsWide:320
                        pixelsHigh:114
                     bitsPerSample:8
                   samplesPerPixel:4
                          hasAlpha:YES
                          isPlanar:NO
                    colorSpaceName:NSCalibratedRGBColorSpace
                       bytesPerRow:1280
                      bitsPerPixel:32];
      memcpy(image.bitmapData, g_rgba.data() + 60 * 1280, 114 * 1280);
      NSImage *garden = [[NSImage alloc] initWithSize:NSMakeSize(320, 114)];
      [garden addRepresentation:image];
      self.notch.garden = garden;
      [self.notch updateUsage:_usage];
    } else
      [self.sceneView setNeedsDisplay:YES];
  }
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
  (void)notification;
  [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];

  lv_init();
  lv_tick_set_cb(elapsed_ms);
  auto *disp = lv_display_create(emerald::width, emerald::height);
  lv_display_set_buffers(disp, g_frame565.data(), nullptr, sizeof(g_frame565),
                         LV_DISPLAY_RENDER_MODE_FULL);
  lv_display_set_flush_cb(disp, lvgl_flush);

  if (self.demoMode) {
    _usage = demo_usage();
    emerald::mount(_usage);
  } else {
    emerald::DashboardUsage initial;
    initial.live = true;
    initial.reloading = true;
    _usage = initial;
    emerald::mount(initial);
  }
  emerald::show_name(load_pet_name());
  emerald::set_local_minutes(local_minutes_now());
  emerald::tick(0);
  lv_refr_now(nullptr);
  rgb565_to_rgba32(g_frame565, g_rgba);
  g_dirty = false;

  [self startCompanionIfNeeded];
  if (!self.demoMode) {
    _poller.start(self.companionAddr.UTF8String);
  }

  // Popover hosting the exact 320x240 shared LVGL scene (640x480px on Retina).
  self.sceneView = [[EmeraldSceneView alloc]
      initWithFrame:NSMakeRect(0, 0, emerald::width, emerald::height)];
  __weak typeof(self) weakSelf = self;
  self.sceneView.onTap = ^(int x, int y) {
    __strong typeof(self) strongSelf = weakSelf;
    if (!strongSelf)
      return;
    auto action = emerald::click(x, y, elapsed_ms());
    if (action == emerald::Action::Rename) {
      [strongSelf.popover close];
      [strongSelf menuRenamePet:nil];
      return;
    }
    if (action == emerald::Action::Reload) {
      strongSelf->_poller.trigger_reload();
    }
    [strongSelf renderNow];
  };

  NSViewController *vc = [[NSViewController alloc] init];
  vc.view = self.sceneView;

  self.popover = [[NSPopover alloc] init];
  self.popover.contentViewController = vc;
  self.popover.contentSize = NSMakeSize(emerald::width, emerald::height);
  self.popover.behavior = NSPopoverBehaviorTransient;
  self.popover.animates = YES;
  self.popover.delegate = self;

  self.notch = [[EmeraldNotch alloc] initWithFrame:NSZeroRect];
  self.notch.sprite = make_menubar_icon();
  self.notch.player = [NowPlaying new];
  self.notch.player.changed = ^{
    [weakSelf.notch.window invalidateCursorRectsForView:weakSelf.notch];
    weakSelf.notch.needsDisplay = YES;
  };
  self.notch.petName = [NSString stringWithUTF8String:load_pet_name().c_str()];
  self.notch.onExpand = ^(BOOL expanded) {
    if (expanded)
      [weakSelf beginRendering];
    else
      [weakSelf endRendering];
  };
  self.notch.onMenu = ^{
    [weakSelf showContextMenu];
  };
  self.notch.onPet = ^{
    emerald::tap(160, 120, elapsed_ms());
    [weakSelf renderNow];
  };
  self.notch.onReload = ^{
    [weakSelf menuReload:nil];
  };
  self.notch.onRename = ^{
    [weakSelf menuRenamePet:nil];
  };
  [[NSNotificationCenter defaultCenter]
      addObserver:self
         selector:@selector(placeSurface:)
             name:NSApplicationDidChangeScreenParametersNotification
           object:nil];
  [self placeSurface:nil];
#ifdef EMERALD_UPDATES
  if (!self.demoMode)
    self.updates =
        [[SPUStandardUpdaterController alloc] initWithUpdaterDelegate:nil
                                                   userDriverDelegate:nil];
#endif
  if (!self.demoMode) {
    // Migrate only integrations that the user already enabled. Never trust
    // a hook on their behalf or re-enable a removed Stop hook.
    NSMutableArray *legacy = [NSMutableArray array];
    for (CLIIntegration *item in self.integrations)
      if (item.installed && !item.tracksActivity)
        [legacy addObject:item];
    if ([[self soundOutput] isEqual:@"ESP32"])
      [self updateSoundHelper];
    _monitor = [AgentMonitor new];
    [_monitor start:^(NSDictionary *summary) {
      [weakSelf receiveActivity:summary];
    }];
    if (legacy.count && ![NSUserDefaults.standardUserDefaults
                            boolForKey:@"cliActivityMigrated"]) {
      [NSUserDefaults.standardUserDefaults setBool:YES
                                            forKey:@"cliActivityMigrated"];
      dispatch_async(dispatch_get_main_queue(), ^{
        [weakSelf configureIntegrations:legacy enabled:YES];
      });
    }
  }
  dispatch_async(dispatch_get_main_queue(), ^{
    [weakSelf offerIntegrations];
  });
}

- (void)placeSurface:(NSNotification *)note {
  [self.popover close];
  [self.notch hide];
  NSArray<NSScreen *> *screens = NSScreen.screens;
  std::vector<emerald::DisplayInfo> infos;
  infos.reserve(screens.count);
  for (NSScreen *screen in screens)
    infos.push_back(describeScreen(screen));

  const int chosen = emerald::select_notch_display(
      infos, loadDisplayPreference(), self.forceMenu);
  if (chosen >= 0 && chosen < static_cast<int>(screens.count)) {
    if (self.statusItem) {
      [NSStatusBar.systemStatusBar removeStatusItem:self.statusItem];
      self.statusItem = nil;
    }
    [self.notch showOnScreen:screens[chosen]];
    if (!self.demoMode)
      [self.notch.player start];
    return;
  }
  [self.notch.player stop];
  if (self.statusItem)
    return;
  self.statusItem = [[NSStatusBar systemStatusBar]
      statusItemWithLength:NSVariableStatusItemLength];
  NSStatusBarButton *button = self.statusItem.button;
  button.image = make_menubar_icon();
  button.toolTip =
      @"emerald — click to view pet & AI quotas, right-click for menu";
  button.target = self;
  button.action = @selector(statusBarClicked:);
  [button sendActionOn:(NSEventMaskLeftMouseUp | NSEventMaskRightMouseUp)];
}

- (void)addDisplayMenuTo:(NSMenu *)menu {
  NSMenu *sub = [[NSMenu alloc] init];
  const auto pref = loadDisplayPreference();
  NSArray<NSScreen *> *screens = NSScreen.screens;
  std::vector<emerald::DisplayInfo> infos;
  infos.reserve(screens.count);
  for (NSScreen *screen in screens)
    infos.push_back(describeScreen(screen));

  NSMenuItem *autoItem =
      [[NSMenuItem alloc] initWithTitle:@"Auto (Notch Display)"
                                 action:@selector(menuPickDisplayAuto:)
                          keyEquivalent:@""];
  autoItem.target = self;
  autoItem.state = (!self.forceMenu && pref.mode == emerald::DisplayMode::Auto)
                       ? NSControlStateValueOn
                       : NSControlStateValueOff;
  [sub addItem:autoItem];

  if (!infos.empty()) {
    [sub addItem:[NSMenuItem separatorItem]];
    const int matched = pref.mode == emerald::DisplayMode::Specific
                            ? emerald::select_notch_display(infos, pref, false)
                            : -1;
    // Count duplicate names so identical monitors stay distinguishable.
    NSMutableDictionary<NSString *, NSNumber *> *counts =
        [NSMutableDictionary dictionary];
    for (const auto &info : infos) {
      NSString *name = [NSString stringWithUTF8String:info.name.c_str()];
      counts[name] = @(counts[name].integerValue + 1);
    }
    NSMutableDictionary<NSString *, NSNumber *> *seen =
        [NSMutableDictionary dictionary];
    for (int i = 0; i < static_cast<int>(infos.size()); ++i) {
      const auto &info = infos[i];
      NSString *base = [NSString stringWithUTF8String:info.name.c_str()];
      NSString *title = base;
      if (counts[base].integerValue > 1) {
        NSInteger idx = seen[base].integerValue + 1;
        seen[base] = @(idx);
        title = [NSString stringWithFormat:@"%@ (%ld)", base, (long)idx];
      }
      NSMenuItem *item =
          [[NSMenuItem alloc] initWithTitle:title
                                     action:@selector(menuPickDisplayScreen:)
                              keyEquivalent:@""];
      item.target = self;
      item.representedObject = @{
        @"id" : [NSString stringWithUTF8String:info.id.c_str()],
        @"name" : base,
      };
      item.state = (!self.forceMenu && matched == i) ? NSControlStateValueOn
                                                     : NSControlStateValueOff;
      [sub addItem:item];
    }
    if (!self.forceMenu && pref.mode == emerald::DisplayMode::Specific &&
        matched < 0) {
      NSString *saved =
          pref.target_name.empty()
              ? @"Saved Display"
              : [NSString stringWithUTF8String:pref.target_name.c_str()];
      NSMenuItem *missing = [[NSMenuItem alloc]
          initWithTitle:[saved stringByAppendingString:@" (Disconnected)"]
                 action:nil
          keyEquivalent:@""];
      missing.enabled = NO;
      missing.state = NSControlStateValueOn;
      [sub addItem:missing];
    }
  }

  [sub addItem:[NSMenuItem separatorItem]];
  NSMenuItem *barItem =
      [[NSMenuItem alloc] initWithTitle:@"Menu Bar Only"
                                 action:@selector(menuPickDisplayMenuBar:)
                          keyEquivalent:@""];
  barItem.target = self;
  barItem.state =
      (self.forceMenu || pref.mode == emerald::DisplayMode::MenuBarOnly)
          ? NSControlStateValueOn
          : NSControlStateValueOff;
  [sub addItem:barItem];

  NSMenuItem *parent = [[NSMenuItem alloc] initWithTitle:@"Display"
                                                  action:nil
                                           keyEquivalent:@""];
  parent.submenu = sub;
  [menu addItem:parent];
}

- (void)menuPickDisplayAuto:(id)sender {
  (void)sender;
  self.forceMenu = NO;
  saveDisplayPreference({emerald::DisplayMode::Auto, {}, {}});
  [self placeSurface:nil];
}

- (void)menuPickDisplayMenuBar:(id)sender {
  (void)sender;
  self.forceMenu = NO;
  saveDisplayPreference({emerald::DisplayMode::MenuBarOnly, {}, {}});
  [self placeSurface:nil];
}

- (void)menuPickDisplayScreen:(NSMenuItem *)sender {
  NSDictionary *info = sender.representedObject;
  if (![info isKindOfClass:[NSDictionary class]])
    return;
  NSString *target_id = info[@"id"] ?: @"";
  NSString *target_name = info[@"name"] ?: @"";
  self.forceMenu = NO;
  saveDisplayPreference({emerald::DisplayMode::Specific, target_id.UTF8String,
                         target_name.UTF8String});
  [self placeSurface:nil];
}

- (void)statusBarClicked:(id)sender {
  (void)sender;
  NSEvent *event = [NSApp currentEvent];
  BOOL isRightClick = event.type == NSEventTypeRightMouseUp ||
                      ((event.modifierFlags & NSEventModifierFlagControl) != 0);
  if (isRightClick) {
    if (self.popover.isShown)
      [self.popover performClose:nil];
    [self showContextMenu];
    return;
  }

  if (self.popover.isShown) {
    [self.popover performClose:nil];
  } else if (self.statusItem.button) {
    [self renderNow];
    [self.popover showRelativeToRect:self.statusItem.button.bounds
                              ofView:self.statusItem.button
                       preferredEdge:NSRectEdgeMinY];
    [NSApp activateIgnoringOtherApps:YES];
  }
}

#ifdef EMERALD_UPDATES
- (void)toggleUpdateChecks:(id)sender {
  SPUUpdater *updater = self.updates.updater;
  updater.automaticallyChecksForUpdates =
      !updater.automaticallyChecksForUpdates;
}
#endif

- (void)showContextMenu {
  NSMenu *menu = [[NSMenu alloc] init];

  if (!self.demoMode) {
    NSMenuItem *reloadItem =
        [[NSMenuItem alloc] initWithTitle:@"Reload Usage"
                                   action:@selector(menuReload:)
                            keyEquivalent:@"r"];
    reloadItem.target = self;
    [menu addItem:reloadItem];
    [self addIntegrationsToMenu:menu];
    [menu addItem:[NSMenuItem separatorItem]];
  }

  for (int i = 0;
       i < static_cast<int>(sizeof(kSkyPresets) / sizeof(kSkyPresets[0]));
       ++i) {
    NSString *title =
        [NSString stringWithFormat:@"Sky: %s", kSkyPresets[i].title];
    NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:title
                                                  action:@selector(menuPickSky:)
                                           keyEquivalent:@""];
    item.target = self;
    item.tag = i;
    item.state =
        (self.skyIndex == i) ? NSControlStateValueOn : NSControlStateValueOff;
    [menu addItem:item];
  }

  [menu addItem:[NSMenuItem separatorItem]];
  [self addDisplayMenuTo:menu];
  NSMenuItem *renameItem =
      [[NSMenuItem alloc] initWithTitle:@"Rename Pet..."
                                 action:@selector(menuRenamePet:)
                          keyEquivalent:@""];
  renameItem.target = self;
  [menu addItem:renameItem];

  [menu addItem:[NSMenuItem separatorItem]];
#ifdef EMERALD_UPDATES
  if (self.updates) {
    [menu addItemWithTitle:@"Check for Updates…"
                    action:@selector(checkForUpdates:)
             keyEquivalent:@""]
        .target = self.updates;
    NSMenuItem *automatic =
        [menu addItemWithTitle:@"Automatically Check for Updates"
                        action:@selector(toggleUpdateChecks:)
                 keyEquivalent:@""];
    automatic.target = self;
    automatic.state = self.updates.updater.automaticallyChecksForUpdates
                          ? NSControlStateValueOn
                          : NSControlStateValueOff;
    [menu addItem:NSMenuItem.separatorItem];
  }
#endif
  NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"Quit Emerald"
                                                    action:@selector(terminate:)
                                             keyEquivalent:@"q"];
  [menu addItem:quitItem];

  if (self.notch.window) {
    NSMenuItem *preview = [menu insertItemWithTitle:@"Preview Coding"
                                             action:@selector(toggleCoding:)
                                      keyEquivalent:@""
                                            atIndex:0];
    preview.target = self;
    preview.state = self.notch.codingPreview ? NSControlStateValueOn
                                             : NSControlStateValueOff;
    [menu popUpMenuPositioningItem:nil
                        atLocation:NSEvent.mouseLocation
                            inView:nil];
    return;
  }
  self.statusItem.menu = menu;
  [self.statusItem.button performClick:nil];
  self.statusItem.menu = nil;
}

- (void)toggleCoding:(id)sender {
  self.notch.codingPreview = !self.notch.codingPreview;
  self.notch.needsDisplay = YES;
}

- (void)menuReload:(id)sender {
  (void)sender;
  _poller.trigger_reload();
  if (self.popover.isShown || self.notch.expanded)
    [self renderNow];
}

- (void)menuPickSky:(NSMenuItem *)sender {
  self.skyIndex = static_cast<int>(sender.tag);
  int mins = kSkyPresets[self.skyIndex].minutes;
  emerald::set_local_minutes(mins < 0 ? local_minutes_now() : mins);
  if (self.popover.isShown || self.notch.expanded)
    [self renderNow];
}

- (void)menuRenamePet:(id)sender {
  (void)sender;
  NSAlert *alert = [[NSAlert alloc] init];
  alert.icon = make_rename_icon();
  alert.messageText = @"Rename your pet";
  alert.informativeText =
      @"Up to 16 ASCII letters, digits, spaces, hyphens, or underscores.";
  [alert addButtonWithTitle:@"Save"];
  [alert addButtonWithTitle:@"Cancel"];

  NSTextField *input =
      [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 220, 24)];
  input.stringValue = [NSString stringWithUTF8String:load_pet_name().c_str()];
  alert.accessoryView = input;

  [NSApp activateIgnoringOtherApps:YES];
  if ([alert runModal] == NSAlertFirstButtonReturn) {
    std::string candidate = input.stringValue.UTF8String;
    if (emerald::valid_pet_name(candidate) && save_pet_name(candidate)) {
      emerald::show_name(candidate);
      self.notch.petName = input.stringValue;
      if (self.popover.isShown)
        [self renderNow];
    }
  }
}

- (void)popoverWillShow:(NSNotification *)notification {
  (void)notification;
  [self beginRendering];
}
- (void)beginRendering {
  _poller.set_popover_visible(true);
  [self renderNow];
  [self.renderTimer invalidate];
  self.renderTimer =
      [NSTimer scheduledTimerWithTimeInterval:0.125
                                       target:self
                                     selector:@selector(renderNow)
                                     userInfo:nil
                                      repeats:YES];
}

- (void)popoverDidClose:(NSNotification *)notification {
  (void)notification;
  [self endRendering];
}
- (void)endRendering {
  [self.renderTimer invalidate];
  self.renderTimer = nil;
  emerald::hover(-1, -1, elapsed_ms());
  [NSCursor.arrowCursor set];
  _poller.set_popover_visible(false);
}

- (void)applicationWillTerminate:(NSNotification *)notification {
  (void)notification;
  [self.renderTimer invalidate];
  self.renderTimer = nil;
  [self.notch hide];
  [self.notch.player stop];
  [_monitor stop];
  _poller.shutdown();
  if (self.companionTask && self.companionTask.isRunning) {
    [self.companionTask terminate];
  }
  lv_deinit();
}

@end

int main(int argc, const char **argv) {
  bool test_mode = false;
  bool demo_mode = false;
  bool force_menu = false;
  std::string companion = "127.0.0.1:8787";

  for (int i = 1; i < argc; ++i) {
    std::string arg = argv[i];
    if (arg == "--test") {
      test_mode = true;
    } else if (arg == "--menu-bar") {
      force_menu = true;
    } else if (arg == "--demo") {
      demo_mode = true;
    } else if (arg == "--companion" && i + 1 < argc) {
      companion = argv[++i];
    }
  }

  if (test_mode) {
    return run_headless_test();
  }

  @autoreleasepool {
    NSApplication *app = [NSApplication sharedApplication];
    EmeraldAppDelegate *delegate = [[EmeraldAppDelegate alloc] init];
    delegate.demoMode = demo_mode;
    delegate.forceMenu = force_menu;
    delegate.companionAddr = [NSString stringWithUTF8String:companion.c_str()];
    app.delegate = delegate;
    [app run];
  }
  return 0;
}
