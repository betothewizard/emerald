#pragma once
#import <Cocoa/Cocoa.h>

@interface NowPlaying : NSObject
@property(nonatomic, copy) void (^changed)(void);
@property(nonatomic, readonly) NSDictionary *track;
@property(nonatomic, readonly) NSImage *art;
@property(nonatomic, readonly) BOOL unavailable;
- (void)start;
- (void)stop;
- (NSString *)actionForButton:(NSInteger)index;
- (void)command:(NSString *)action fraction:(double)fraction;
@property(nonatomic, readonly) double position;
@end
