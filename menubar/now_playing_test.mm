#import "NowPlaying.h"
#include <cassert>

@interface NowPlaying (Testing)
- (NSArray *)argumentsForAction:(NSString *)action fraction:(double)fraction;
- (void)update:(NSDictionary *)item;
@end

int main() {
  @autoreleasepool {
    NowPlaying *player = [NowPlaying new];
    [player update:@{
      @"title" : @"Paused",
      @"artist" : NSNull.null,
      @"playing" : @NO,
      @"elapsedTimeMicros" : @4500000,
      @"durationMicros" : @10000000,
      @"timestampEpochMicros" : @1000000,
      @"supportedCommands" : @[
        @{@"id" : @2,
          @"enabled" : @YES},
        @{@"id" : @4,
          @"enabled" : @NO}
      ]
    }];
    assert(player.position == 4.5);
    assert([player.track[@"artist"] isEqual:@""]);
    assert([player.track[@"toggle"] boolValue]);
    assert(![player.track[@"next"] boolValue]);
    assert(![player.track[@"seek"] boolValue]);
    assert(![player actionForButton:-1] && ![player actionForButton:1]);
    assert([[player actionForButton:0] isEqual:@"toggle"]);

    NSDictionary *seek = @{@"id" : @24, @"enabled" : @YES};
    NSDictionary *next = @{@"id" : @4, @"enabled" : @YES};
    NSMutableDictionary *item = [@{
      @"title" : @"Video",
      @"durationMicros" : @60000000,
      @"elapsedTimeMicros" : @30000000,
      @"supportedCommands" : @[ seek ]
    } mutableCopy];
    [player update:item];
    auto args = [&](int index) {
      return [player argumentsForAction:[player actionForButton:index]
                               fraction:0];
    };
    assert([args(-1) isEqual:(@[ @"seek", @"15000000" ])]);
    assert([args(1) isEqual:(@[ @"seek", @"45000000" ])]);
    item[@"elapsedTimeMicros"] = @55000000;
    [player update:item];
    assert([args(1) isEqual:(@[ @"seek", @"60000000" ])]);
    item[@"elapsedTimeMicros"] = @1000000;
    item[@"supportedCommands"] = @[ seek, next ];
    [player update:item];
    assert([args(-1) isEqual:(@[ @"seek", @"0" ])]);
    assert([args(1) isEqual:(@[ @"send", @"4" ])]);
    [item removeObjectForKey:@"durationMicros"];
    [player update:item];
    assert(![player actionForButton:-1]);
    assert([[player actionForButton:1] isEqual:@"next"]);

    [player update:@{
      @"title" : @"Playing",
      @"playing" : @YES,
      @"timestampEpochMicros" : @1000000,
      @"durationMicros" : @20000000
    }];
    assert(player.position == 20);
    [player update:@{}];
    assert(!player.track && !player.art && player.position == 0);
    [player update:@{@"title" : NSNull.null}];
    assert(!player.track);
  }
}
