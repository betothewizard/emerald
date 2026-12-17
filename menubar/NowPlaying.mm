#import "NowPlaying.h"
#include <algorithm>
#include <cmath>

static NSTask *adapter(NSArray<NSString *> *args) {
  NSBundle *bundle = NSBundle.mainBundle;
  NSString *script = [bundle pathForResource:@"mediaremote-adapter"
                                      ofType:@"pl"];
  NSString *framework = [bundle.privateFrameworksPath
      stringByAppendingPathComponent:@"MediaRemoteAdapter.framework"];
  if (!script || !framework)
    return nil;
  NSTask *task = [NSTask new];
  task.executableURL = [NSURL fileURLWithPath:@"/usr/bin/perl"];
  task.arguments = [@[ script, framework ] arrayByAddingObjectsFromArray:args];
  task.standardOutput = NSFileHandle.fileHandleWithNullDevice;
  task.standardError = NSFileHandle.fileHandleWithNullDevice;
  return task;
}

static double number(id value) {
  return
      [value isKindOfClass:NSNumber.class] && std::isfinite([value doubleValue])
          ? [value doubleValue]
          : 0;
}

@implementation NowPlaying {
  NSTask *_stream;
  double _elapsed, _timestamp, _rate;
}

- (double)position {
  if (!_track)
    return 0;
  double age =
      _timestamp > 0
          ? std::max(0., NSDate.date.timeIntervalSince1970 - _timestamp)
          : 0;
  double seconds = std::max(0., _elapsed + age * _rate);
  double duration = [_track[@"duration"] doubleValue];
  return duration > 0 ? std::min(seconds, duration) : seconds;
}

- (void)update:(NSDictionary *)item {
  _track = nil;
  _art = nil;
  NSString *title = item[@"title"];
  if ([title isKindOfClass:NSString.class] && title.length) {
    NSArray *commands = item[@"supportedCommands"];
    BOOL known = [commands isKindOfClass:NSArray.class];
    NSMutableSet *enabled = [NSMutableSet set];
    if (known) {
      for (NSDictionary *entry in commands) {
        if ([entry isKindOfClass:NSDictionary.class] &&
            number(entry[@"enabled"]) && entry[@"id"])
          [enabled addObject:entry[@"id"]];
      }
    }
    BOOL playing = number(item[@"playing"]) != 0;
    _elapsed = number(item[@"elapsedTimeMicros"]) / 1e6;
    _timestamp = number(item[@"timestampEpochMicros"]) / 1e6;
    _rate = playing ? number(item[@"playbackRate"] ?: @1) : 0;
    _track = @{
      @"title" : title,
      @"artist" : [item[@"artist"] isKindOfClass:NSString.class]
          ? item[@"artist"]
          : @"",
      @"duration" : @(number(item[@"durationMicros"]) / 1e6),
      @"playing" : @(playing),
      @"toggle" : @(!known || [enabled containsObject:@2]),
      @"next" : @(!known || [enabled containsObject:@4]),
      @"previous" : @(!known || [enabled containsObject:@5]),
      @"seek" : @(!known || [enabled containsObject:@24])
    };
    NSString *art = item[@"artworkData"];
    if ([art isKindOfClass:NSString.class] && art.length) {
      NSData *bytes = [[NSData alloc] initWithBase64EncodedString:art
                                                          options:0];
      if (bytes)
        _art = [[NSImage alloc] initWithData:bytes];
    }
  }
  if (self.changed)
    self.changed();
}

// Preserve each available track control, including at playlist boundaries.
- (NSString *)actionForButton:(NSInteger)index {
  NSString *action = index == 0 ? @"toggle" : index < 0 ? @"previous" : @"next";
  if ([_track[action] boolValue])
    return action;
  if (index && [_track[@"seek"] boolValue] &&
      [_track[@"duration"] doubleValue] > 0)
    return index < 0 ? @"rewind" : @"forward";
  return nil;
}

- (NSArray *)argumentsForAction:(NSString *)action fraction:(double)fraction {
  if ([action isEqual:@"rewind"] || [action isEqual:@"forward"]) {
    double duration = [_track[@"duration"] doubleValue];
    if (duration <= 0)
      return nil;
    fraction =
        (self.position + ([action isEqual:@"rewind"] ? -15 : 15)) / duration;
    action = @"seek";
  }
  if (![_track[action] boolValue])
    return nil;
  NSArray *args;
  if ([action isEqual:@"seek"]) {
    double duration = [_track[@"duration"] doubleValue];
    if (duration <= 0 || !std::isfinite(fraction))
      return nil;
    args = @[
      @"seek",
      @(llround(duration * std::clamp(fraction, 0., 1.) * 1e6)).stringValue
    ];
  } else {
    NSString *code =
        @{@"toggle" : @"2", @"next" : @"4", @"previous" : @"5"}[action];
    if (!code)
      return nil;
    args = @[ @"send", code ];
  }
  return args;
}

- (void)command:(NSString *)action fraction:(double)fraction {
  NSArray *args = [self argumentsForAction:action fraction:fraction];
  if (args)
    [adapter(args) launchAndReturnError:nil];
}

- (void)start {
  if (_stream)
    return;
  NSTask *task =
      adapter(@[ @"stream", @"--micros", @"--no-diff", @"--debounce=80" ]);
  NSPipe *pipe = [NSPipe pipe];
  task.standardOutput = pipe;
  if (![task launchAndReturnError:nil]) {
    _unavailable = YES;
    [self update:nil];
    return;
  }
  _stream = task;
  _unavailable = NO;
  __weak NowPlaying *weak = self;
  dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY, 0), ^{
    // A single artwork payload can span many pipe reads.
    NSFileHandle *reader = pipe.fileHandleForReading;
    NSMutableData *line = [NSMutableData data];
    while (true) {
      @autoreleasepool {
        NSData *chunk = reader.availableData;
        if (!chunk.length)
          break;
        const char *bytes = (const char *)chunk.bytes;
        NSUInteger start = 0;
        for (NSUInteger i = 0; i < chunk.length; ++i) {
          if (bytes[i] != '\n')
            continue;
          [line appendBytes:bytes + start length:i - start];
          id event = [NSJSONSerialization JSONObjectWithData:line
                                                     options:0
                                                       error:nil];
          [line setLength:0];
          start = i + 1;
          if (![event isKindOfClass:NSDictionary.class] ||
              ![event[@"payload"] isKindOfClass:NSDictionary.class])
            continue;
          dispatch_async(dispatch_get_main_queue(), ^{
            NowPlaying *player = weak;
            if (player && player->_stream == task)
              [player update:event[@"payload"]];
          });
        }
        [line appendBytes:bytes + start length:chunk.length - start];
      }
    }
    dispatch_async(dispatch_get_main_queue(), ^{
      NowPlaying *player = weak;
      if (!player || player->_stream != task)
        return;
      player->_stream = nil;
      player->_unavailable = YES;
      [player update:nil];
    });
  });
}

- (void)stop {
  if (_stream.running)
    [_stream terminate];
  _stream = nil;
  _track = nil;
  _art = nil;
}
- (void)dealloc {
  [self stop];
}
@end
