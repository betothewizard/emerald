#include "Activity.hpp"
#pragma once
#import "NowPlaying.h"
#include "scene.hpp"
#import <Cocoa/Cocoa.h>

// AppKit hosts the same LVGL landscape and sprite as the popover.
@interface EmeraldNotch : NSView
@property(nonatomic, copy) void (^onExpand)(BOOL);
@property(nonatomic, copy) void (^onMenu)(void);
@property(nonatomic, copy) void (^onPet)(void);
@property(nonatomic, copy) void (^onReload)(void);
@property(nonatomic, copy) void (^onRename)(void);
@property(nonatomic, strong) NowPlaying *player;
@property(nonatomic, strong) NSImage *sprite;
@property(nonatomic, strong) NSImage *garden;
@property(nonatomic, copy) NSString *petName;
@property(nonatomic, copy) NSArray<NSDictionary *> *threads;
@property(nonatomic) BOOL codingPreview;
@property(nonatomic, readonly) BOOL expanded;
- (void)showOnScreen:(NSScreen *)screen;
- (void)hide;
- (void)collapse;
- (NSString *)activitySummary;
- (void)updateActivity:(const emerald::Activity &)activity;
- (void)updateUsage:(const emerald::DashboardUsage &)usage;
@end
